package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

// Profile mirrors oc-bridge/profile.example.json. Unknown fields are ignored.
// It is hot-reloadable (POST /admin/reload) and fully local; no network access
// is required to load it.
type Profile struct {
	Schema  string `json:"$schema"`
	Comment string `json:"_comment"`

	Provider string `json:"provider"`

	BaseURL             string `json:"base_url"`
	ChatCompletionsPath string `json:"chat_completions_path"`
	ResponsesPath       string `json:"responses_path"`
	ModelsPath          string `json:"models_path"`

	ModelsURL          string `json:"models_url"`
	ModelsDevURL       string `json:"models_dev_url"`
	ModelsDevSourceEnv string `json:"models_dev_source_env"`
	ModelsDevLocalEnv  string `json:"models_dev_local_env"`
	ModelsDevBakedEnv  string `json:"models_dev_baked_env"`

	ConsoleURL             string `json:"console_url"`
	ConsoleAPIConfigPath   string `json:"console_api_config_path"`
	ConsoleAPIUserPath     string `json:"console_api_user_path"`
	ConsoleAPIOrgsPath     string `json:"console_api_orgs_path"`
	ConsoleDeviceCodePath  string `json:"console_device_code_path"`
	ConsoleDeviceTokenPath string `json:"console_device_token_path"`
	OAuthClientID          string `json:"oauth_client_id"`

	AlternateBaseURLs map[string]string `json:"alternate_base_urls"`

	ClientVersion                string `json:"client_version"`
	CLIVersion                   string `json:"cli_version"`
	AISDKOpenAICompatibleVersion string `json:"ai_sdk_openai_compatible_version"`
	AISDKProviderUtilsVersion    string `json:"ai_sdk_provider_utils_version"`
	Runtime                      string `json:"runtime"`
	RuntimeVersion               string `json:"runtime_version"`
	Client                       string `json:"client"`

	Auth Auth `json:"auth"`

	Headers map[string]any `json:"headers"`

	XOpencodeProviderMatch        string `json:"x_opencode_provider_match"`
	XSessionAffinityProviderMatch string `json:"x_session_affinity_provider_match"`

	Defaults        Defaults        `json:"defaults"`
	FreeModelFilter FreeModelFilter `json:"free_model_filter"`
	FreeModels      []FreeModel     `json:"free_models"`

	ModelOverrides     map[string]any    `json:"model_overrides"`
	ExtraHeaders       map[string]string `json:"extra_headers"`
	ProviderOptions    map[string]any    `json:"provider_options"`
	ProviderOptionsKey string            `json:"provider_options_key"`
	HotReload          bool              `json:"hot_reload"`
	Notes              string            `json:"notes"`
}

// Auth mirrors profile.auth.
type Auth struct {
	Scheme             string         `json:"scheme"`
	Header             string         `json:"header"`
	APIKeyEnv          string         `json:"api_key_env"`
	APIKeyDefault      string         `json:"api_key_default"`
	APIKeyLiteralFree  string         `json:"api_key_literal_free"`
	OAuthDummyKey      string         `json:"oauth_dummy_key"`
	AuthFile           string         `json:"auth_file"`
	AuthContentEnv     string         `json:"auth_content_env"`
	ProviderKeyField   string         `json:"provider_key_field"`
	OrgIDHeaders       []string       `json:"org_id_headers"`
	APIKeyAltHeader    string         `json:"api_key_alt_header"`
	AnthropicKeyHeader string         `json:"anthropic_key_header"`
	GoogleKeyHeader    string         `json:"google_key_header"`
	AnthropicVersion   string         `json:"anthropic_version"`
	OAuth              map[string]any `json:"oauth"`
}

// Defaults mirrors profile.defaults.
type Defaults struct {
	Model                  string         `json:"model"`
	WireModel              string         `json:"wire_model"`
	Stream                 bool           `json:"stream"`
	StreamOptions          StreamOptions  `json:"stream_options"`
	MaxTokens              int            `json:"max_tokens"`
	OutputTokenMax         int            `json:"output_token_max"`
	OutputTokenMaxEnv      string         `json:"output_token_max_env"`
	MaxRetries             int            `json:"max_retries"`
	ToolChoice             string         `json:"tool_choice"`
	Store                  *bool          `json:"store"`
	IncludeUsage           bool           `json:"include_usage"`
	HeaderTimeoutMS        int            `json:"header_timeout_ms"`
	ChunkTimeoutMS         int            `json:"chunk_timeout_ms"`
	RequestTimeoutMS       *int           `json:"request_timeout_ms"`
	SSEDoneSentinel        string         `json:"sse_done_sentinel"`
	SSEContentType         string         `json:"sse_content_type"`
	ModelsCacheTTLMS       int            `json:"models_cache_ttl_ms"`
	ModelsFetchTimeoutMS   int            `json:"models_fetch_timeout_ms"`
	ModelsFetchRetries     int            `json:"models_fetch_retries"`
	ModelsFetchRetryBaseMS int            `json:"models_fetch_retry_base_ms"`
	TitleGeneration        map[string]any `json:"title_generation"`
}

