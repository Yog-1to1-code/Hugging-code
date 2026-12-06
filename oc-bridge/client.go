package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// errIdleTimeout indicates no SSE bytes arrived within chunkTimeout.
var errIdleTimeout = errors.New("SSE read timed out")

// errCooldown indicates the model is in a 429 cooldown; request not sent upstream.
var errCooldown = errors.New("model in 429 cooldown")

// OpenCodeClient speaks OpenCode's exact wire protocol to a single outbound
// model gateway. It never sends the bridge secret upstream.
type OpenCodeClient struct {
	http     *http.Client
	profiles *Store
	sem      chan struct{}
	active   atomic.Int64

	mu          sync.Mutex
	cooldowns   map[string]time.Time // model -> until
	cooldownDur time.Duration

	providerMatch  string
	runtimeVersion string
}

// NewOpenCodeClient builds a client. headerTimeout ~ PROTOCOL 300s; chunk
// idle timeout enforced manually; no custom TLS.
func NewOpenCodeClient(profiles *Store, maxConcurrent int, cooldown time.Duration, headerTimeout time.Duration) *OpenCodeClient {
	if maxConcurrent < 1 {
		maxConcurrent = 2
	}
	if cooldown <= 0 {
		cooldown = 30 * time.Second
	}
	if headerTimeout <= 0 {
		headerTimeout = 300 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: headerTimeout, // PROTOCOL headerTimeout=300s
		ForceAttemptHTTP2:     true,
	}
	return &OpenCodeClient{
		http:        &http.Client{Transport: transport, Timeout: 0}, // no whole-request timeout; idle handled per-chunk
		profiles:    profiles,
		sem:         make(chan struct{}, maxConcurrent),
		cooldowns:   make(map[string]time.Time),
		cooldownDur: cooldown,
	}
}

// Active returns in-flight upstream requests.
func (c *OpenCodeClient) Active() int64 { return c.active.Load() }

// Capacity returns the semaphore capacity.
func (c *OpenCodeClient) Capacity() int { return cap(c.sem) }

// InCooldown reports whether model is currently cooling down after a 429.
func (c *OpenCodeClient) InCooldown(model string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until, ok := c.cooldowns[model]; ok {
		if time.Now().Before(until) {
			return true
		}
		delete(c.cooldowns, model)
	}
	return false
}

func (c *OpenCodeClient) setCooldown(model string, d time.Duration) {
	if d <= 0 {
		d = c.cooldownDur
	}
	c.mu.Lock()
	c.cooldowns[model] = time.Now().Add(d)
	c.mu.Unlock()
}

// CooldownRemaining returns time left on a model's cooldown.
func (c *OpenCodeClient) CooldownRemaining(model string) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until, ok := c.cooldowns[model]; ok {
		if d := time.Until(until); d > 0 {
			return d
		}
	}
	return 0
}

// SessionMeta carries session/request identifiers for x-opencode-* headers.
type SessionMeta struct {
	SessionID       string
	ParentSessionID string
	RequestID       string
	ProjectID       string
	Client          string
	// Optional org + extra passthrough.
	OrgID string
	Extra map[string]string
}

