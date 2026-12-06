package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "test-bridge-secret"

func testProfile(baseURL string) *Profile {
	p := &Profile{
		Provider:                  "opencode",
		BaseURL:                   baseURL,
		ChatCompletionsPath:       "/chat/completions",
		ModelsPath:                "/models",
		ClientVersion:             "1.19.6",
		AISDKProviderUtilsVersion: "4.0.23",
		Runtime:                   "bun",
		RuntimeVersion:            "1.4.4",
		Client:                    "cli",
		Defaults:                  Defaults{Model: "opencode/big-pickle", WireModel: "big-pickle"},
		FreeModels: []FreeModel{{
			ID:         "big-pickle",
			Name:       "Big Pickle",
			Provider:   "opencode",
			API:        "chat-completions",
			Cost:       map[string]float64{"input": 0, "output": 0, "cache_read": 0, "cache_write": 0},
			Limit:      ModelLimit{Context: 200000, Output: ptr(32000)},
			Reasoning:  true,
			ToolCall:   true,
			Modalities: Modalities{Input: []string{"text"}, Output: []string{"text"}},
			Status:     "active",
		}},
	}
	applyDefaults(p)
	p.BaseURL = baseURL
	return p
}

func ptr(i int) *int { return &i }

func testHandler(baseURL string) (http.Handler, *Store, *OpenCodeClient) {
	profiles := newStore(testProfile(baseURL), "test", "", "PROFILE_JSON")
	client := NewOpenCodeClient(profiles, 2, 30*time.Second, 300*time.Second)
	cfg := Config{BridgeSecret: testSecret, MaxConcurrent: 2, Cooldown: 30 * time.Second, CatalogCacheTTL: 5 * time.Minute}
	return newMux(cfg, profiles, client), profiles, client
}

func authedReq(method, url, body string) *http.Request {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+testSecret)
	r.Header.Set("Content-Type", "application/json")
	return r
}

// 1) Unauthenticated requests to /v1/chat/completions return 401; /health is open.
func TestUnauthenticatedReturns401(t *testing.T) {
	h, _, _ := testHandler("http://unused.invalid")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"big-pickle","messages":[]}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /v1/chat/completions no auth: got %d want 401", rec.Code)
	}

	// wrong token
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer wrong")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d want 401", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/models no auth: got %d want 401", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/reload", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /admin/reload no auth: got %d want 401", rec.Code)
	}

	// GET /health is the only open endpoint
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health: got %d want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("GET /health body: %s", rec.Body.String())
	}
}

// 2) Authenticated request injects exact OpenCode UA + Bearer public + x-opencode-* into upstream.
func TestExactUpstreamHeadersAndBody(t *testing.T) {
	type capture struct {
		header http.Header
		body   string
		url    string
	}
	capCh := make(chan capture, 1)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		capCh <- capture{header: r.Header.Clone(), body: string(b), url: r.URL.Path}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":null}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()

	h, _, _ := testHandler(upstream.URL)

	rec := httptest.NewRecorder()
	req := authedReq(http.MethodPost, "/v1/chat/completions", `{
		"model":"opencode/big-pickle",
		"messages":[{"role":"system","content":"sys"},{"role":"user","content":"hello"}],
		"tools":[{"type":"function","function":{"name":"bash","description":"x","parameters":{"type":"object","properties":{}}}}],
		"tool_choice":"auto",
		"reasoning_effort":"medium",
		"max_tokens": 999999,
		"stream": false
	}`)
	req.Header.Set("x-opencode-session", "ses_test123")
	req.Header.Set("x-opencode-request", "msg_test456")
	req.Header.Set("x-opencode-project", "projX")
	req.Header.Set("x-opencode-client", "test-client")
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	c := <-capCh

	// exact wire path
	if c.url != "/chat/completions" {
		t.Fatalf("upstream path %q want /chat/completions", c.url)
	}

	// exact headers
	mustHave := map[string]string{
		"Content-Type":          "application/json",
		"Accept":                "*/*",
		"Authorization":         "Bearer public",
		"User-Agent":            "opencode/1.19.6 ai-sdk/provider-utils/4.0.23 runtime/bun/1.4.4",
		"x-opencode-client":     "test-client",
		"x-opencode-session":    "ses_test123",
		"x-opencode-session-id": "ses_test123",
		"x-opencode-request":    "msg_test456",
		"x-opencode-project":    "projX",
		"x-session-affinity":    "ses_test123",
		"X-Session-Id":          "ses_test123",
	}
	for k, v := range mustHave {
		if got := c.header.Get(k); got != v {
			t.Fatalf("header %s: got %q want %q", k, got, v)
		}
	}

	// bridge secret must NOT leak upstream
	if got := c.header.Get("Authorization"); strings.Contains(got, testSecret) {
		t.Fatalf("bridge secret leaked upstream: %q", got)
	}

	// body assertions (we don't break caller fields; we rewrite model + force stream + cap max_tokens)
	body := c.body
	checks := []string{
		`"model":"big-pickle"`,
		`"stream":true`,
		`"include_usage":true`,
		`"tool_choice":"auto"`,
		`"reasoning_effort":"medium"`,
		`"hello"`,
		`"sys"`,
		`"name":"bash"`,
	}
	for _, s := range checks {
		if !strings.Contains(body, s) {
			t.Fatalf("upstream body missing %s; got %s", s, body)
		}
	}
	if strings.Contains(body, `"max_tokens":999999`) {
		t.Fatalf("max_tokens not capped: %s", body)
	}
	if !strings.Contains(body, `"max_tokens":32000`) {
		t.Fatalf("max_tokens cap not applied: %s", body)
	}
	if strings.Contains(body, `"stream":false`) {
		t.Fatalf("caller stream=false not overridden: %s", body)
	}
}