// StreamOptions mirrors defaults.stream_options.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// FreeModelFilter mirrors profile.free_model_filter.
type FreeModelFilter struct {
	Provider                         string   `json:"provider"`
	RequireCostZero                  []string `json:"require_cost_zero"`
	ExcludeStatus                    []string `json:"exclude_status"`
	AllowAnonymous                   bool     `json:"allow_anonymous"`
	KeylessAPIKey                    string   `json:"keyless_api_key"`
	DisablePaidModelsWhenKeyless     bool     `json:"disable_paid_models_when_keyless"`
	RecommendedAPIForChatCompletions string   `json:"recommended_api_for_chat_completions"`
	RefreshFrom                      []string `json:"refresh_from"`
}

// FreeModel mirrors one profile.free_models entry.
type FreeModel struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Provider    string             `json:"provider"`
	API         string             `json:"api"`
	Cost        map[string]float64 `json:"cost"`
	Limit       ModelLimit         `json:"limit"`
	Reasoning   bool               `json:"reasoning"`
	ToolCall    bool               `json:"tool_call"`
	Modalities  Modalities         `json:"modalities"`
	Status      string             `json:"status"`
	ReleaseDate string             `json:"release_date"`
	Family      string             `json:"family"`
}

// ModelLimit mirrors model.limit. Fields may be null in JSON.
type ModelLimit struct {
	Context int  `json:"context"`
	Input   *int `json:"input"`
	Output  *int `json:"output"`
}

// Modalities mirrors model.modalities.
type Modalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

// chatCompletionsPath returns the inference path (default /chat/completions).
func (p *Profile) chatCompletionsPath() string {
	if p.ChatCompletionsPath == "" {
		return "/chat/completions"
	}
	return p.ChatCompletionsPath
}

// maxTokensCap returns the effective max_tokens ceiling (PROTOCOL: 32000).
func (p *Profile) maxTokensCap() int {
	cap := p.Defaults.OutputTokenMax
	if cap <= 0 {
		cap = p.Defaults.MaxTokens
	}
	if cap <= 0 {
		cap = 32000
	}
	return cap
}

// stream returns whether streaming is enabled by default (always true upstream).
func (p *Profile) stream() bool { return true }

// provider returns the provider id (default "opencode").
func (p *Profile) provider() string {
	if p.Provider == "" {
		return "opencode"
	}
	return p.Provider
}

// clientName returns x-opencode-client (default "cli").
func (p *Profile) clientName() string {
	if p.Client == "" {
		return "cli"
	}
	return p.Client
}

// keylessToken returns the literal token used when no real key is configured.
func (p *Profile) keylessToken() string {
	if p.Auth.APIKeyLiteralFree != "" {
		return p.Auth.APIKeyLiteralFree
	}
	if p.Auth.APIKeyDefault != "" {
		return p.Auth.APIKeyDefault
	}
	if p.FreeModelFilter.KeylessAPIKey != "" {
		return p.FreeModelFilter.KeylessAPIKey
	}
	return "public"
}

