# oc-bridge

Ultra-lightweight, **zero-dependency (Go stdlib only)**, single-outbound-model-gateway bridge.
Exposes an OpenAI-compatible `POST /v1/chat/completions` in front of OpenCode's **free-tier**
`opencode` provider and forwards requests with OpenCode's *exact* wire architecture, per
[`PROTOCOL.md`](./PROTOCOL.md): same `User-Agent`, `Authorization: Bearer public`, `x-opencode-*`
headers, `POST {base_url}/chat/completions`, `stream:true`, `stream_options.include_usage:true`,
`max_tokens` cap, 300 s header/chunk timeouts, SSE passthrough.

- Static build: `CGO_ENABLED=0`. Listens on `0.0.0.0:${PORT}` (default `8080`).
- **Fail closed:** refuses to start unless `BRIDGE_SECRET` is set (or `ALLOW_INSECURE_DEV=1` for local tests).
- **Offline tests:** `go test ./...` uses `httptest`; it makes **no** network calls. Live catalog
  refresh is **off** unless `ENABLE_LIVE_CATALOG=1`.

## Build

```sh
CGO_ENABLED=0 go build -o oc-bridge .     # local
go test -v ./...                          # offline test suite
```

## Run

```sh
BRIDGE_SECRET=$(openssl rand -hex 32) \
PORT=8080 \
PROFILE_PATH=./profile.example.json \
MAX_CONCURRENT_REQUESTS=2 \
./oc-bridge
```

## Environment variables

| Var | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | listen port on `0.0.0.0` |
| `LISTEN_ADDR` | `0.0.0.0:${PORT}` | full listen address override |
| `BRIDGE_SECRET` | **(required)** | bearer token clients must send to oc-bridge; **not** forwarded upstream; constant-time checked |
| `ALLOW_INSECURE_DEV` | `0` | `1` allows start with empty `BRIDGE_SECRET` (local tests only) |
| `PROFILE_PATH` | `./profile.example.json` | profile JSON path (see `profile.example.json` / `PROTOCOL.md`) |
| `PROFILE_JSON` | _(unset)_ | inline profile JSON; takes precedence over `PROFILE_PATH`; `POST /admin/reload` re-reads it |
| `MAX_CONCURRENT_REQUESTS` | `2` | semaphore bounding concurrent upstream requests |
| `OC_429_COOLDOWN_MS` / `COOLDOWN_MS` / `RATE_LIMIT_COOLDOWN_MS` | `30000` | per-model cooldown after upstream `429`; `Retry-After` honored |
| `ENABLE_LIVE_CATALOG` | `0` | `1` enables cached (`5m`) refresh of `GET /v1/models` from `models_dev_url`/`models_url`. **Off by default; no network otherwise.** |
| `OPENCODE_API_KEY` | _(unset)_ | if set, used upstream instead of literal `public` (`profile.auth.api_key_env`) |
| `OC_RUNTIME_VERSION` | `1.4.4` | `runtime_version` slot in `User-Agent` |
| `OC_429_*`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` | _(unset)_ | transport; no custom TLS |

## Endpoints

| Method | Path | Auth | Notes |
|---|---|---|---|
| `GET` | `/health` | **none** | `200` `{"status","client_version","free_model_count","active_requests"}` |
| `GET` | `/v1/models` | `Bearer $BRIDGE_SECRET` | `{object:"list", data:[...free_models...]}`; cached `5m` live refresh only if `ENABLE_LIVE_CATALOG=1` |
| `POST` | `/v1/chat/completions` | `Bearer $BRIDGE_SECRET` | validates `model` ∈ free list (omit → profile default; `opencode/<id>` → bare wire id); applies `stream:true`, `stream_options.include_usage:true`, `max_tokens` cap; preserves `messages`, `tools`, `tool_choice`, `reasoning_effort`, other fields; **streams `text/event-stream`** with `http.Flusher`, `data: {...}\n\n`, terminal `data: [DONE]\n\n`; per-model `429` cooldown; bounded concurrency; `context` cancellation; `300s` header + per-chunk idle timeout |
| `POST` | `/admin/reload` | `Bearer $BRIDGE_SECRET` | hot-reload profile (`PROFILE_JSON` else `PROFILE_PATH`); no restart |

Clients send `Authorization: Bearer $BRIDGE_SECRET` **to oc-bridge**; oc-bridge independently uses
`Authorization: Bearer public` (or `$OPENCODE_API_KEY`) **to OpenCode** and never forwards your token.
Optional inbound session headers are honored and generated when absent: `x-opencode-session`,
`x-opencode-session-id`, `X-Session-Id`, `x-session-affinity`, `x-opencode-request`, `x-opencode-project`
(default `global`), `x-opencode-client`, `x-opencode-parent-session-id`, `x-parent-session-id`, `x-org-id`.

## Deploy to code-host.online (CodeHost / Render / Railway) via GitHub

1. Push this `oc-bridge/` directory to your GitHub repo.
2. Connect the repo in code-host.online (or Render/Railway), root directory `oc-bridge/`, build with the
   included **`Dockerfile`** (`CGO_ENABLED=0`, static, `alpine:3.20`, `ca-certificates`). No build command needed;
   the platform uses `go build`. Or set build `CGO_ENABLED=0 go build -o oc-bridge .` + start `./oc-bridge`.
3. Set env: `BRIDGE_SECRET=<strong random>`, `PORT=8080` (platform-injected `$PORT` is used automatically),
   `PROFILE_PATH=/app/profile.example.json` (or `PROFILE_JSON=...`), `MAX_CONCURRENT_REQUESTS=2`.
   `profile.example.json` is copied into the image at `/app/profile.example.json`.
4. Health check path: `/health`. Keep `ENABLE_LIVE_CATALOG=0` unless you want OpenCode catalog refresh
   (**only live OpenCode calls happen then; nothing calls OpenCode in tests**).
5. **Run live OpenCode tests only after deploying** to code-host.online — local `go test ./...` is fully offline.

## Layout

`main.go` (server + endpoints + catalog), `profile.go` (hot-reloadable profile), `auth.go` (bearer gate,
`crypto/subtle`), `client.go` (OpenCode wire client: headers, body defaults, SSE relay, timeouts,
semaphore, `429` cooldown, `context` cancellation), `id.go` (`ses_*`/`msg_*`), `util.go`, `main_test.go`,
`profile.example.json`, `PROTOCOL.md`, `Dockerfile`.