// sessionMetaFromRequest pulls session headers supplied by the caller; missing
// values are generated. Provider is always "opencode*" for oc-bridge.
func sessionMetaFromRequest(r *http.Request, p *Profile) SessionMeta {
	h := r.Header
	m := SessionMeta{
		SessionID: firstNonEmpty(
			h.Get("x-opencode-session"),
			h.Get("x-opencode-session-id"),
			h.Get("X-Session-Id"),
			h.Get("x-session-affinity"),
		),
		ParentSessionID: firstNonEmpty(h.Get("x-opencode-parent-session-id"), h.Get("x-parent-session-id")),
		RequestID:       h.Get("x-opencode-request"),
		ProjectID:       firstNonEmpty(h.Get("x-opencode-project"), "global"),
		Client:          firstNonEmpty(h.Get("x-opencode-client"), p.clientName()),
		OrgID:           firstNonEmpty(h.Get("x-org-id"), h.Get("X-Opencode-Org-Id"), h.Get("X-Org-Id")),
	}
	if m.SessionID == "" {
		m.SessionID = newSessionID()
	}
	if m.RequestID == "" {
		m.RequestID = newMessageID()
	}
	return m
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// upstreamURL builds {baseURL}{chatCompletionsPath}.
func (c *OpenCodeClient) upstreamURL() string {
	p := c.profiles.Get()
	base := strings.TrimRight(p.BaseURL, "/")
	path := p.chatCompletionsPath()
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

// ChatCompletion validates + applies defaults, then streams SSE back to dst.
// ctx cancellation aborts the upstream request (AbortSignal equivalent).
func (c *OpenCodeClient) ChatCompletion(ctx context.Context, w http.ResponseWriter, body map[string]any, meta SessionMeta) error {
	p := c.profiles.Get()

	requested, _ := body["model"].(string)
	wire, ok := p.resolveModel(requested)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]any{
				"type":    "invalid_request_error",
				"message": "model is not in the free models list; omit 'model' to use profile default",
				"model":   requested,
			},
		})
		return errModelNotFree
	}

	// Per-model 429 cooldown: don't hammer OpenCode.
	if c.InCooldown(wire) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": map[string]any{
				"type":           "rate_limit_error",
				"message":        "model cooldown after upstream 429",
				"model":          wire,
				"retry_after_ms": c.CooldownRemaining(wire).Milliseconds(),
			},
		})
		return errCooldown
	}

	// Semaphore: bound concurrency like a single interactive client.
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.sem }()

	c.active.Add(1)
	defer c.active.Add(-1)

	upstreamBody := buildUpstreamBody(body, wire, p)

	payload, err := json.Marshal(upstreamBody)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": err.Error()}})
		return err
	}

	// Optional overall timeout (PROTOCOL requestTimeout; default none).
	reqCtx := ctx
	var cancel context.CancelFunc
	if p.Defaults.RequestTimeoutMS != nil && *p.Defaults.RequestTimeoutMS > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, time.Duration(*p.Defaults.RequestTimeoutMS)*time.Millisecond)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.upstreamURL(), bytes.NewReader(payload))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"type": "upstream_error", "message": err.Error()}})
		return err
	}
	c.applyHeaders(req, p, meta)

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err() // client cancellation
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"type": "upstream_error", "message": err.Error()}})
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		// Read small body for passthrough, record cooldown, do not relay stream.
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		c.setCooldown(wire, retryAfter(resp.Header, c.cooldownDur))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		if len(msg) > 0 {
			_, _ = w.Write(msg)
		} else {
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","message":"upstream 429"}}`))
		}
		return errCooldown
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(msg)
		return errUpstreamStatus
	}

	return relaySSE(reqCtx, w, resp.Body, p.Defaults.ChunkTimeoutMS, p.Defaults.SSEDoneSentinel)
}

var (
	errModelNotFree   = errors.New("model not in free list")
	errUpstreamStatus = errors.New("upstream non-2xx")
)

// applyHeaders sets PROTOCOL §3.1 headers. Never forwards caller Authorization.
func (c *OpenCodeClient) applyHeaders(req *http.Request, p *Profile, meta SessionMeta) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")

	// Authorization: Bearer public | OPENCODE_API_KEY | oauth token; NOT bridge secret.
	header, value := p.authHeader()
	req.Header.Set(header, value)

	req.Header.Set("User-Agent", p.userAgent(c.runtimeVersion))

	provider := p.provider()
	if matchProvider(p.XOpencodeProviderMatch, provider) {
		req.Header.Set("x-opencode-client", meta.Client)
		req.Header.Set("x-opencode-session", meta.SessionID)
		req.Header.Set("x-opencode-session-id", meta.SessionID)
		req.Header.Set("x-opencode-request", meta.RequestID)
		if meta.ProjectID != "" {
			req.Header.Set("x-opencode-project", meta.ProjectID)
		}
		if meta.ParentSessionID != "" {
			req.Header.Set("x-opencode-parent-session-id", meta.ParentSessionID)
		}
	}
	// Session affinity (and non-opencode variant); harmless on opencode.
	req.Header.Set("x-session-affinity", meta.SessionID)
	req.Header.Set("X-Session-Id", meta.SessionID)
	if meta.ParentSessionID != "" {
		req.Header.Set("x-parent-session-id", meta.ParentSessionID)
	}
	// Org id (console org); only when configured.
	if meta.OrgID != "" {
		for _, name := range p.Auth.OrgIDHeaders {
			req.Header.Set(name, meta.OrgID)
		}
		if len(p.Auth.OrgIDHeaders) == 0 {
			req.Header.Set("x-org-id", meta.OrgID)
		}
	}

	// Extra per-request headers.
	for k, v := range meta.Extra {
		if k == "" {
			continue
		}
		req.Header.Set(k, v)
	}

	// Profile-level static extra headers (never credentials from caller).
	for k, v := range p.ExtraHeaders {
		req.Header.Set(k, v)
	}
	// profile.headers templated session keys (x-opencode-*) are already covered;
	// merge any profile header entries that aren't structural/secret.
	if p.Headers != nil {
		for k, raw := range p.Headers {
			v, ok := raw.(string)
			if !ok || v == "" || isStructuralHeader(k) {
				continue
			}
			if _, already := req.Header[k]; already {
				continue
			}
			// skip templated entries we construct ourselves
			if strings.Contains(v, "${") {
				continue
			}
			req.Header.Set(k, v)
		}
	}
}

