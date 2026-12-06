package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	profiles, err := loadProfileStore(cfg)
	if err != nil {
		log.Fatalf("profile: %v", err)
	}

	headerTimeout := time.Duration(profiles.Get().Defaults.HeaderTimeoutMS) * time.Millisecond
	client := NewOpenCodeClient(profiles, cfg.MaxConcurrent, cfg.Cooldown, headerTimeout)
	client.runtimeVersion = os.Getenv("OC_RUNTIME_VERSION")

	handler := newMux(cfg, profiles, client)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0, // streaming; rely on ctx + idle timeout
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("oc-bridge listening on %s (provider=%s base=%s client_version=%s free_models=%d max_concurrent=%d live_catalog=%v)",
		cfg.ListenAddr, profiles.Get().provider(), profiles.Get().BaseURL, profiles.Get().ClientVersion,
		len(profiles.Get().FreeModels), client.Capacity(), cfg.EnableLiveCatalog)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %v", err)
	}
}

// Config is process-level configuration (env). Profile data lives in Profile.
type Config struct {
	ListenAddr        string
	BridgeSecret      string
	ProfilePath       string
	ProfileJSONEnv    string
	MaxConcurrent     int
	Cooldown          time.Duration
	EnableLiveCatalog bool
	CatalogCacheTTL   time.Duration
}

func loadConfig() (Config, error) {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listenAddr := "0.0.0.0:" + port
	if explicit := os.Getenv("LISTEN_ADDR"); explicit != "" {
		listenAddr = explicit
	}

	secret := os.Getenv("BRIDGE_SECRET")
	if secret == "" && os.Getenv("ALLOW_INSECURE_DEV") != "1" {
		return Config{}, errors.New("BRIDGE_SECRET is unset; refusing to start (fail closed). Set BRIDGE_SECRET or ALLOW_INSECURE_DEV=1 for local tests")
	}

	profilePath := os.Getenv("PROFILE_PATH")
	if profilePath == "" {
		profilePath = "./profile.example.json"
	}

	maxConcurrent := 2
	if v := os.Getenv("MAX_CONCURRENT_REQUESTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			maxConcurrent = n
		}
	}

	cooldown := 30 * time.Second
	if v := firstEnv("OC_429_COOLDOWN_MS", "COOLDOWN_MS", "RATE_LIMIT_COOLDOWN_MS"); v != "" {
		if ms, err := strconv.Atoi(v); err == nil && ms >= 0 {
			cooldown = time.Duration(ms) * time.Millisecond
		}
	}

	cfg := Config{
		ListenAddr:        listenAddr,
		BridgeSecret:      secret,
		ProfilePath:       profilePath,
		ProfileJSONEnv:    "PROFILE_JSON",
		MaxConcurrent:     maxConcurrent,
		Cooldown:          cooldown,
		EnableLiveCatalog: os.Getenv("ENABLE_LIVE_CATALOG") == "1",
		CatalogCacheTTL:   5 * time.Minute,
	}
	return cfg, nil
}

func firstEnv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

func loadProfileStore(cfg Config) (*Store, error) {
	p, source, err := loadProfile(cfg.ProfileJSONEnv, cfg.ProfilePath)
	if err != nil {
		return nil, err
	}
	return newStore(p, source, cfg.ProfilePath, cfg.ProfileJSONEnv), nil
}