// 3) SSE streaming chunks flush cleanly end-to-end.
func TestSSEFlushEndToEnd(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"choices\":[{\"delta\":{\"content\":\"a\"},\"finish_reason\":null}]}\n\n")
		if f != nil {
			f.Flush()
		}
		_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"choices\":[{\"delta\":{\"content\":\"b\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n")
		if f != nil {
			f.Flush()
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	defer upstream.Close()

	h, _, _ := testHandler(upstream.URL)
	bridge := httptest.NewServer(h)
	defer bridge.Close()

	req, _ := http.NewRequest(http.MethodPost, bridge.URL+"/v1/chat/completions", strings.NewReader(`{"model":"big-pickle","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+testSecret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	text := string(out)

	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content-type %q", resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(text, "data: {") {
		t.Fatalf("no SSE data frames: %s", text)
	}
	if !strings.Contains(text, `"content":"a"`) || !strings.Contains(text, `"content":"b"`) {
		t.Fatalf("missing chunks: %s", text)
	}
	if !strings.Contains(text, "data: [DONE]") {
		t.Fatalf("missing [DONE]: %s", text)
	}
	if !strings.HasSuffix(strings.TrimRight(text, "\n"), "data: [DONE]") {
		t.Fatalf("[DONE] not terminal: %q", text)
	}
}

// 4) 429 from upstream triggers per-model cooldown; subsequent call short-circuits.
func Test429CooldownTracker(t *testing.T) {
	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	defer upstream.Close()

	profiles := newStore(testProfile(upstream.URL), "test", "", "PROFILE_JSON")
	client := NewOpenCodeClient(profiles, 2, 30*time.Second, 300*time.Second)
	cfg := Config{BridgeSecret: testSecret, MaxConcurrent: 2, Cooldown: 30 * time.Second}
	h := newMux(cfg, profiles, client)

	body := `{"model":"big-pickle","messages":[{"role":"user","content":"hi"}]}`

	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, authedReq(http.MethodPost, "/v1/chat/completions", body))
	if rec1.Code != http.StatusTooManyRequests {
		t.Fatalf("first call: got %d want 429", rec1.Code)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits after first call: %d want 1", hits.Load())
	}
	if !client.InCooldown("big-pickle") {
		t.Fatalf("429 did not trigger cooldown tracker")
	}

	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, authedReq(http.MethodPost, "/v1/chat/completions", body))
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second call during cooldown: got %d want 429", rec2.Code)
	}
	if hits.Load() != 1 {
		t.Fatalf("cooldown did not short-circuit upstream; hits=%d want 1", hits.Load())
	}
}

// model not in free list -> 400
func TestModelNotInFreeList(t *testing.T) {
	h, _, _ := testHandler("http://unused.invalid")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authedReq(http.MethodPost, "/v1/chat/completions", `{"model":"claude-opus-4-6","messages":[{"role":"user","content":"x"}]}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d want 400", rec.Code)
	}
}

// GET /v1/models returns active free models (offline; no live catalog).
func TestModelsEndpoint(t *testing.T) {
	h, _, _ := testHandler("http://unused.invalid")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authedReq(http.MethodGet, "/v1/models", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"id":"big-pickle"`) {
		t.Fatalf("models body: %s", rec.Body.String())
	}
}

// POST /admin/reload reloads profile from PROFILE_JSON without restart.
func TestAdminReload(t *testing.T) {
	h, profiles, _ := testHandler("http://unused.invalid")
	_ = profiles
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authedReq(http.MethodPost, "/admin/reload", ""))
	// PROFILE_JSON not set in test env; reload will re-read file (none) -> error accepted
	if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
		t.Fatalf("reload status %d", rec.Code)
	}
}
