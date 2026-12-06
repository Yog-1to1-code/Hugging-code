export interface Env {
  HF_SPACE_URL: string;
  HF_TOKEN: string;
  INTERNAL_PROXY_SECRET: string;
  ACCESS_PASSWORD: string;
  SESSION_SECRET: string;
  ALLOWED_ORIGIN?: string;
}

const SESSION_COOKIE_NAME = "oc_session";
const SESSION_TTL_SECONDS = 60 * 60 * 24 * 7; // 7 days
const encoder = new TextEncoder();

function base64UrlEncode(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function base64UrlDecode(input: string): Uint8Array | null {
  try {
    const padded = input.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (input.length % 4)) % 4);
    const binary = atob(padded);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) {
      bytes[i] = binary.charCodeAt(i);
    }
    return bytes;
  } catch {
    return null;
  }
}

async function timingSafeEqualStrings(a: string, b: string): Promise<boolean> {
  const [digestA, digestB] = await Promise.all([
    crypto.subtle.digest("SHA-256", encoder.encode(a)),
    crypto.subtle.digest("SHA-256", encoder.encode(b)),
  ]);
  return crypto.subtle.timingSafeEqual(digestA, digestB);
}

async function importHmacKey(secret: string): Promise<CryptoKey> {
  return crypto.subtle.importKey(
    "raw",
    encoder.encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign", "verify"]
  );
}

async function createSessionToken(sessionSecret: string): Promise<string> {
  const exp = Math.floor(Date.now() / 1000) + SESSION_TTL_SECONDS;
  const nonceBytes = new Uint8Array(16);
  crypto.getRandomValues(nonceBytes);
  const payload = `v1.${exp}.${base64UrlEncode(nonceBytes)}`;

  const key = await importHmacKey(sessionSecret);
  const sigBuffer = await crypto.subtle.sign("HMAC", key, encoder.encode(payload));
  const sig = base64UrlEncode(new Uint8Array(sigBuffer));
  return `${payload}.${sig}`;
}

async function verifySessionToken(token: string, sessionSecret: string): Promise<boolean> {
  const parts = token.split(".");
  if (parts.length !== 4) return false;
  const [version, expStr, nonce, sig] = parts;
  if (version !== "v1" || !nonce || !sig) return false;

  const exp = Number(expStr);
  if (!Number.isFinite(exp) || exp <= Math.floor(Date.now() / 1000)) {
    return false;
  }

  const payload = `${version}.${expStr}.${nonce}`;
  const sigBytes = base64UrlDecode(sig);
  if (!sigBytes) return false;

  const key = await importHmacKey(sessionSecret);
  return crypto.subtle.verify("HMAC", key, sigBytes, encoder.encode(payload));
}

function parseCookies(cookieHeader: string | null): Record<string, string> {
  if (!cookieHeader) return {};
  const cookies: Record<string, string> = {};
  for (const part of cookieHeader.split(";")) {
    const idx = part.indexOf("=");
    if (idx === -1) continue;
    const key = part.slice(0, idx).trim();
    const val = part.slice(idx + 1).trim();
    if (key) cookies[key] = val;
  }
  return cookies;
}

async function isAuthorized(request: Request, env: Env): Promise<boolean> {
  const authHeader = request.headers.get("Authorization");
  if (authHeader) {
    if (authHeader.startsWith("Bearer ")) {
      const token = authHeader.slice(7).trim();
      if (token && (await timingSafeEqualStrings(token, env.ACCESS_PASSWORD))) {
        return true;
      }
    } else if (authHeader.startsWith("Basic ")) {
      const encoded = authHeader.slice(6).trim();
      try {
        const decoded = atob(encoded);
        const colonIdx = decoded.indexOf(":");
        const password = colonIdx === -1 ? decoded : decoded.slice(colonIdx + 1);
        if (password && (await timingSafeEqualStrings(password, env.ACCESS_PASSWORD))) {
          return true;
        }
      } catch {
        // Invalid base64
      }
    }
  }

  const cookies = parseCookies(request.headers.get("Cookie"));
  const sessionToken = cookies[SESSION_COOKIE_NAME];
  if (sessionToken && env.SESSION_SECRET) {
    return verifySessionToken(sessionToken, env.SESSION_SECRET);
  }

  return false;
}

function corsHeaders(env: Env): Record<string, string> {
  return {
    "Access-Control-Allow-Origin": env.ALLOWED_ORIGIN || "*",
    "Access-Control-Allow-Methods": "GET, POST, OPTIONS",
    "Access-Control-Allow-Headers": "Authorization, Content-Type",
    "Access-Control-Max-Age": "86400",
  };
}

function jsonResponse(data: unknown, status: number, extraHeaders: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      ...extraHeaders,
    },
  });
}