func newMux(cfg Config, profiles *Store, client *OpenCodeClient) http.Handler {
	mux := http.NewServeMux()
	gate := newAuthGate(cfg.BridgeSecret)

	catalog := &catalogCache{ttl: cfg.CatalogCacheTTL}

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		p := profiles.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"status":           "ok",
			"client_version":   p.ClientVersion,
			"free_model_count": len(p.FreeModels),
			"active_requests":  client.Active(),
		})
	})

	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		p := profiles.Get()
		models := p.FreeModels
		if cfg.EnableLiveCatalog {
			if refreshed, ok := catalog.refresh(r.Context(), client, p); ok {
				models = refreshed
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"object": "list",
			"data":   models,
		})
	})

	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		// Read + validate body (map so we never break caller fields).
		raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": "read body"}})
			return
		}
		defer r.Body.Close()
		var body map[string]any
		if len(strings.TrimSpace(string(raw))) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": "empty body"}})
			return
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": "invalid JSON: " + err.Error()}})
			return
		}
		if body == nil {
			body = map[string]any{}
		}

		p := profiles.Get()
		meta := sessionMetaFromRequest(r, p)
		// allow explicit session/request override via body too
		if v, ok := body["_session_id"].(string); ok && v != "" {
			meta.SessionID = v
		}
		if v, ok := body["_request_id"].(string); ok && v != "" {
			meta.RequestID = v
		}

		ctx := r.Context()
		if err := client.ChatCompletion(ctx, w, body, meta); err != nil {
			// Response already written for handled cases; nothing more to add.
			return
		}
	})

	mux.HandleFunc("POST /admin/reload", func(w http.ResponseWriter, r *http.Request) {
		if err := profiles.Reload(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":           "reloaded",
			"source":           profiles.Source(),
			"free_model_count": len(profiles.Get().FreeModels),
		})
	})

	return gate.wrap(mux)
}

// catalogCache caches live catalog refreshes (5m). Only used when ENABLE_LIVE_CATALOG=1.
type catalogCache struct {
	mu     sync.Mutex
	ttl    time.Duration
	at     time.Time
	models []FreeModel
}

func (c *catalogCache) refresh(ctx context.Context, client *OpenCodeClient, p *Profile) ([]FreeModel, bool) {
	c.mu.Lock()
	if len(c.models) > 0 && time.Since(c.at) < c.ttl {
		models := c.models
		c.mu.Unlock()
		return models, true
	}
	c.mu.Unlock()

	source := p.ModelsDevURL
	if source == "" {
		source = p.ModelsURL
	}
	if source == "" {
		return nil, false
	}
	// Reuse the same http client; only invoked when explicitly enabled.
	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, source, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent(client.runtimeVersion))
	resp, err := client.http.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, false
	}
	models, ok := parseFreeModelsFromCatalog(body, p.provider())
	if !ok || len(models) == 0 {
		return nil, false
	}
	c.mu.Lock()
	c.models = models
	c.at = time.Now()
	c.mu.Unlock()
	return models, true
}

// parseFreeModelsFromCatalog filters cost-0, non-deprecated, provider-matching
// models from a models.dev-style or gateway-style catalog.
func parseFreeModelsFromCatalog(body []byte, provider string) ([]FreeModel, bool) {
	// models.dev: { "<provider>": { "models": {...} } }
	var dev map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(body, &dev); err == nil {
		if prov, ok := dev[provider]; ok {
			return filterFree(prov.Models, provider), true
		}
	}
	// gateway: { "object":"list","data":[ ... ] }
	var list struct {
		Data []FreeModel `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err == nil && len(list.Data) > 0 {
		out := []FreeModel{}
		for _, m := range list.Data {
			if isCostZero(m.Cost) && !strings.EqualFold(m.Status, "deprecated") {
				if m.Provider == "" {
					m.Provider = provider
				}
				out = append(out, m)
			}
		}
		return out, true
	}
	return nil, false
}

func filterFree(models map[string]json.RawMessage, provider string) []FreeModel {
	out := []FreeModel{}
	for id, raw := range models {
		var m FreeModel
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		if m.ID == "" {
			m.ID = id
		}
		if m.Provider == "" {
			m.Provider = provider
		}
		if isCostZero(m.Cost) && !strings.EqualFold(m.Status, "deprecated") {
			out = append(out, m)
		}
	}
	return out
}

func isCostZero(cost map[string]float64) bool {
	if len(cost) == 0 {
		return false
	}
	for _, v := range cost {
		if v > 0 {
			return false
		}
	}
	return true
}