// resolveToken returns the upstream token. Never returns the bridge secret.
func (p *Profile) resolveToken() string {
	if env := p.Auth.APIKeyEnv; env != "" {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	// PROTOCOL §2.1: OpenCode's own OPENCODE_API_KEY, else literal "public".
	if v := os.Getenv("OPENCODE_API_KEY"); v != "" {
		return v
	}
	if p.Auth.APIKeyDefault != "" {
		return p.Auth.APIKeyDefault
	}
	return p.keylessToken()
}

// authHeader returns (header, value).
func (p *Profile) authHeader() (string, string) {
	header := p.Auth.Header
	if header == "" {
		header = "Authorization"
	}
	scheme := p.Auth.Scheme
	if scheme == "" {
		scheme = "Bearer"
	}
	value := p.resolveToken()
	if scheme != "" {
		value = scheme + " " + value
	}
	return header, value
}

// userAgent renders the PROTOCOL §3.1 User-Agent. Honors a profile template.
func (p *Profile) userAgent(runtimeVersion string) string {
	tmpl := ""
	if p.Headers != nil {
		if t, ok := p.Headers["User-Agent"].(string); ok {
			tmpl = t
		}
	}
	clientVersion := p.ClientVersion
	if clientVersion == "" {
		clientVersion = "1.19.6"
	}
	runtime := p.Runtime
	if runtime == "" {
		runtime = "bun"
	}
	if runtimeVersion == "" {
		runtimeVersion = p.RuntimeVersion
	}
	if runtimeVersion == "" {
		runtimeVersion = "1.4.4"
	}
	vars := map[string]string{
		"client_version":                   clientVersion,
		"ai_sdk_openai_compatible_version": p.AISDKOpenAICompatibleVersion,
		"ai_sdk_provider_utils_version":    p.AISDKProviderUtilsVersion,
		"runtime":                          runtime,
		"runtime_version":                  runtimeVersion,
		"client":                           p.clientName(),
	}
	if tmpl == "" {
		// opencode/<v> ai-sdk/provider-utils/<v> runtime/<r>/<rv>
		parts := []string{"opencode/" + clientVersion}
		if p.AISDKProviderUtilsVersion != "" {
			parts = append(parts, "ai-sdk/provider-utils/"+p.AISDKProviderUtilsVersion)
		}
		parts = append(parts, "runtime/"+runtime+"/"+runtimeVersion)
		return strings.Join(parts, " ")
	}
	if p.AISDKProviderUtilsVersion == "" {
		// Strip the suffix slot if no version configured.
		tmpl = strings.ReplaceAll(tmpl, "ai-sdk/provider-utils/${ai_sdk_provider_utils_version}", "")
		tmpl = strings.ReplaceAll(tmpl, "ai-sdk/provider-utils/ ", "")
		tmpl = strings.TrimSpace(strings.Join(strings.Fields(tmpl), " "))
	}
	return strings.TrimSpace(substitute(tmpl, vars))
}

// substitute replaces ${key} occurrences.
func substitute(s string, vars map[string]string) string {
	out := s
	for k, v := range vars {
		out = strings.ReplaceAll(out, "${"+k+"}", v)
	}
	return out
}

// matchProvider reports whether providerID matches the opencode pattern ("opencode*").
func matchProvider(pattern, providerID string) bool {
	if pattern == "" {
		pattern = "opencode*"
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(providerID, strings.TrimSuffix(pattern, "*"))
	}
	return providerID == pattern
}

// freeModelIDs returns bare ids of free models.
func (p *Profile) freeModelIDs() []string {
	ids := make([]string, 0, len(p.FreeModels))
	for _, m := range p.FreeModels {
		ids = append(ids, m.ID)
	}
	return ids
}

// isFreeModel reports whether a wire id (or opencode/<id>) is in free_models.
func (p *Profile) isFreeModel(wireID string) bool {
	wireID = stripProviderPrefix(p.provider(), wireID)
	for _, m := range p.FreeModels {
		if m.ID == wireID {
			return true
		}
	}
	return false
}

// stripProviderPrefix removes a leading "<provider>/" from a model reference.
func stripProviderPrefix(provider, id string) string {
	if provider != "" {
		if rest, ok := strings.CutPrefix(id, provider+"/"); ok {
			return rest
		}
	}
	return id
}

// resolveModel validates/normalizes a requested model. Returns wire id + ok.
func (p *Profile) resolveModel(requested string) (string, bool) {
	provider := p.provider()
	requested = strings.TrimSpace(requested)
	if requested == "" {
		def := p.Defaults.Model
		if def == "" {
			def = p.Defaults.WireModel
		}
		if def == "" && len(p.FreeModels) > 0 {
			def = p.FreeModels[0].ID
		}
		wire := stripProviderPrefix(provider, def)
		if p.Defaults.WireModel != "" {
			wire = p.Defaults.WireModel
		}
		if wire == "" {
			return "", false
		}
		// Default fallback is allowed even if not explicitly listed.
		return wire, true
	}
	wire := stripProviderPrefix(provider, requested)
	if p.isFreeModel(wire) {
		return wire, true
	}
	// Allow exact match on full "opencode/<id>".
	if p.isFreeModel(requested) {
		return wire, true
	}
	return wire, false
}

// Store is a concurrency-safe hot-reloadable profile holder.
type Store struct {
	mu      sync.RWMutex
	p       *Profile
	source  string // "file:<path>" or "env:PROFILE_JSON"
	path    string
	jsonEnv string
}

func newStore(p *Profile, source, path, jsonEnv string) *Store {
	return &Store{p: p, source: source, path: path, jsonEnv: jsonEnv}
}

func (s *Store) Get() *Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.p
}