function renderLoginHtml(hasError: boolean): string {
  const errorBanner = hasError
    ? `<p class="error">Invalid password. Please try again.</p>`
    : "";
  return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
  <title>OpenCode Cloud — Sign In</title>
  <style>
    :root { color-scheme: dark; }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100dvh;
      display: grid;
      place-items: center;
      padding: 1.25rem;
      background: #0b0e14;
      color: #e6edf3;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
    }
    .card {
      width: 100%;
      max-width: 380px;
      background: #151b26;
      border: 1px solid #263042;
      border-radius: 14px;
      padding: 1.75rem;
      box-shadow: 0 16px 40px rgba(0, 0, 0, 0.45);
    }
    h1 { margin: 0 0 0.35rem; font-size: 1.25rem; font-weight: 600; }
    .sub { margin: 0 0 1.25rem; color: #8b949e; font-size: 0.9rem; }
    .error {
      margin: 0 0 1rem;
      padding: 0.65rem 0.85rem;
      border-radius: 8px;
      background: rgba(248, 81, 73, 0.14);
      border: 1px solid rgba(248, 81, 73, 0.4);
      color: #ff7b72;
      font-size: 0.88rem;
    }
    label { display: block; font-size: 0.85rem; color: #9da7b3; margin-bottom: 0.45rem; }
    input[type="password"] {
      width: 100%;
      padding: 0.75rem 0.9rem;
      border-radius: 10px;
      border: 1px solid #2f3b52;
      background: #0d1117;
      color: #f0f6fc;
      font-size: 1rem;
      outline: none;
    }
    input[type="password"]:focus { border-color: #58a6ff; }
    button {
      margin-top: 1rem;
      width: 100%;
      padding: 0.8rem;
      border: 0;
      border-radius: 10px;
      background: #2f81f7;
      color: #ffffff;
      font-size: 1rem;
      font-weight: 600;
      cursor: pointer;
    }
    button:active { opacity: 0.9; }
  </style>
</head>
<body>
  <main class="card">
    <h1>OpenCode Cloud</h1>
    <p class="sub">Enter your access password to continue.</p>
    ${errorBanner}
    <form method="POST" action="/_auth/login">
      <label for="password">Access Password</label>
      <input id="password" name="password" type="password" autocomplete="current-password" required autofocus />
      <button type="submit">Unlock</button>
    </form>
  </main>
</body>
</html>`;
}

function buildUpstreamUrl(requestUrl: string, hfSpaceUrl: string, overridePath?: string): URL {
  const incoming = new URL(requestUrl);
  const base = new URL(hfSpaceUrl);
  const target = new URL(overridePath ?? incoming.pathname + incoming.search, base.origin);
  return target;
}

function buildUpstreamHeaders(sourceHeaders: Headers, targetHost: string, env: Env): Headers {
  const headers = new Headers(sourceHeaders);
  headers.delete("cookie");
  headers.delete("authorization");
  headers.delete("host");
  headers.delete("x-proxy-secret");

  headers.set("Host", targetHost);
  headers.set("Authorization", `Bearer ${env.HF_TOKEN}`);
  if (env.INTERNAL_PROXY_SECRET) {
    headers.set("X-Proxy-Secret", env.INTERNAL_PROXY_SECRET);
  }
  return headers;
}

async function handleLoginPost(request: Request, env: Env): Promise<Response> {
  let password = "";
  const contentType = request.headers.get("Content-Type") || "";
  if (contentType.includes("application/json")) {
    try {
      const body = (await request.json()) as { password?: string };
      password = body.password ?? "";
    } catch {
      password = "";
    }
  } else {
    const form = await request.formData();
    const raw = form.get("password");
    password = typeof raw === "string" ? raw : "";
  }

  if (!password || !(await timingSafeEqualStrings(password, env.ACCESS_PASSWORD))) {
    if (contentType.includes("application/json")) {
      return jsonResponse({ detail: "Invalid password" }, 401);
    }
    return Response.redirect(new URL("/_auth/login?error=1", request.url).toString(), 302);
  }

  const token = await createSessionToken(env.SESSION_SECRET);
  const cookie = `${SESSION_COOKIE_NAME}=${token}; HttpOnly; Secure; SameSite=Lax; Path=/; Max-Age=${SESSION_TTL_SECONDS}`;

  if (contentType.includes("application/json")) {
    return jsonResponse({ ok: true }, 200, { "Set-Cookie": cookie });
  }

  return new Response(null, {
    status: 302,
    headers: {
      Location: "/",
      "Set-Cookie": cookie,
    },
  });
}

async function handleControlRequest(request: Request, env: Env, pathname: string): Promise<Response> {
  const cors = corsHeaders(env);

  if (request.method === "OPTIONS") {
    return new Response(null, { status: 204, headers: cors });
  }

  if (!(await isAuthorized(request, env))) {
    return jsonResponse({ detail: "Unauthorized" }, 401, cors);
  }

  let targetPath: string;
  let targetMethod: string;
  if (pathname === "/_control/health" && request.method === "GET") {
    targetPath = "/health";
    targetMethod = "GET";
  } else if (pathname === "/_control/sync" && request.method === "POST") {
    targetPath = "/sync-now";
    targetMethod = "POST";
  } else {
    return jsonResponse({ detail: "Not found" }, 404, cors);
  }

  const upstreamUrl = buildUpstreamUrl(request.url, env.HF_SPACE_URL, targetPath);
  const upstreamHeaders = buildUpstreamHeaders(new Headers(), upstreamUrl.host, env);

  try {
    const upstreamResp = await fetch(upstreamUrl.toString(), {
      method: targetMethod,
      headers: upstreamHeaders,
    });
    const respHeaders = new Headers(upstreamResp.headers);
    for (const [k, v] of Object.entries(cors)) {
      respHeaders.set(k, v);
    }
    return new Response(upstreamResp.body, {
      status: upstreamResp.status,
      headers: respHeaders,
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return jsonResponse(
      { status: "unreachable", opencode_up: false, error: message },
      502,
      cors
    );
  }
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);

    // Auth endpoints
    if (url.pathname === "/_auth/login") {
      if (request.method === "GET") {
        const hasError = url.searchParams.get("error") === "1";
        return new Response(renderLoginHtml(hasError), {
          status: 200,
          headers: { "Content-Type": "text/html; charset=utf-8" },
        });
      }
      if (request.method === "POST") {
        return handleLoginPost(request, env);
      }
      return jsonResponse({ detail: "Method not allowed" }, 405);
    }

    if (url.pathname === "/_auth/logout" && request.method === "POST") {
      const clearCookie = `${SESSION_COOKIE_NAME}=; HttpOnly; Secure; SameSite=Lax; Path=/; Max-Age=0`;
      return new Response(null, {
        status: 302,
        headers: {
          Location: "/_auth/login",
          "Set-Cookie": clearCookie,
        },
      });
    }

    // Dashboard control endpoints (with CORS)
    if (url.pathname.startsWith("/_control/")) {
      return handleControlRequest(request, env, url.pathname);
    }

    // Gate all other traffic (browser + Termux CLI + WebSocket)
    if (!(await isAuthorized(request, env))) {
      const isWs = request.headers.get("Upgrade")?.toLowerCase() === "websocket";
      const acceptsHtml = request.headers.get("Accept")?.includes("text/html") ?? false;
      if (!isWs && acceptsHtml && (request.method === "GET" || request.method === "HEAD")) {
        return Response.redirect(new URL("/_auth/login", request.url).toString(), 302);
      }
      return jsonResponse({ detail: "Unauthorized" }, 401);
    }

    // Proxy HTTP, SSE, and WebSocket to HF Space
    const upstreamUrl = buildUpstreamUrl(request.url, env.HF_SPACE_URL);
    const upstreamHeaders = buildUpstreamHeaders(request.headers, upstreamUrl.host, env);

    try {
      const upstreamResp = await fetch(upstreamUrl.toString(), {
        method: request.method,
        headers: upstreamHeaders,
        body: request.method === "GET" || request.method === "HEAD" ? undefined : request.body,
        redirect: "manual",
      });

      if (upstreamResp.webSocket) {
        return new Response(null, {
          status: 101,
          webSocket: upstreamResp.webSocket,
          headers: upstreamResp.headers,
        });
      }

      return new Response(upstreamResp.body, {
        status: upstreamResp.status,
        statusText: upstreamResp.statusText,
        headers: upstreamResp.headers,
      });
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      return jsonResponse({ detail: `Upstream HF Space unreachable: ${message}` }, 502);
    }
  },

  async scheduled(_controller: ScheduledController, env: Env, _ctx: ExecutionContext): Promise<void> {
    const healthUrl = new URL("/health", env.HF_SPACE_URL);
    const headers = buildUpstreamHeaders(new Headers(), healthUrl.host, env);
    try {
      const resp = await fetch(healthUrl.toString(), { method: "GET", headers });
      console.log(
        JSON.stringify({
          event: "keepalive",
          url: healthUrl.toString(),
          status: resp.status,
          ok: resp.ok,
        })
      );
    } catch (err) {
      console.error(
        JSON.stringify({
          event: "keepalive_error",
          url: healthUrl.toString(),
          error: err instanceof Error ? err.message : String(err),
        })
      );
    }
  },
} satisfies ExportedHandler<Env>;
