# oc-bridge — OpenCode Free-Model Wire Protocol (Implementation-Ready Spec)

Reverse-engineered from **OpenCode `opencode-ai@1.19.6`** (npm, tag `v1.19.6`) and cross-checked against
**`@opencode/cli@2.4.5`** (OpenCode V2, `packages/ai`) and live runtime capture against `opencode-ai@1.19.6`
running on `darwin-arm64` (Bun `1.4.4`) pointed at a local mock inference server.

This spec covers the **`opencode` provider** (OpenCode's own model gateway, "OpenCode Zen" / `opencode.ai/inference`,
also exposed as `opencode.ai/zen/v1`) when used **without a paid subscription** ("OpenCode Free Models").

- npm artifact inspected: `opencode-ai-1.19.6.tgz` → 4 files (`package.json`, `postinstall.mjs`, `bin/opencode.exe`, `LICENSE`).
  It is a **thin wrapper**; `postinstall` copies a compiled native binary (`opencode-<platform>-<arch>`, e.g.
  `opencode-darwin-arm64@1.19.6` `bin/opencode`, ~182 MB Mach-O arm64) to `bin/opencode.exe`. The real client logic
  is inside that binary; the *source* is `anomalyco/opencode`.
- `@opencode/cli@2.4.5` (V2): same wrapper shape; platform pkgs `@opencode/cli-<platform>-<arch>`; bins `opencode`/`opencode2`.
- Source repo: `https://github.com/anomalyco/opencode` — V1 tag `v1.19.6`; V2 `packages/ai`. Shallow sparse clone:
  `git clone --depth 1 --filter=blob:none --sparse https://github.com/anomalyco/opencode.git`.

