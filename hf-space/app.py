import asyncio
import hmac
import os
import socket
import subprocess
from contextlib import asynccontextmanager
from pathlib import Path

import gradio as gr
import httpx
import uvicorn
import websockets
from fastapi import FastAPI, Request, WebSocket, WebSocketDisconnect
from fastapi.responses import JSONResponse, StreamingResponse
from starlette.background import BackgroundTask

BASE_DIR = Path(__file__).resolve().parent
UPSTREAM_HOST = "127.0.0.1"
UPSTREAM_PORT = 4096
UPSTREAM_HTTP_BASE = f"http://{UPSTREAM_HOST}:{UPSTREAM_PORT}"
UPSTREAM_WS_BASE = f"ws://{UPSTREAM_HOST}:{UPSTREAM_PORT}"

INTERNAL_PROXY_SECRET = os.environ.get("INTERNAL_PROXY_SECRET", "")

HOP_BY_HOP_HEADERS = frozenset(
    {
        "connection",
        "keep-alive",
        "proxy-authenticate",
        "proxy-authorization",
        "te",
        "trailers",
        "transfer-encoding",
        "upgrade",
    }
)

WS_SKIP_HEADERS = HOP_BY_HOP_HEADERS | frozenset(
    {
        "host",
        "sec-websocket-key",
        "sec-websocket-version",
        "sec-websocket-extensions",
        "sec-websocket-protocol",
        "x-proxy-secret",
    }
)


def is_opencode_up(timeout: float = 1.0) -> bool:
    """Return True if opencode web is accepting TCP connections on 127.0.0.1:4096."""
    try:
        with socket.create_connection((UPSTREAM_HOST, UPSTREAM_PORT), timeout=timeout):
            return True
    except OSError:
        return False


def _is_authorized(secret_header: str | None) -> bool:
    if not INTERNAL_PROXY_SECRET:
        return True
    if secret_header is None:
        return False
    return hmac.compare_digest(secret_header, INTERNAL_PROXY_SECRET)


def _is_public_path(path: str) -> bool:
    return path == "/health" or path == "/gradio" or path.startswith("/gradio/")


def _filter_headers(headers: dict[str, str] | list[tuple[str, str]], skip: frozenset[str]) -> dict[str, str]:
    items = headers.items() if isinstance(headers, dict) else headers
    return {k: v for k, v in items if k.lower() not in skip}


def _build_target_url(base: str, path: str, query: str) -> str:
    clean_path = path.lstrip("/")
    url = f"{base}/{clean_path}" if clean_path else f"{base}/"
    return f"{url}?{query}" if query else url


@asynccontextmanager
async def lifespan(app_instance: FastAPI):
    app_instance.state.http_client = httpx.AsyncClient(
        timeout=httpx.Timeout(connect=10.0, read=None, write=60.0, pool=10.0),
        follow_redirects=False,
    )
    try:
        yield
    finally:
        await app_instance.state.http_client.aclose()


app = FastAPI(title="OpenCode Cloud Proxy", lifespan=lifespan)


@app.middleware("http")
async def proxy_auth_middleware(request: Request, call_next):
    if not _is_public_path(request.url.path):
        if not _is_authorized(request.headers.get("x-proxy-secret")):
            return JSONResponse({"detail": "Unauthorized"}, status_code=401)
    return await call_next(request)


@app.get("/health")
async def health():
    return {"status": "ok", "opencode_up": is_opencode_up()}


@app.post("/sync-now")
async def sync_now():
    proc = await asyncio.create_subprocess_exec(
        "bash",
        str(BASE_DIR / "sync_gdrive.sh"),
        "backup",
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
    )
    stdout_bytes, stderr_bytes = await proc.communicate()
    payload = {
        "ok": proc.returncode == 0,
        "returncode": proc.returncode,
        "stdout": stdout_bytes.decode("utf-8", errors="replace"),
        "stderr": stderr_bytes.decode("utf-8", errors="replace"),
    }
    return JSONResponse(payload, status_code=200 if proc.returncode == 0 else 500)