func isStructuralHeader(k string) bool {
	switch strings.ToLower(k) {
	case "content-type", "accept", "user-agent", "authorization", "content-length", "host",
		"x-opencode-client", "x-opencode-session", "x-opencode-session-id", "x-opencode-request",
		"x-opencode-project", "x-opencode-parent-session-id", "x-parent-session-id",
		"x-session-affinity", "x-session-id", "extra", "accept-encoding", "connection":
		return true
	}
	return false
}

// buildUpstreamBody applies profile defaults without breaking caller fields.
func buildUpstreamBody(in map[string]any, wireModel string, p *Profile) map[string]any {
	out := make(map[string]any, len(in)+8)
	for k, v := range in {
		out[k] = v
	}
	// Rewrite model to bare wire id.
	out["model"] = wireModel
	// Never let caller smuggle a different provider key / streaming off.
	out["stream"] = true // PROTOCOL: always stream upstream
	so, _ := out["stream_options"].(map[string]any)
	if so == nil {
		so = map[string]any{}
	}
	so["include_usage"] = true
	out["stream_options"] = so

	cap := p.maxTokensCap()
	if mt, ok := toFloat(out["max_tokens"]); ok {
		if mt > float64(cap) {
			out["max_tokens"] = cap
		}
	} else if _, hasMC := out["max_completion_tokens"]; !hasMC {
		out["max_tokens"] = p.Defaults.MaxTokens
		if p.Defaults.MaxTokens <= 0 || p.Defaults.MaxTokens > cap {
			out["max_tokens"] = cap
		}
	}
	// tool_choice default only if absent.
	if _, has := out["tool_choice"]; !has {
		out["tool_choice"] = p.Defaults.ToolChoice
	}
	return out
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}
	return 0, false
}

func retryAfter(h http.Header, def time.Duration) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	return def
}

// relaySSE streams upstream SSE to w with per-chunk idle timeout + flushing.
func relaySSE(ctx context.Context, w http.ResponseWriter, src io.Reader, chunkTimeoutMS int, doneSentinel string) error {
	if doneSentinel == "" {
		doneSentinel = "[DONE]"
	}
	idle := time.Duration(chunkTimeoutMS) * time.Millisecond
	if idle <= 0 {
		idle = 300 * time.Second
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return errors.New("streaming unsupported")
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	type readResult struct {
		data []byte
		err  error
	}
	ch := make(chan readResult)
	go func() {
		defer close(ch)
		for {
			buf := make([]byte, 8192)
			n, err := src.Read(buf)
			if n > 0 {
				select {
				case ch <- readResult{data: append([]byte(nil), buf[:n]...)}:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					select {
					case ch <- readResult{err: io.EOF}:
					case <-ctx.Done():
					}
					return
				}
				select {
				case ch <- readResult{err: err}:
				case <-ctx.Done():
				}
				return
			}
		}
	}()

	timer := time.NewTimer(idle)
	defer timer.Stop()
	var pending []byte
	seenDone := false

	flush := func() { flusher.Flush() }

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errIdleTimeout
		case r, ok := <-ch:
			if !ok {
				// stream ended
				if !seenDone {
					writeSSE(w, flusher, doneSentinel)
				}
				return nil
			}
			if r.err != nil {
				if r.err == io.EOF {
					if !seenDone {
						writeSSE(w, flusher, doneSentinel)
					}
					return nil
				}
				return r.err
			}
			// raw passthrough + flush; track [DONE] across chunk boundaries
			pending = append(pending, r.data...)
			if len(pending) > 64*1024 {
				pending = pending[len(pending)-4096:]
			}
			if bytes.Contains(pending, []byte(doneSentinel)) {
				seenDone = true
			}
			if _, err := w.Write(r.data); err != nil {
				return err
			}
			flush()
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idle)
		}
	}
}

func writeSSE(w io.Writer, flusher http.Flusher, data string) {
	_, _ = w.Write([]byte("data: " + data + "\n\n"))
	flusher.Flush()
}