**Source lineage.** `opencode-ai@1.19.6` = source tag `v1.19.6`. Runtime = **Bun-compiled binary**, HTTP via
`fetch` (`globalThis.fetch`, Bun's implementation) wrapped by `timeoutFetch`. V1 `packages/opencode` uses the
**Vercel AI SDK v3** (`ai`, `@ai-sdk/openai-compatible@2.0.41`, `@ai-sdk/provider-utils@4.0.23`,
`@ai-sdk/openai@3.0.88`, `@ai-sdk/anthropic@3.0.111`, `@ai-sdk/google@3.0.73`, …); `@opencode-ai/llm` (`packages/llm`)
provides event normalization and an **opt-in native runtime** (`OPENCODE_EXPERIMENTAL_NATIVE_LLM=1`, default `false`).
**Default runtime = AI SDK `streamText(...)`.** OpenCode **V2 (`@opencode/cli@2.4.5`)** uses `packages/ai`
(`@opencode/ai`, provider id `opencode`, base `https://opencode.ai/inference/openai/v1`, env `OPENCODE_API_KEY`,
`OpenAICompatibleChat` + `AnthropicMessages` + `OpenAIResponses` + `Gemini` + …); V2 sections noted inline.

---

## 0. Source map (exact files; re-check weekly)

### V1.19.6 (`repo-v1`, tag `v1.19.6`)

| Concern | File |
|---|---|
| `opencode` provider registration, auth, **free-tier `apiKey="public"`**, device OAuth, remote provider config | `packages/core/src/plugin/provider/opencode.ts` |
| Catalog discovery (models.dev), `https://models.opencode.ai`, cache, TTL, UA | `packages/core/src/models-dev.ts` |
| Provider build, `BUNDLED_PROVIDERS`, `Npm.add`, `apiKey`, headers, `includeUsage`, `timeoutFetch`, `wrapSSE`, `baseURL`, model/api resolution, `fromModelsDevModel`, `fromModelsDevProvider` | `packages/opencode/src/provider/provider.ts` |
| `ProviderTransform`: `options`, `smallOptions`, `providerOptions`, `sdkKey`, `maxOutputTokens`, `temperature`, `topP`, `topK`, `message`, `unsupportedParts`, `normalizeMessages`, `applyCaching`, `variants`, `OUTPUT_TOKEN_MAX=32_000` | `packages/opencode/src/provider/transform.ts` |
| Auth storage (`auth.json`, `OPENCODE_AUTH_CONTENT`, `OAUTH_DUMMY_KEY`, oauth/api/wellknown), `OAUTH_DUMMY_KEY="opencode-oauth-dummy-key"` | `packages/opencode/src/auth/index.ts` |
| Provider auth methods (oauth/api), plugin hooks `chat.params`,`chat.headers`,`experimental.chat.system.transform` | `packages/opencode/src/provider/auth.ts`; `packages/opencode/src/session/llm.ts`; `packages/opencode/src/session/llm/request.ts` |
| **Session LLM orchestration**: runtime selection, `streamText`, headers, telemetry | `packages/opencode/src/session/llm.ts` |
| **Request lowering**: system prompt, messages, params, **`x-opencode-*` headers**, `User-Agent`, `USER_AGENT`, tool sorting/filtering, `strict:false`, `tool_choice` | `packages/opencode/src/session/llm/request.ts` |
| **System prompts** (`PROMPT_DEFAULT`, provider variants, `SystemPrompt.provider`, `.environment`, `.mcp`, `.skills`) | `packages/opencode/src/session/system.ts`; `packages/opencode/src/session/prompt/*.txt` (`default.txt`, `anthropic.txt`, `gpt.txt`, `gpt-astra.txt`, `gpt-codex`→`codex.txt`, `beast.txt`, `gemini.txt`, `kimi.txt`, `meta.txt`, `trinity.txt`) |
| Native LLM runtime (`@opencode-ai/llm`), runtime gate, apiKey resolution, provider fetch | `packages/opencode/src/session/llm/native-runtime.ts`; `packages/opencode/src/session/llm/native-request.ts`; `packages/opencode/src/session/llm/ai-sdk.ts` |
| `InstallationVersion`, `InstallationChannel`, `OPENCODE_VERSION`, `OPENCODE_CHANNEL` | `packages/core/src/installation/version.ts` |
| `OPENCODE_CLIENT`, `OPENCODE_EXPERIMENTAL_NATIVE_LLM`, `OPENCODE_MODELS_*`, `outputTokenMax`, etc. | `packages/opencode/src/effect/runtime-flags.ts`; `packages/core/src/flag.ts`; `packages/opencode/src/env` |
| **`@opencode-ai/llm` native wire protocol** (OpenAI Chat): body schema, lowering, SSE state machine, `/chat/completions`, `Framing.sse`, `[DONE]`, `content-type`, `Authorization` | `packages/llm/src/protocols/openai-chat.ts`; `packages/llm/src/protocols/openai-compatible-chat.ts`; `packages/llm/src/protocols/shared.ts` (`jsonPost`, `sseFraming`); `packages/llm/src/route/transport/http.ts`; `packages/llm/src/route/endpoint.ts`; `packages/llm/src/route/auth.ts`; `packages/llm/src/route/framing.ts`; `packages/llm/src/route/client.ts`; `packages/llm/src/route/protocol.ts`; `packages/llm/src/schema/*` |
| LLMRequest schema, `tool_choice`, generation params, `request.http` overlay + `PROTOCOL_BODY_OVERLAY_DENYLIST` | `packages/llm/src/schema/*`; `packages/llm/src/route/transport/http.ts` |
| **OpenCode Console / Zen server** (receives `x-opencode-*`, `"public"` key → anonymous, `allowAnonymous`, `x-org-id`, `x-opencode-endpoint-id`, `x-opencode-upstream-model-id`, `x-opencode-log-id`, rate limits, `zen/v1/*`, `inference/*`) | `packages/console/app/src/routes/zen/util/handler.ts`; `packages/console/app/src/routes/zen/v1/chat/completions.ts`; `.../zen/v1/messages.ts`; `.../zen/v1/responses.ts`; `.../zen/v1/models.ts`; `.../zen/v1/models/[model].ts`; `.../zen/v1/systemone.ts`; `packages/console/app/src/routes/zen/util/provider/*` |
| `OPENCODE_API_KEY` env name; `provider.key`; `apiKey`; `OAUTH_DUMMY_KEY` | `packages/core/src/plugin/provider/opencode.ts`; `packages/opencode/src/provider/provider.ts`; `packages/opencode/src/auth/index.ts`; `packages/opencode/package.json` |

### V2.4.5 (`repo`, `@opencode/cli@2.4.5`, `packages/ai`, `packages/core`)

| Concern | File |
|---|---|
| `opencode` provider, base URLs, auth, **per-API `metadataKey`**, anthropic/google/xai sub-bases, `statelessResponses`, bundled `opencode.json` catalog | `packages/ai/src/providers/opencode.ts`; `packages/ai/src/providers/catalog/opencode.json`; `packages/ai/src/provider.ts` (`Provider.make`,`Provider.apiKey`,`Provider.SettingsOf`,`Provider.entrypoint`); `packages/ai/src/providers/open-responses-options.ts`; `packages/ai/src/providers/openai-options.ts` |
| OpenCode device-OAuth + `apiKey="public"` + `OPENCODE_API_KEY` + `/api/config`, `x-org-id`, `hasKey` logic, disable paid models when keyless | `packages/core/src/plugin/provider/opencode.ts` |
| Wire protocols (native) | `packages/ai/src/protocols/openai-compatible-chat.ts`; `packages/ai/src/protocols/openai-chat.ts`(via openai-compatible); `packages/ai/src/protocols/anthropic-messages.ts`; `packages/ai/src/protocols/openai-responses.ts`; `packages/ai/src/protocols/gemini.ts`; `packages/ai/src/protocols/mistral-chat.ts`; `packages/ai/src/route/*`; `packages/ai/src/schema/*` |
| V2 inference base (`https://opencode.ai/inference/openai/v1`, `.../anthropic/v1`, `.../google/v1beta`, `.../xai/v1`, `.../mistral`, `.../minimax`, `.../byteplus/api/v3`, `.../systemone/v1`, `https://opencode.ai/inference/systemone/v1` + `TypeSafe-Danger-Zone-Images`) | `packages/ai/src/providers/opencode.ts` |

### `@ai-sdk/openai-compatible@2.0.41` (default V1 transport for `opencode`; `node_modules` / npm, not in repo)

`dist/index.js`: `createOpenAICompatible` → `POST {baseURL}/chat/completions`, `Authorization: Bearer <apiKey>`,
`withUserAgentSuffix(headers, "ai-sdk/openai-compatible/<V>")`; `@ai-sdk/provider-utils@4.0.23` `postToApi` adds
`withUserAgentSuffix(headers, "ai-sdk/provider-utils/<V>", getRuntimeEnvironmentUserAgent())`, `content-type: application/json`;
body fields `model,max_tokens,temperature,top_p,frequency_penalty,presence_penalty,stop,seed,response_format,user,
reasoning_effort,verbosity,messages,tools,tool_choice`, `stream:true`, `stream_options:{include_usage:true}`, plus
`providerOptions[providerOptionsName]` passthrough (`"opencode"`) minus known keys; `combineHeaders` shallow merge.

---

## 1. Endpoints

### 1.1 Provider id and base URLs

| Thing | Value (verified in source + live) |
|---|---|
| Provider id | `opencode` (`ProviderV2.ID.opencode`; `input.model.providerID.startsWith("opencode")`; model ref `opencode/<model>`; `providerID="opencode"`, `model.api.id=<model-id>`, **`model` field = bare model id** e.g. `big-pickle`, no `opencode/` prefix on the wire) |
| Provider `npm` (AI SDK pkg) | `@ai-sdk/openai-compatible` (models.dev default; per-model override `model.api.npm` / `model.provider.npm`, e.g. `@ai-sdk/anthropic`, `@ai-sdk/openai`, `@ai-sdk/google`; `models.*.provider.api` per-model base override; `${VAR}` env interpolation in baseURL) |
| **Inference base (OpenAI-compatible)** | `https://opencode.ai/inference/openai/v1` (models.dev `opencode.api`; V2 `packages/ai`) — live `GET /models` 200; `POST /chat/completions` |
| **Chat completions** | `POST {baseURL}/chat/completions` (`@ai-sdk/openai-compatible` `Endpoint.path("/chat/completions")`, `OpenAICompatibleChat`) |
| **OpenAI Responses** (V2 / `@ai-sdk/openai` / `recommended_api:"responses"` models) | `POST {baseURL}/responses`; base `https://opencode.ai/inference/openai/v1`; `statelessResponses`, `store:false`, `metadataKey:"openai"`, `native` defaults (`openAIDefaultOptions`) (`packages/ai/src/protocols/openai-responses.ts`; `packages/llm/src/protocols/openai-responses.ts`) |
| **Anthropic Messages** (`@ai-sdk/anthropic` models) | `POST {anthropicBase}/messages`; `anthropicBase=https://opencode.ai/inference/anthropic/v1`; `metadataKey:"anthropic"`; `Anthropic-Version`; `x-api-key` auth variant (`packages/ai/src/providers/opencode.ts`; console `/zen/v1/messages`) |
| **Gemini** (`@ai-sdk/google` models) | `https://opencode.ai/inference/google/v1beta`, `metadataKey:"google"`, `x-goog-api-key` auth variant; `:generateContent`/`:streamGenerateContent?alt=sse` (console `/zen/v1/models/[model]`) |
| **xAI** | `https://opencode.ai/inference/xai/v1`, `@ai-sdk/xai`, `metadataKey:"xai"` |
| **Mistral** | `https://opencode.ai/inference/...`, `@ai-sdk/mistral`, `metadataKey:"mistral"` |
| **SystemOne / decisions** | `https://opencode.ai/inference/systemone/v1`, `SystemOne`, header `TypeSafe-Danger-Zone-Images: true`, `OpenAIDecisions`, output `decision`; `recommended_api:"systemone"` model `jev-1.13-free` |
| **Model catalog (models.dev)** | `GET https://models.opencode.ai/api.json` (`ModelsDev`; `OPENCODE_MODELS_URL` override base; `OPENCODE_MODELS_PATH` local file; `OPENCODE_MODELS_DEV` baked snapshot; `Flag.OPENCODE_MODELS_URL`; `User-Agent: opencode/<channel>/<version>/<client>`; `Accept` not forced; 10s `Effect.timeout`; `HttpClient.retryTransient(times:2, exponential 200ms + jitter)`; `HttpClient.filterStatusOk`; cache file `<cache>/models.json` (or `models-<hash>.json`); **5-minute TTL**; atomic write under a lock) |
| **Model catalog (gateway)** | `GET {baseURL}/models` → `{object:"list", data:[...]}` (live on `https://opencode.ai/inference/openai/v1/models`, **no auth**, `cache-control: no-store`, `x-opencode-log-id`, `access-control-allow-headers: Content-Type, Authorization, X-Api-Key, X-Opencode-Org-Id, X-Org-Id, Anthropic-Version`, `access-control-allow-methods: GET, OPTIONS`, `access-control-allow-origin: *`, Cloudflare); per-model `GET /models/{model}`; `recommended_api`, `api.chat-completions.base_url`, `api.chat-completions.sdk`, `api.chat-completions.compatibility.reasoning_field="reasoning_content"`, `cost`, `limit`, `capabilities`, `modalities`, `family`, `owned_by="opencode"`, `status` |
| **Zen server alias** | `https://opencode.ai/zen/v1/{chat/completions,messages,responses,models,models/[model],systemone}` and `https://opencode.ai/zen/go/v1/*` (`packages/console`; live `GET https://opencode.ai/zen/v1/models` 200). The official **client** sends to `https://opencode.ai/inference/openai/v1`, but Zen is the receiving service; `zen/v1` routes map to `format:"oa-compat"/"anthropic"/"google"`. **Console `/inference/*` (`packages/ai`) and `/zen/v1/*` (`packages/console`) both terminate at the same gateway.** |
| **Console (control plane, NOT inference)** | `https://opencode.ai/console`; `GET /api/config`, `GET /api/user`, `GET /api/orgs`, `POST /auth/device/code`, `POST /auth/device/token`, `GET /api/...` (`packages/core/src/plugin/provider/opencode.ts`); `https://opencode.ai/auth`, `https://opencode.ai/console`; `OPENCODE_*` account; `api.opencode.ai` (`api.opencode.ai/get_github_app_installation`, GitHub agent; `defaultConsoleUrl=https://opencode.ai/console`) |

### 1.2 Exact inference path construction

V1 default (`@ai-sdk/openai-compatible`): `baseURL = provider.options.baseURL ?? model.api.url ?? "https://opencode.ai/inference/openai/v1"`; `withoutTrailingSlash(baseURL)`; URL = `new URL(baseURL + "/chat/completions" + (queryParams? "?"+qs:""))`; `model.api.url` `${VAR}` substitution from env. `options.baseURL` can be overridden in config; `model.provider.api` / `provider.api`; `model.api.id` = wire model id.

Native `@opencode-ai/llm`: `Endpoint.render` = `trimBaseUrl(baseURL) + path`, `+ endpoint.query`, `+ request.http.query`; `POST`. `request.http.body` overlay merged (`mergeJsonRecords`) but **`PROTOCOL_BODY_OVERLAY_DENYLIST`** forbids overlaying protocol-owned keys (`model,messages,input,content,contents,system,systemInstruction,system_instruction,tools,toolChoice,tool_choice,toolConfig,tool_config,tool_choice,stream,streamOptions,stream_options,temperature,topP,top_p,topK,top_k,maxTokens,max_tokens,frequencyPenalty,frequency_penalty,presencePenalty,presence_penalty,seed,stop,stopSequences,stop_sequences,thinking,responseFormat,response_format,generationConfig,inferenceConfig,tool_choice`, …).

---

## 2. Authentication

### 2.1 Free tier, no paid subscription (`opencode` provider, anonymous)

**Primary mechanism = ordinary API key header carrying the literal `public`.** When **no** credential is present,
`packages/core/src/plugin/provider/opencode.ts` sets **`provider.request.body.apiKey = "public"`**, and the V1 AI-SDK
layer maps `options.apiKey` → **`Authorization: Bearer public`** (`@ai-sdk/openai-compatible` `Authorization: Bearer <apiKey>`).
`hasKey = Boolean(process.env.OPENCODE_API_KEY || connected || provider.request.body.apiKey)`; keyless ⇒ `apiKey="public"`
**and every model with any `cost.input > 0` is `enabled=false`** (only free/cost-0 models remain). Gateway:
`rawZenApiKey === "public" ? undefined : rawZenApiKey`; `modelInfo.allowAnonymous` → free + keyless + `"free"`;
"Keyless requests for free models skip legacy checks and go straight to new inference."

**Credential precedence** (`packages/opencode/src/provider/provider.ts`; `packages/opencode/src/auth/index.ts`):
1. `OPENCODE_API_KEY` env (provider `env: ["OPENCODE_API_KEY"]`; provider key resolution reads it; `provider.options.apiKey` sets it explicitly; `options["apiKey"] ??= provider.key`; `provider.key` = stored credential; `withoutCredentials` strips `apiKey`/`headers` from merged remote body; `options["headers"]` merged provider-then-model; `model.headers`),
2. OpenCode account (`auth.json` / `OPENCODE_AUTH_CONTENT`, provider `opencode`, **OAuth** device flow or **API key** "service account"; `oauth.access`, refresh; org `x-org-id`/`X-Opencode-Org-Id`; `X-Api-Key`; `x-org-id` for `/api/config`),
3. literal **`public`**.

**Auth header emitted on inference** (`opencode` + `@ai-sdk/openai-compatible`): `Authorization: Bearer <apiKey|public|OPENCODE_API_KEY|oauth.access|"opencode-oauth-dummy-key">`. `OAUTH_DUMMY_KEY="opencode-oauth-dummy-key"` exists for OAuth providers needing a non-empty key. `provider.options.headers`/`model.headers` can add `X-Api-Key`, `x-org-id`, etc. (`combineHeaders`). Anthropic-format models use `x-api-key`; Google `x-goog-api-key`; `Anthropic-Version`. **No request signing, no TLS pinning, no client certs, no HMAC**; HTTPS only; standard `fetch`. `CORS allow-headers` on server includes `Content-Type, Authorization, X-Api-Key, X-Opencode-Org-Id, X-Org-Id, Anthropic-Version`.

### 2.2 Device OAuth flow (`opencode` account; NOT required for free models)

`packages/core/src/plugin/provider/opencode.ts`, `clientID="opencode-cli"`, `server=https://opencode.ai/console`
(`metadata.server` override; `defaultServer`):
1. `POST {server}/auth/device/code` JSON `{"client_id":"opencode-cli"}`, `Accept: application/json`, `Content-Type: application/json` → `{device_code, user_code, verification_uri_complete, expires_in, interval}`. Open `verification_uri_complete` (http/https only; resolved vs `{server}/`); instruct "Enter code: <user_code>"; `mode:"auto"`.
2. Poll `POST {server}/auth/device/token` JSON `{"grant_type":"urn:ietf:params:oauth:grant-type:device_code","device_code":...,"client_id":"opencode-cli"}` every `interval`s; `authorization_pending`→retry; `slow_down`→+5s; success `{access_token,refresh_token,expires_in}`; else fail. (V2 uses `pollInterval` 5m + jitter 1m in newer revisions; `org_id`.)
3. On success `GET {server}/api/user` + `GET {server}/api/orgs` (`Authorization: Bearer <access_token>`, `Accept: application/json`, concurrency 2); pick first org sorted by `name` then `id`; store credential `{type:"oauth", methodID:"device", access, refresh, expires: Date.now()+expires_in*1000, metadata:{server, accountID, email, orgID, orgName}}`.
4. Refresh `POST {server}/auth/device/token` `{"grant_type":"refresh_token","refresh_token":...,"client_id":"opencode-cli"}` → update `access`/`refresh`/`expires` (+ preserve metadata; `refresh` token rotation).
5. Remote provider pull `GET {server}/api/config`, `Authorization: Bearer <access|key>`, `Accept: application/json`, `x-org-id`, 404→none, `remote.config.provider`; merges provider+model headers/body (`withoutCredentials`), `model.api`/`provider.api`/`npm` overrides, `variants`, `status`, `enabled`, `cost`, `limit`; `ProviderAuth` plugin `authorize`/`callback`, `method:"auto"|"code"`, `type:"oauth"|"api"`; result `key`→`type:"api"`, or `refresh/access/expires`→`type:"oauth"`.

### 2.3 Auth storage (local, no secrets on wire except header)

`~/.local/share/opencode/auth.json` (`Global.Path.data`; key = providerID, trailing-`/` normalized; `0600`); `OPENCODE_AUTH_CONTENT` env JSON override; shapes `{"type":"api","key","metadata"}`, `{"type":"oauth","refresh","access","expires","accountId","enterpriseUrl"}`, `{"type":"wellknown","key","token"}`; `Auth.set/get/remove`. Console device tokens stored under provider `opencode`. **V2**: `@opencode` `Credential.OAuth` / `Credential` `Integration`, `Integration.MethodID "device"`, `Integration.ID "opencode"`, method `type:"oauth"`+`type:"key"`, `ctx.integration.connection.resolve`, `Credential.OAuth.make`, refresh hook; `Provider.apiKey(env)`/`Provider.apiKey(env,{header})`. **oc-bridge must never log/leak `apiKey`, `authorization`, `access`, `refresh`.**

---

## 3. Headers & Fingerprinting (exact, observed on the wire)

### 3.1 Per inference request (`POST {base}/chat/completions`, V1.19.6 default AI-SDK; **captured live**)

Emitted (`packages/opencode/src/session/llm/request.ts` `prepared.headers` + `@ai-sdk/openai-compatible` + `@ai-sdk/provider-utils`; `combineHeaders` shallow-merge, `withUserAgentSuffix`; provider/model `headers` merged; plugin `chat.headers` last; per-call `streamText({headers})`; `fetch` `AbortSignal`; `timeoutFetch`; Bun `fetch`):

| Header | Value |
|---|---|
| `Content-Type` | `application/json` (set after caller headers; native `jsonPost`) |
| `Authorization` | `Bearer <public \| OPENCODE_API_KEY \| oauth.access \| service-account key>` (`public` free) |
| `Accept` | `*/*` (no explicit `Accept`; streaming endpoint still used; server returns `text/event-stream`; models.dev fetch sends no forced Accept; console adds `Accept: application/json` only on its own control calls; native `Auth`/`Accept` not forcing SSE; `HttpClientRequest.acceptJson` used only for console `/api/config`,`/api/user`,`/api/orgs`, device auth, models.dev) |
| `User-Agent` | **`opencode/<InstallationVersion> ai-sdk/provider-utils/<V> runtime/<runtime>`**. Observed **`opencode/1.19.6 ai-sdk/provider-utils/4.0.23 runtime/bun/1.4.4`**. Construction: OpenCode `USER_AGENT="opencode/"+InstallationVersion`, then `@ai-sdk/openai-compatible` `withUserAgentSuffix(...,"ai-sdk/openai-compatible/2.0.41")`, then `@ai-sdk/provider-utils.postToApi` `withUserAgentSuffix(headers,"ai-sdk/provider-utils/4.0.23",getRuntimeEnvironmentUserAgent())`. **`ai-sdk/openai-compatible/2.0.41` is appended inside `config.headers()` then overwritten by the per-request `User-Agent` key in `combineHeaders`; observed final = `opencode/<v> ai-sdk/provider-utils/<v> runtime/...`.** `getRuntimeEnvironmentUserAgent()` = `runtime/browser` (window) \| `runtime/<navigator.userAgent.lower>` \| **`runtime/bun/<ver>` / `runtime/node.js/<process.version>`** \| `runtime/vercel-edge` \| `runtime/unknown`. Compiled CLI = `runtime/bun/<bun>`. models.dev uses `opencode/<channel>/<version>/<client>`. **`InstallationVersion`=build `OPENCODE_VERSION` else `"local"`; `InstallationChannel`=`OPENCODE_CHANNEL` else `"local"`. `npm` version `1.19.6`.** Model header `User-Agent` (models.dev `headers`/`options.headers`, plugin) can override base; suffixes still appended. **V2 `packages/ai`/`@opencode/cli`** native transport does **not** auto-append `ai-sdk/...`; it sends `User-Agent` you provide (OpenCode sets `opencode/<version>`/`x-opencode-*`). |
| `x-opencode-client` | `OPENCODE_CLIENT` else **`"cli"`** (`"acp"`,`"tui"`,`"desktop"`,…); **only when `providerID.startsWith("opencode")`**; read server-side |
| `x-opencode-session-id` | `<sessionID>` (`ses_...`); **always**; distinct from `x-opencode-session` |
| `x-opencode-session` | `<sessionID>`; **only `opencode*` providers**; read server-side (`""` default); stripped before upstream |
| `x-opencode-parent-session-id` | parent session id, optional; **only `opencode*` providers** |
| `x-opencode-request` | `<userMessageID>` (`msg_...`); **only `opencode*`**; read server-side; stripped before upstream |
| `x-opencode-project` | project id (`InstanceState.context.project.id`, `"global"`); **only `opencode*` + hasProject**; read server-side; stripped before upstream |
| `x-parent-session-id` | parent session id, optional (also on non-opencode) |
| `x-session-affinity` + `X-Session-Id` | `<sessionID>`; **non-`opencode` providers only** (provider stickiness); `x-session-affinity` also used by `@ai-sdk/openai-compatible` for cache |
| `x-org-id` / `X-Opencode-Org-Id` / `X-Org-Id` | org id; console `/api/config`, `@opencode` org; inference if configured; server `access-control-allow-headers` |
| `X-Api-Key` | alt to `Authorization` where supported (Anthropic `x-api-key`, `@ai-sdk/anthropic`; server `access-control-allow-headers`) |
| `Anthropic-Version` | `2023-06-01` for Anthropic-format (`@ai-sdk/anthropic`, `/zen/v1/messages`); server `access-control-allow-headers` |
| `x-goog-api-key` | Google-format auth variant |
| provider `options.headers`, `model.headers`, models.dev `headers`, plugin `chat.headers`, `request.http.headers`, `provider.request.headers` | merged (provider→model→plugin→native; later wins; case handling per `combineHeaders`/`Headers.set`); arbitrary `X-*` injectable; `http.headers` overlay in native |
| transport | `Content-Length`, `Host`, `Connection: keep-alive`, `Accept-Encoding: gzip, deflate, br, zstd`, `Accept: */*` (Bun `fetch` defaults); **HTTP/1.1** observed; HTTPS; proxy honored by Bun `fetch` (`HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY`); **no custom TLS, no pinning, no mTLS, no client-side cert, no keep-alive tuning, no explicit timeout header**; `timeoutFetch` aborts via `AbortSignal`: `chunkTimeout` (default **300000**; SSE idle → `ProviderError.ResponseStreamError("SSE read timed out")`, `wrapSSE` resets per chunk; `false`/≤0 disables), `headerTimeout` (default **300000**; `OPENAI_HEADER_TIMEOUT_DEFAULT=300000`; `false` disables; `timeoutController`), `timeout` (`AbortSignal.timeout`, `false`/`null`/`undefined` disables), `AbortSignal.any([...])`, caller `signal`, `chunkTimeout`/`headerTimeout` stripped before passing to `fetch`, `timeout:false` passed to Bun `fetch`, `options.fetch` custom fetch passthrough; `maxRetries: input.retries ?? 0` (AI SDK retries); `experimental_telemetry` (OTel `session.id`, `session.llm`, userId, sessionId; `OPENCODE_*OTLP*`/`experimental.openTelemetry`; `Flag.OPENCODE_CLIENT`) — **adds no wire headers**; `x-opencode-endpoint-id`,`x-opencode-upstream-model-id` (response, server→client), `x-opencode-log-id` (response); `x-real-ip` (server reads, not client) |
| title-gen vs main | identical header set; `x-opencode-*` same session; **second request in a turn** (title generator, `small`, `ProviderTransform.smallOptions`, no tools, `temperature:0.5`) — see §4.6 |

### 3.2 Native `@opencode-ai/llm` path (opt-in) headers

`packages/llm/src/route/transport/http.ts` `jsonRequestParts`: caller `input.headers(...)` + `request.http.headers`, then `Auth`, then `content-type: application/json` **last**; `Auth` bearer `authorization: Bearer <secret>`, `Auth.header(name)`, `Auth.apiKey`=bearer, `Auth.bearerHeader`, `Auth.none`, `Auth.headers`, `Auth.remove`, `Auth.andThen/orElse`, `MissingCredentialError`; `request.http.query`; `providerHeaders(provider.options.headers)` + session headers merged (`native-runtime`); `FetchHttpClient`. Same `x-opencode-*` set (`native-request` + session `request.ts`). V2 `packages/ai` `Provider.apiKey(env,{header})`, `mergeRequestOptions`, `metadataKey`, `request.headers`/`request.body`, `mergeJsonRecords`, `statelessResponses`. **No `ai-sdk/*` UA suffix** here.

### 3.3 Console control-plane headers

`Accept: application/json`, `Content-Type: application/json`, `Authorization: Bearer <token>`, `x-org-id`, `x-real-ip`, `x-opencode-*`, `user-agent` (logged), `X-Api-Key`(alt), `Anthropic-Version`. (`packages/console/.../handler.ts`.)

---

## 4. Payload & Streaming Schema

### 4.1 Wire body — `POST {base}/chat/completions` (OpenAI Chat Completions; `@ai-sdk/openai-compatible`; `@opencode-ai/llm` `OpenAIChat`)

**Always `stream: true`.** JSON. Field names (native `packages/llm` schema is authoritative; AI-SDK adds `user`,`response_format`,`verbosity`,`reasoning`,`store`,… passthrough):

```jsonc
{
  "model": "big-pickle",                       // bare wire id; NO "opencode/" prefix
  "messages": [ /* §4.2 */ ],
  "stream": true,
  "stream_options": { "include_usage": true }, // OpenCode forces include_usage=true ("includeUsage"; native always)
  "max_tokens": 32000,                         // OpenCode OUTPUT_TOKEN_MAX=32_000; min(model.limit.output, 32000) || 32000; flag OPENCODE_EXPERIMENTAL_OUTPUT_TOKEN_MAX; native generation.maxTokens
  "temperature": 0.5,                          // only if capabilities.temperature; agent.temperature ?? ProviderTransform.temperature(model); per-model rules; ABSENT otherwise; title-gen=0.5
  "top_p": 0.95,                               // ProviderTransform.topP per-model; ABSENT otherwise
  "top_k": 20,                                 // native only; ProviderTransform.topK per-model; NOT sent by @ai-sdk/openai-compatible chat body
  "frequency_penalty": 0,                      // optional
  "presence_penalty": 0,                       // optional
  "seed": 0,                                   // optional
  "stop": ["..."],                             // optional stop sequences
  "store": false,                              // OMITTED for V1 opencode @ai-sdk/openai-compatible (not set); store:false only for @ai-sdk/openai/azure/@ai-sdk/openai-known (ProviderTransform.options); V2 opencode OpenAI-Responses `statelessResponses` store:false; `store` passthrough if explicitly provided
  "reasoning_effort": "medium",                // per ProviderTransform.options; native OpenAIOptions.reasoningEffort
  "tools": [ { "type":"function", "function": { "name":"...", "description":"...", "parameters": { /* JSON Schema draft 2020-12, ToolSchemaProjection.openAI; sanitizeOpenAISchema; boolean schemas→{"type":"string"}; strict:false for openai/azure */ } } } ],
  "tool_choice": "auto",                       // "auto" | "none" | "required" | { "type":"function", "function": { "name":"..." } }; OpenCode sends "auto"; caller toolChoice auto/required/none
  // providerOptions passthrough under provider key "opencode" (@ai-sdk/openai-compatible providerOptionsName; providerID.split('.')[0]; sdkKey("@ai-sdk/openai-compatible")→"opencode"):  e.g. "providerOptions":{"opencode":{...}} is UNWRAPPED into top-level unknown fields by AI SDK; native merges request.http.body + providerOptions
  // provider-specific (NOT for big-pickle): "chat_template_args":{"enable_thinking":true} (opencode kimi-k2-thinking/glm-4.6), "promptCacheKey": <sessionID>, "include": [...], "reasoningSummary":"auto", "reasoningEffort":"medium", "textVerbosity":"low", "thinking": {...}, "toolStreaming":false, "store":false, ...
  // NOT sent for opencode openai-compatible big-pickle: max_completion_tokens, "n", "logit_bias", "response_format" unless requested, "user" unless set
}
```

**`ProviderTransform.options` defaults** (V1 `transform.ts`; merged provider→model→agent→variant→`chat.params`; `providerOptions` key `"opencode"`; `OUTPUT_TOKEN_MAX=32_000`): `store:false` for `@ai-sdk/openai`; `@ai-sdk/openai-compatible` **not** forced store:false on V1 (V2 forces); `toolStreaming:false` for non-claude anthropic; `chat_template_args.enable_thinking=true` for `opencode` `kimi-k2-thinking`/`glm-4.6`; `thinking`/`enable_thinking` per provider; `promptCacheKey=sessionID` for `@ai-sdk/openai`(+azure/xai/mistral/venice/`setCacheKey`) and **`providerID.startsWith("opencode")` + `gpt-5*`** (+`include`,`reasoningSummary:"auto"`); `reasoningEffort:"medium"` for `gpt-5*` (not `gpt-5-pro`/`gpt-5-chat`); `textVerbosity:"low"` narrow cases; `prompt_cache_key` deepinfra/cerebras; `includeUsage:true`. **`temperature`** per model (`north-mini-code`→1, claude→undefined, gemini rules, `glm-4.6/4.7`→1, `minimax-m2`→1, `kimi-k2*`→1/0.6, else undefined); **`topP`** per model; **`topK`** per model. `maxRetries:0` default. `experimental_repairToolCall`: lowercase match else `toolName:"invalid"` + JSON error; `_noop` tool when Copilot replay; tools sorted by name; `activeTools`; `chat.params`,`chat.headers`,`experimental.chat.system.transform`,`experimental_telemetry`; **`ProviderTransform.message`**: `unsupportedParts` (drop unsupported media→text; provider/model modalities), `normalizeMessages`, anthropic cache markers, providerOptions remap, `store!==true` strip `itemId`, `wrappedSystemUpdate`, system merge, image-as-user flush, `ProviderTransform.sanitizeOpenAISchema`. **`streamText` AI-SDK conversion** of `ModelMessage` → wire; `role:"system"` emitted as separate message in V1 (not hoisted to `system` field).

### 4.2 Messages

`role:"system"` `{role:"system",content:string}` (OpenCode prepends system block(s); `system[0]` header + rest; `isOpenaiOauth`/`isWorkflow` variants; native merges system → one system message + `wrappedSystemUpdate` into user).
`role:"user"` `content: string | Array<{type:"text",text}|{type:"image_url",image_url:{url: <dataURL|https URL>}}>` (native images `ProviderShared.IMAGE_MIMES`, `validateMedia`, data URL; OpenCode attachment conversion; non-image media dropped/converted; `@ai-sdk` provider variants e.g. `image`,`pdf`,`audio`,`video` → provider-specific parts). 
`role:"assistant"` `{role:"assistant", content: string|null, tool_calls?: [{id, type:"function", function:{name, arguments: <JSON STRING>}}], reasoning_content?: string}` (assistant reasoning preserved; native pulls `native.openaiCompatible.reasoning_content`; replay; `reasoning` parts → `reasoning_content` concatenated; `role:"assistant"` content `null` when only tool calls).
`role:"tool"` `{role:"tool", tool_call_id, content: string}` (native tool results text `\n`-joined; file results → text + appended `user` image message; `ProviderShared.toolResultText`; `ToolResultPart`; `part.result.type==="content"`; `experimental_repairToolCall` output as `invalid` tool; `Permission`-disabled tools excluded; `_noop`).
**Tool call args = JSON string** (`ProviderShared.encodeJson`), parsed back (`parseToolInput`; `ToolStream` accumulator across deltas; `index`; finish finalize; `experimental_repairToolCall`).

### 4.3 System prompt structure

`system = [ agent.prompt ?? SystemPrompt.provider(model), ...input.system, ...(user.system?[user.system]:[]) ]`, non-empty, `\n`-joined; `experimental.chat.system.transform`; `SystemPrompt.environment` (`You are powered by the model named X...`, `<env>`, working dir, workspace root, git, platform, date, `OPENCODE_CLIENT`, model, skills, MCP, references); `SystemPrompt.mcp`, `SystemPrompt.skills`. Emitted as leading `role:"system"` message(s) (V1; native single system message). `isOpenaiOauth`/`isWorkflow` → `instructions` / no system prepend. `small` title-gen uses its own `PROMPT` (`packages/opencode/src/session/prompt/title.txt` + agent `prompt`; captured exactly; `temperature:0.5`, `maxOutputTokens`, no tools). `PROMPT_DEFAULT` ("You are opencode, an interactive CLI tool…"), `PROMPT_ANTHROPIC`, `PROMPT_GPT`, `PROMPT_ASTRA`, `PROMPT_CODEX`, `PROMPT_BEAST`, `PROMPT_GEMINI`, `PROMPT_KIMI`, `PROMPT_META`, `PROMPT_TRINITY` chosen by `SystemPrompt.provider(model)`. Coding-agent `system` array + `input.system` + `user.system` + `agent.prompt`; `opencode` builds `messages=[...system, ...input.messages]`.

### 4.4 Tool/function-calling schema

`tools` array `{type:"function", function:{name, description, parameters}}`; `parameters` = JSON Schema (draft `https://json-schema.org/draft/2020-12/schema`, `type:"object"`, `properties`, `required`, `additionalProperties`, `$defs`, nested; `ToolSchemaProjection.openAI`, `modelCompatibility`, `sanitizeOpenAISchema`, boolean→`{"type":"string"}`; OpenAI `strict:false`; MCP/`jsonSchema`/`asSchema`; `invalid` tool; `activeTools`; `Permission.disabled`; `tools[k].strict=false` for `@ai-sdk/openai`/azure; sorted). `tool_choice` mapping. Tool result `role:"tool"`. **No built-in `web_search`/`code_interpreter` unless provider supports**; tools come from opencode `Tool` registry (`bash,edit,glob,grep,read,skill,task,todowrite,webfetch,websearch,write`, MCP, plugins; `invalid`,`_noop`). **V2 `packages/ai`** `ToolDefinition`, `ToolChoice`, `ToolSchemaProjection`, `ToolRuntime`, `toDefinitions`, `request.tools`, native tool `execute`, `ToolFailure`, `tool_choice`, `metadataKey`, `ToolSchemaCompatibility`.

### 4.5 ProviderOptions namespacing

`providerOptions[ key ]`, `key = sdkKey(npm) ?? providerID.split(".")[0]`. **`opencode` provider + `@ai-sdk/openai-compatible` → `"opencode"`.** `@ai-sdk/anthropic`→`"anthropic"`, `@ai-sdk/openai`→`"openai"`, `@ai-sdk/google`→`"google"`, `@ai-sdk/azure`→`{openai,azure}`, etc. `providerOptions`/`request.http.body` merged with `PROTOCOL_BODY_OVERLAY_DENYLIST`. V2 `packages/ai` `mergeRequestOptions`, `metadataKey`, per-API `native`, `statelessResponses`, `openAIDefaultOptions`. `request.body` provider-level merged (`withoutCredentials` strips `apiKey`,`headers`).

### 4.6 "small" auxiliary calls

`ProviderTransform.smallOptions`, `small=true`, `activeTools=[]`, `ProviderTransform.options`→`smallOptions`, `input.small`, `outputTokenMax`, `OPENCODE_*`; **title generation** (`session/prompt/title.txt`, `temperature:0.5`, no tools, `stream`,`include_usage`) issued **in addition** to the main request (observed 2 POSTs per `opencode run`); `x-opencode-*` identical; `x-opencode-request` = same user msg id for both; `maxOutputTokens`. Summary/other small models same shape. `maxRetries`, `ProviderError`, `ProviderAuth`, `OpencodePlugin`, etc.

### 4.7 SSE response schema (`Content-Type: text/event-stream`; `Framing.sse`; `Sse.decode`; UTF-8; `\n\n`; `event.data`; drop empty + `[DONE]`; `Retry`→empty; `data: [DONE]` terminal; `cache-control: no-cache`; `x-opencode-*` response headers)

Per `data:` JSON (`OpenAIChatEvent`, `OpenAICompatibleChatChunk`; usage chunk typically `choices:[]` + `usage`; `[DONE]`):
```jsonc
{
  "id": "chatcmpl-...", "object": "chat.completion.chunk", "created": 123, "model": "big-pickle",
  "choices": [ {
    "index": 0,
    "delta": {
      "role": "assistant",                     // usually only first chunk
      "content": "...",                        // string|null; incremental text
      "reasoning_content": "...",              // optional reasoning delta (also "reasoning" accepted by AI SDK; live `compatibility.reasoning_field="reasoning_content"`)
      "tool_calls": [ { "index": 0, "id": "call_...", "type": "function", "function": { "name": "...", "arguments": "<json-string-delta>" } } ], // optional; `id`/`name` nullable; `arguments` appended across chunks; `extra_content.google.thought_signature` optional
      "refusal": "..."                          // provider-dependent
    },
    "finish_reason": null                        // null|"stop"|"length"|"content_filter"|"function_call"|"tool_calls"|... ; mapped stop/length/content-filter/tool-calls/unknown; finalize on first non-null
  } ],
  "usage": null                                  // or { "prompt_tokens", "completion_tokens", "total_tokens", "prompt_tokens_details": {"cached_tokens"}, "completion_tokens_details": {"reasoning_tokens","accepted_prediction_tokens","rejected_prediction_tokens"} }
}
```
`choices[0]` used; `usage` last-wins accumulated; `reasoning_content`→reasoning events; `content`→text; `tool_calls`→tool accumulation; finish→finalize tools; usage→`Usage{inputTokens,outputTokens,totalTokens,nonCachedInputTokens=prompt-cached,cacheReadInputTokens=cached,reasoningTokens,providerMetadata:{openai:usage}}`; map→`LLMEvent`s (`step-start`,`text-delta`,`reasoning-delta`,`tool-*`,`finish`,`finish-step`,`usage`; `LLMEvent` schema `packages/llm/src/schema/events.ts`); non-stream `OpenAICompatibleChatResponseSchema` `{choices[0].message{content,reasoning_content|reasoning,tool_calls}, finish_reason, usage}` (non-stream still requested stream:true but server SSE; OpenCode uses streaming). Error bodies → `ProviderError`/`LLMError`/`APICallError`, `error` event, `ProviderShared.errorText`, `invalidRequest`, `x-opencode-*`, HTTP status; `wrapSSE` rejects → `ResponseStreamError`. Retry logic `ProviderError`, `session/retry.ts`, `GO_UPSELL_URL`, rate limits `packages/console` (`ipRateLimiter`,`modelTpsLimiter`,`modelTpmLimiter`,`trialLimiter`,`providerBudgetTracker`,`stickyProviderTracker`,`usageBatcher`,`trainingConsent`,`variant`; `x-opencode-*`; `x-real-ip`; `"free"`).

### 4.8 Native `@opencode-ai/llm` body (native runtime; same wire for OpenAI Chat)

`OpenAIChatBody`: `model`, `messages`, `tools`, `tool_choice`, `stream:true`, `stream_options:{include_usage:true}`, `store`, `reasoning_effort`, `max_tokens`, `temperature`, `top_p`, `frequency_penalty`, `presence_penalty`, `seed`, `stop`, + `OpenAIOptions` (`store`,`reasoningEffort`,`reasoningSummary`,`include`,`textVerbosity`,`promptCacheKey`,`forceReasoning`,…). `OpenAIReasoningEffort` values (`none,minimal,low,medium,high,xhigh`, per-model `WIDELY_SUPPORTED_EFFORTS`,`OPENAI_*`,`OpenAIOptions.isReasoningEffort`). `native-runtime` uses official wire names; `ProviderTransform.providerOptions` identity. `request.http` overlay + `ProviderShared.PROTOCOL_BODY_OVERLAY_DENYLIST`. `request.generation`. `model.compatibility`. `LLMRequest` `request.system`, `request.messages`, `request.tools`, `request.toolChoice`, `request.model`, `request.headers`, `request.http`, `request.metadata`, `native`, `providerOptions`. **V2 `packages/ai`** analogous.

---

## 5. Free Model Catalog & Rotation

### 5.1 Where free models come from

- **models.dev registry**: `GET https://models.opencode.ai/api.json` (`OPENCODE_MODELS_URL`; `OPENCODE_MODELS_PATH`; `OPENCODE_MODELS_DEV`; cache `models.json`, 5-min TTL; UA `opencode/<channel>/<version>/<client>`; retry/timeout; `OPENCODE_MODELS_DEV` baked). Provider `opencode` (`name:"OpenCode"`, `api:"https://opencode.ai/inference/openai/v1"`, `npm:"@ai-sdk/openai-compatible"`, `env:["OPENCODE_API_KEY"]`, `doc`). V2 additionally ships **bundled `packages/ai/src/providers/catalog/opencode.json`**.
- **Gateway**: `GET https://opencode.ai/inference/openai/v1/models` (no auth; also `/zen/v1/models`; `recommended_api`; `cost`; `limit`; `status`; `modalities`; `capabilities`; `family`; `release_date`; `owned_by`; `canonical_id`; `api.*`). 
- **Account remote**: `GET {console}/api/config` merges provider/models (auth); `hasKey`.
- **"OpenCode Free Models" = `opencode` provider models with `cost.input==0 && cost.output==0` (and cache read/write 0)**; keyless ⇒ paid models `enabled=false`, `apiKey="public"`, `modelInfo.allowAnonymous`. Free set changes over time; **`deprecated` filtered**; `OPENCODE_ENABLE_EXPERIMENTAL_MODELS`, `modelStatus`, `ProviderTransform.variants`, `reasoningVariants`, `experimental.modes`. **`oc-bridge` must fetch `GET {models_url}` + `GET {base_url}/models`, re-filter cost==0 & `status!="deprecated"`, cache, hot-reload, NOT hardcode.**

### 5.2 Current free model IDs (observed live `GET https://opencode.ai/inference/openai/v1/models`, cost-0 input+output; **changes weekly**; cross-check models.dev `opencode` + `https://opencode.ai/...`; **not a guarantee**; `oc-bridge` refresh)

- **Chat-completions free:** `big-pickle`, `mimo-v2.6-flash-free`, `deepseek-v4.1-flash-free`, `iceman-free`, `flint-40b-free`, `nemotron-3.5-super-vl-free`, `nemotron-3.5-lightning-free`, `hy4-flash-free`, `seaglass-alpha-free`.
- **Free + `recommended_api:"responses"`:** `subq-savant-1.4-free` (beta), `tinsel-alpha-free`.
- **Free + `recommended_api:"systemone"`:** `jev-1.13-free` (output `decision`, no tools).
- Historically-known free ids seen in models.dev snapshot (often `status:"deprecated"`, filter out): `grok-code`, `glm-4.7-free`, `glm-5-free`, `glm-5.3-flash-free`, `minimax-m2.1-free`, `minimax-m2.5-free`, `minimax-m3-free`, `minimax-m3.1-flash-free`, `kimi-k2.5-free`, `kimi-k2-thinking`, `qwen3.6-plus-free`, `qwen4-max-free`, `deepseek-v4-flash-free`, `mimo-v2.5-free`, `mimo-v2-pro-free`, `mimo-v2-omni-free`, `mimo-v2-flash-free`, `nemotron-3-*-free`, `nemotron-3.5-*-free`, `trinity-large-preview-free`, `ling-*-free`, `hy3-*-free`, `hy4-flash-free`, `space-bunny-free`, `big-pickle`, `gpt-5-nano`, `minimax-m2`, `glm-4.6`, `qwen3-coder`, `kimi-k2`, `claude-*` (paid—excluded keyless), `grok-code`, `big-pickle`, etc. **Authoritative = live fetch; do not ship a static list.**

### 5.3 Rotation / selection

No client-side free-model rotation/fallback in V1.19.6/V2.4.5: pick any cost-0 `enabled` model; `opencode/big-pickle` default-ish; `ProviderTransform.variants`/`reasoningVariants` (reasoning effort variants); `model.variants[variant]` merged into `providerOptions` (`user.model.variant`, `small`→`smallOptions`); `model.experimental.modes` extra ids; `ProviderTransform.providerOptions`; `native-runtime` fallback native→AI-SDK per request (not model rotation); `ProviderError`/retry (`maxRetries`, `session/retry.ts`, `ProviderError.*`, `GO_UPSELL_URL`, rate-limit/budget `packages/console`); server may rotate upstream `x-opencode-endpoint-id`,`x-opencode-upstream-model-id`,`proxyInference`,`stickyProviderTracker`,`x-opencode-endpoint-id`,`model.allowAnonymous`. `models.dev` re-fetched 5-min; provider reload `ProviderRefresh`/`ctx.catalog.reload()`, `Integration.Event.ConnectionUpdated`, `OPENCODE_MODELS_*`. **`oc-bridge` Go: hot-reload `profile.example.json`; re-poll `models_url` + `base_url/models`; filter cost-0; keep `free_models` snapshot; `model`→`api.id`; send `Authorization: Bearer public`; preserve `x-opencode-*`.**

---

## 6. Custom transport behavior (exact)

- Bun-compiled binary; **`fetch` = `globalThis.fetch`**; custom `options.fetch` wrapper supported; **no custom TLS / pinning / mTLS / cipher config / client cert / DNS / H2-specific**; HTTPS; proxy via env (Bun); gzip/brotli/zstd; keep-alive.
- `timeoutFetch` (`packages/opencode/src/provider/provider.ts`): `chunkTimeout` **300000**, `headerTimeout` **300000** (`false`→off; `OPENAI_HEADER_TIMEOUT_DEFAULT`), `timeout`, `AbortSignal.any`, `wrapSSE` per-chunk `setTimeout` → `ProviderError.ResponseStreamError`, `AbortController`, `AbortSignal.timeout`, `reader.cancel`, `timeout:false` to Bun, `chunkTimeout/headerTimeout` removed, `maxRetries`, `includeRawChunks`, `onError`, `experimental_repairToolCall`.
- `@ai-sdk/provider-utils`: `postJsonToApi`, `postToApi`, `getFromApi`, `combineHeaders`, `withUserAgentSuffix`, `normalizeHeaders`, `getRuntimeEnvironmentUserAgent`, `failedResponseHandler`/`APICallError`, `createJsonResponseHandler`, `EventSource`/SSE `createEventSourceResponseHandler`, `JsonToSseTransformStream`, `safeParseJSON`, `responseHandler`, `retryWithExponentialBackoff`, `isAbortError`, `download`, `withoutTrailingSlash`, `resolve`, `extractResponseHeaders`, `readResponseBody`, `isUrlSupported`, `validateTypes`, `standardSchema`, `tool`, `jsonSchema`, `asSchema`, `IdGenerator`, `generateId`, `getErrorMessage`, `injectJsonInstructionIntoMessages`, `prepareHeaders`, `removeUndefinedEntries`, `secureJsonParse`, `parseProviderOptions`, `loadOptionalSetting`, `loadApiKey`, `withoutTrailingSlash`, `asArray`, `generateId`, `callCallback`, `delayed`, `isNonNullable`, `safeValidateTypes`, `modelResolver`, `providerOptionsName`, `toCamelCase`, `isAbortError`, `getOriginalFetch`, `normalizeHeaders`, `uint8ArraySchema`, `convertAsyncIteratorToReadableStream`, `simulateReadableStream`, `noop`, `withAbort`, `throttle`, `mapValue`, `atomic`, `mergeAbortSignals`. (See `@ai-sdk/provider-utils@4.0.23` dist; referenced by `@ai-sdk/openai-compatible`.)
- `@opencode-ai/llm` native: `FetchHttpClient`, `HttpTransport.sseJson`, `Framing.sse`, `jsonPost`, `Auth`, `Endpoint`, `Protocol`, `Route`, `RequestExecutor`, `LLMClient`, `retry` not added (transport passthrough), `HttpClient` error mapping `LLMError`, `ProviderShared.eventError`, `invalidRequest`, `unsupportedContent`, `ProviderError`, `Sse`, `Json`, `mergeJsonRecords`.
- Retry on `@opencode-ai/core` `HttpClient.retryTransient(times:2, exponential 200ms jittered)` for **models.dev only**; inference retry `maxRetries` (default `0`; AI SDK default normally 2 but OpenCode passes `input.retries ?? 0`; native no retry) + `session/retry.ts`.
- `Provider` caching (`Hash.fast` key), `Npm.add` for non-bundled `@ai-sdk/*` (downloads into cache; **oc-bridge Go avoids this**), `Installation`, `Flag`, `OPENCODE_*` env.
- `experimental_telemetry`/OTel no wire change. `ProviderAuth` hooks no wire change. `request.http` overlay + denylist. `provider.request.headers/body` merged. `model.request.headers/body`. **`withoutCredentials`.**

---

## 7. What "identical to official client" minimally requires (Go `oc-bridge`)

1. `POST {base}/chat/completions`, `Content-Type: application/json`, `Accept: */*`, streaming `text/event-stream`.
2. `Authorization: Bearer public` (free; else `Bearer $OPENCODE_API_KEY`/oauth token/service-account; optional `x-org-id`; `X-Api-Key` alt; `x-api-key` for anthropic-format; `x-goog-api-key` for google-format).
3. `User-Agent: opencode/<client_version>` (+ matching `ai-sdk/provider-utils/<v> runtime/<...>` only if impersonating V1 AI-SDK exactly; **V2/native sends plain `opencode/<v>`**); `x-opencode-client`, `x-opencode-session`, `x-opencode-session-id`, `x-opencode-parent-session-id`, `x-opencode-request`, `x-opencode-project`, `x-parent-session-id`, `x-session-affinity`,`X-Session-Id` (non-opencode).
4. Body `model=<wire id>`, `messages`(system+user+assistant(+tool_calls/reasoning_content)+tool), `tools`, `tool_choice:"auto"`, `stream:true`, `stream_options.include_usage:true`, `max_tokens=min(limit.output,32000)`, optional `temperature/top_p/top_k/frequency_penalty/presence_penalty/seed/stop/store/reasoning_effort`, `providerOptions.opencode`, system `role:"system"` first.
5. Parse SSE `data:` JSON `choices[0].delta{content,reasoning_content,tool_calls}`, `finish_reason`, `usage`, `[DONE]`; accumulate `tool_calls` by `index`; reconstruct JSON `arguments`.
6. Free catalog: `GET https://models.opencode.ai/api.json` + `GET https://opencode.ai/inference/openai/v1/models`; filter `opencode`, cost-0, `status!="deprecated"`, `allowAnonymous`, `recommended_api=="chat-completions"` (for this path); cache 5m; hot-reload; `models_url`/`base_url`/`models_dev_url` in `profile.example.json`.
7. `timeoutFetch` semantics (300s header/chunk, `AbortSignal`, optional overall timeout; no custom TLS); `maxRetries`; `content-length`; `keep-alive`; `gzip/deflate/br/zstd`.
8. `apiKey="public"` literal; `OAUTH_DUMMY_KEY="opencode-oauth-dummy-key"`; `OPENCODE_API_KEY`; `OPENCODE_AUTH_CONTENT`; `~/.local/share/opencode/auth.json`; `OPENCODE_MODELS_*`; `OPENCODE_CLIENT`; `OPENCODE_EXPERIMENTAL_NATIVE_LLM`; `OPENCODE_EXPERIMENTAL_OUTPUT_TOKEN_MAX`.
9. Optional device OAuth `https://opencode.ai/console/auth/device/code|token`, `client_id="opencode-cli"`, refresh; `x-org-id`; `GET /api/config`. **Not required for free models.**

---

## 8. Confidence, evidence, maintenance

**Verified by reading source** (tag `v1.19.6`; `@opencode/cli@2.4.5`; `@ai-sdk/openai-compatible@2.0.41`; `@ai-sdk/provider-utils@4.0.23`): every file in §0. **Verified by live runtime capture** (`opencode-ai@1.19.6` darwin-arm64 `opencode run`, `opencode/big-pickle`, `OPENCODE_CONFIG`, `provider.opencode.options.baseURL`→local mock; `POST /inference/openai/v1/chat/completions`): headers in §3.1, body in §4.1, `Bearer public`, `x-opencode-*`, `tool_choice:"auto"`, `stream`,`stream_options`, `max_tokens:32000`, title-gen + main dual POST, `providerOptions` absence. **Verified live HTTP**: `GET https://models.opencode.ai/api.json`, `GET https://opencode.ai/inference/openai/v1/models`, `GET https://opencode.ai/zen/v1/models`, CORS headers, `x-opencode-log-id`, Cloudflare. 
**NOT verified:** paid path with real `OPENCODE_API_KEY`; real OAuth token round-trip; non-OpenAI-format models on `opencode` provider; V2.4.5 runtime capture (source-read only); exact server-internal `proxyInference` upstream transforms; per-model provider `native` extras; `providerOptions.opencode` extras for non-big-pickle models. **Free model IDs and `models.dev` content are time-varying**; re-fetch. **Weekly re-check:** re-`npm pack opencode-ai` + `@opencode/cli`, diff `packages/core/src/plugin/provider/opencode.ts`, `packages/opencode/src/session/llm/{request,llm}.ts`, `packages/opencode/src/provider/{provider,transform}.ts`, `packages/llm/src/protocols/openai-chat.ts`, `packages/ai/src/providers/opencode.ts`, `@ai-sdk/openai-compatible` version, `https://models.opencode.ai/api.json`, `GET {base}/models`.
**Storage:** all inspection in `/tmp/oc-inspect`, removed afterward; no `npm install`/`bun install`; only `npm pack` + `tar`; `du` verified.