with gr.Blocks(title="OpenCode Cloud") as gradio_status_app:
    gr.Markdown(
        "# OpenCode Cloud Environment\n\n"
        "Status: **Running** — FastAPI reverse proxy listening on port `7860`."
    )

app = gr.mount_gradio_app(app, gradio_status_app, path="/gradio")


@app.api_route(
    "/{path:path}",
    methods=["GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"],
)
async def proxy_http(request: Request, path: str):
    client: httpx.AsyncClient = request.app.state.http_client
    target_url = _build_target_url(UPSTREAM_HTTP_BASE, path, request.url.query)

    skip_req = HOP_BY_HOP_HEADERS | frozenset({"host", "content-length", "x-proxy-secret"})
    fwd_headers = _filter_headers(dict(request.headers), skip_req)

    upstream_req = client.build_request(
        method=request.method,
        url=target_url,
        headers=fwd_headers,
        content=request.stream(),
    )

    try:
        upstream_resp = await client.send(upstream_req, stream=True)
    except httpx.RequestError as exc:
        return JSONResponse(
            {"detail": f"Upstream opencode unreachable: {exc}"},
            status_code=502,
        )

    resp_headers = _filter_headers(dict(upstream_resp.headers), HOP_BY_HOP_HEADERS)
    return StreamingResponse(
        upstream_resp.aiter_raw(),
        status_code=upstream_resp.status_code,
        headers=resp_headers,
        background=BackgroundTask(upstream_resp.aclose),
    )


@app.websocket("/{path:path}")
async def proxy_websocket(websocket: WebSocket, path: str):
    if not _is_authorized(websocket.headers.get("x-proxy-secret")):
        await websocket.close(code=1008, reason="Unauthorized")
        return

    target_ws_url = _build_target_url(UPSTREAM_WS_BASE, path, websocket.url.query)
    fwd_headers = _filter_headers(dict(websocket.headers), WS_SKIP_HEADERS)

    raw_protocols = websocket.headers.get("sec-websocket-protocol")
    subprotocols = (
        [p.strip() for p in raw_protocols.split(",") if p.strip()]
        if raw_protocols
        else None
    )

    try:
        async with websockets.connect(
            target_ws_url,
            additional_headers=fwd_headers,
            subprotocols=subprotocols,
            max_size=None,
        ) as upstream_ws:
            await websocket.accept(subprotocol=upstream_ws.subprotocol)

            async def client_to_upstream():
                try:
                    while True:
                        message = await websocket.receive()
                        msg_type = message.get("type")
                        if msg_type == "websocket.disconnect":
                            await upstream_ws.close()
                            break
                        if message.get("text") is not None:
                            await upstream_ws.send(message["text"])
                        elif message.get("bytes") is not None:
                            await upstream_ws.send(message["bytes"])
                except WebSocketDisconnect:
                    await upstream_ws.close()

            async def upstream_to_client():
                try:
                    async for data in upstream_ws:
                        if isinstance(data, bytes):
                            await websocket.send_bytes(data)
                        else:
                            await websocket.send_text(data)
                except websockets.ConnectionClosed:
                    pass

            done, pending = await asyncio.wait(
                [
                    asyncio.create_task(client_to_upstream()),
                    asyncio.create_task(upstream_to_client()),
                ],
                return_when=asyncio.FIRST_COMPLETED,
            )
            for task in pending:
                task.cancel()
            for task in done:
                task.exception()
    except Exception:
        try:
            await websocket.close(code=1011)
        except Exception:
            pass


if __name__ == "__main__":
    if not is_opencode_up():
        subprocess.run(
            ["bash", str(BASE_DIR / "start.sh"), "--setup-only"],
            check=True,
        )
    uvicorn.run(app, host="0.0.0.0", port=7860)