func (s *Store) Source() string { return s.source }

// Reload re-reads the profile (env PROFILE_JSON takes precedence over file).
func (s *Store) Reload() error {
	p, source, err := loadProfile(s.jsonEnv, s.path)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.p = p
	s.source = source
	s.mu.Unlock()
	return nil
}

func (s *Store) Set(p *Profile) {
	s.mu.Lock()
	s.p = p
	s.mu.Unlock()
}

// loadProfile reads PROFILE_JSON env, else file at path. No network.
func loadProfile(jsonEnv, path string) (*Profile, string, error) {
	envName := "PROFILE_JSON"
	if jsonEnv != "" {
		envName = jsonEnv
	}
	if raw := os.Getenv(envName); raw != "" {
		var p Profile
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, "", fmt.Errorf("parse %s: %w", envName, err)
		}
		applyDefaults(&p)
		return &p, "env:" + envName, nil
	}
	if path == "" {
		path = "./profile.example.json"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read profile %s: %w", path, err)
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, "", fmt.Errorf("parse profile %s: %w", path, err)
	}
	applyDefaults(&p)
	return &p, "file:" + path, nil
}

func applyDefaults(p *Profile) {
	if p.Provider == "" {
		p.Provider = "opencode"
	}
	if p.BaseURL == "" {
		p.BaseURL = "https://opencode.ai/inference/openai/v1"
	}
	if p.ChatCompletionsPath == "" {
		p.ChatCompletionsPath = "/chat/completions"
	}
	if p.ModelsPath == "" {
		p.ModelsPath = "/models"
	}
	if p.ClientVersion == "" {
		p.ClientVersion = "1.19.6"
	}
	if p.Runtime == "" {
		p.Runtime = "bun"
	}
	if p.Client == "" {
		p.Client = "cli"
	}
	if p.XOpencodeProviderMatch == "" {
		p.XOpencodeProviderMatch = "opencode*"
	}
	if p.Defaults.MaxTokens == 0 {
		p.Defaults.MaxTokens = 32000
	}
	if p.Defaults.OutputTokenMax == 0 {
		p.Defaults.OutputTokenMax = 32000
	}
	if p.Defaults.ToolChoice == "" {
		p.Defaults.ToolChoice = "auto"
	}
	if p.Defaults.HeaderTimeoutMS == 0 {
		p.Defaults.HeaderTimeoutMS = 300000
	}
	if p.Defaults.ChunkTimeoutMS == 0 {
		p.Defaults.ChunkTimeoutMS = 300000
	}
	if p.Defaults.ModelsCacheTTLMS == 0 {
		p.Defaults.ModelsCacheTTLMS = 300000
	}
	if p.Defaults.SSEDoneSentinel == "" {
		p.Defaults.SSEDoneSentinel = "[DONE]"
	}
	if p.Defaults.SSEContentType == "" {
		p.Defaults.SSEContentType = "text/event-stream"
	}
	// stream_options.include_usage default true; stream always true upstream.
	p.Defaults.Stream = true
	p.Defaults.StreamOptions.IncludeUsage = true
	if p.Auth.Header == "" {
		p.Auth.Header = "Authorization"
	}
	if p.Auth.Scheme == "" {
		p.Auth.Scheme = "Bearer"
	}
	if p.Auth.APIKeyDefault == "" {
		p.Auth.APIKeyDefault = "public"
	}
	if p.Auth.APIKeyLiteralFree == "" {
		p.Auth.APIKeyLiteralFree = "public"
	}
	if p.Auth.OAuthDummyKey == "" {
		p.Auth.OAuthDummyKey = "opencode-oauth-dummy-key"
	}
	if p.Auth.APIKeyEnv == "" {
		p.Auth.APIKeyEnv = "OPENCODE_API_KEY"
	}
	if p.ProviderOptionsKey == "" {
		p.ProviderOptionsKey = "opencode"
	}
}
