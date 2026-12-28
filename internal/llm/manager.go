package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// ProviderStore loads configured providers.
type ProviderStore interface {
	ListProviders(ctx context.Context, workspaceID string) ([]domain.LLMProvider, error)
	Provider(ctx context.Context, workspaceID, id string) (domain.LLMProvider, error)
}

// EnvConfig describes providers configured through environment variables.
type EnvConfig struct {
	AnthropicKey  string
	OpenAIKey     string
	OpenAIBaseURL string
	OllamaBaseURL string
	NvidiaKey     string
	DefaultModel  string
}

// Info is the public view of an available provider.
type Info struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	DefaultModel string `json:"defaultModel"`
	FromEnv      bool   `json:"fromEnv"`
}

// Manager resolves providers for a workspace (database first, then env).
type Manager struct {
	store ProviderStore
	vault *crypto.Vault
	env   EnvConfig
	mu    sync.Mutex
	cache map[string]Provider
	// specs is how each cached provider was built, for a process of its own
	// that must build the same one (the assistant role).
	specs map[string]Spec
}

// Spec is what Build needs to construct a provider. It holds the API key:
// it never leaves the machine, and is never logged or stored.
type Spec struct {
	Kind    string `json:"kind"`
	BaseURL string `json:"baseUrl,omitempty"`
	APIKey  string `json:"apiKey,omitempty"`
	Model   string `json:"model,omitempty"`
}

// Build constructs the provider a spec describes.
func (s Spec) Build() (Provider, error) { return Build(s.Kind, s.BaseURL, s.APIKey, s.Model) }

// Spec resolves a provider as Get does and says how it was built.
func (m *Manager) Spec(ctx context.Context, workspaceID, id string) (Spec, error) {
	_, info, err := m.Get(ctx, workspaceID, id)
	if err != nil {
		return Spec{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if sp, ok := m.specs[info.ID]; ok && info.FromEnv {
		return sp, nil
	}
	if sp, ok := m.specs[workspaceID+"/"+info.ID]; ok {
		return sp, nil
	}
	return Spec{}, fmt.Errorf("provider %s cannot be built in another process", info.ID)
}

// NewManager creates a manager.
func NewManager(store ProviderStore, vault *crypto.Vault, env EnvConfig) *Manager {
	return &Manager{store: store, vault: vault, env: env, cache: map[string]Provider{}, specs: map[string]Spec{}}
}

func (m *Manager) envProviders() []Info {
	var out []Info
	if m.env.AnthropicKey != "" {
		out = append(out, Info{ID: "env-anthropic", Kind: "anthropic", Name: "Claude (environment)", DefaultModel: "claude-opus-5-5", FromEnv: true})
	}
	if m.env.OpenAIKey != "" {
		out = append(out, Info{ID: "env-openai", Kind: "openai", Name: "OpenAI (environment)", FromEnv: true})
	}
	if m.env.NvidiaKey != "" {
		out = append(out, Info{ID: "env-nvidia", Kind: "nvidia", Name: "NVIDIA (environment)", FromEnv: true})
	}
	if m.env.OllamaBaseURL != "" {
		out = append(out, Info{ID: "env-ollama", Kind: "ollama", Name: "Ollama (environment)", FromEnv: true})
	}
	return out
}

// List returns every provider available to a workspace.
func (m *Manager) List(ctx context.Context, workspaceID string) ([]Info, error) {
	ps, err := m.store.ListProviders(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(ps)+3)
	for _, p := range ps {
		out = append(out, Info{ID: p.ID, Kind: p.Kind, Name: p.Name, DefaultModel: p.DefaultModel})
	}
	return append(out, m.envProviders()...), nil
}

// Invalidate drops a cached provider after it changes.
func (m *Manager) Invalidate(id string) {
	m.mu.Lock()
	delete(m.cache, id)
	delete(m.specs, id)
	m.mu.Unlock()
}

// ErrNoProvider says the workspace has no AI provider yet. It is the person's
// next step, not a fault of the server.
var ErrNoProvider = errors.New("no AI provider is configured: add one in Settings → Workspace → AI providers")

// ErrProviderNotFound: the provider asked for by id or name does not exist
// in the workspace (deleted, or remembered by a browser from another server).
var ErrProviderNotFound = errors.New("AI provider not found")

// Get resolves a provider by id; an empty id picks the first available.
func (m *Manager) Get(ctx context.Context, workspaceID, id string) (Provider, Info, error) {
	if id == "" {
		list, err := m.List(ctx, workspaceID)
		if err != nil {
			return nil, Info{}, err
		}
		if len(list) == 0 {
			return nil, Info{}, ErrNoProvider
		}
		id = list[0].ID
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.get(ctx, workspaceID, id)
}

// get is Get with the lock held.
func (m *Manager) get(ctx context.Context, workspaceID, id string) (Provider, Info, error) {
	switch id {
	case "env-anthropic":
		if m.env.AnthropicKey != "" {
			m.specs[id] = Spec{Kind: "anthropic", APIKey: m.env.AnthropicKey, Model: m.env.DefaultModel}
			p := m.cached(id, func() Provider { return NewAnthropic(m.env.AnthropicKey, "", m.env.DefaultModel) })
			return p, Info{ID: id, Kind: "anthropic", Name: "Claude (environment)", DefaultModel: p.DefaultModel(), FromEnv: true}, nil
		}
	case "env-openai":
		if m.env.OpenAIKey != "" {
			m.specs[id] = Spec{Kind: "openai", BaseURL: m.env.OpenAIBaseURL, APIKey: m.env.OpenAIKey}
			p := m.cached(id, func() Provider { return NewOpenAICompat("openai", m.env.OpenAIBaseURL, m.env.OpenAIKey, "") })
			return p, Info{ID: id, Kind: "openai", Name: "OpenAI (environment)", FromEnv: true}, nil
		}
	case "env-nvidia":
		if m.env.NvidiaKey != "" {
			m.specs[id] = Spec{Kind: "nvidia", APIKey: m.env.NvidiaKey}
			p := m.cached(id, func() Provider { return NewOpenAICompat("nvidia", NvidiaBaseURL, m.env.NvidiaKey, "") })
			return p, Info{ID: id, Kind: "nvidia", Name: "NVIDIA (environment)", FromEnv: true}, nil
		}
	case "env-ollama":
		if m.env.OllamaBaseURL != "" {
			m.specs[id] = Spec{Kind: "ollama", BaseURL: m.env.OllamaBaseURL}
			p := m.cached(id, func() Provider { return NewOpenAICompat("ollama", m.env.OllamaBaseURL+"/v1", "", "") })
			return p, Info{ID: id, Kind: "ollama", Name: "Ollama (environment)", FromEnv: true}, nil
		}
	}
	if p, ok := m.cache[workspaceID+"/"+id]; ok {
		return p, Info{ID: id, Kind: p.Kind(), DefaultModel: p.DefaultModel()}, nil
	}
	cfg, err := m.store.Provider(ctx, workspaceID, id)
	if err != nil {
		// Steps may name the provider as people see it ("NVIDIA"): one of the
		// workspace first, then one of the server's settings.
		called := func(name string) bool { return strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(id)) }
		found := false
		if ps, lerr := m.store.ListProviders(ctx, workspaceID); lerr == nil {
			for _, p := range ps {
				if called(p.Name) {
					cfg, found = p, true
					break
				}
			}
		}
		if !found {
			for _, p := range m.envProviders() {
				if called(p.Name) {
					return m.get(ctx, workspaceID, p.ID)
				}
			}
			return nil, Info{}, fmt.Errorf("%w: %s", ErrProviderNotFound, id)
		}
		if p, ok := m.cache[workspaceID+"/"+cfg.ID]; ok {
			return p, Info{ID: cfg.ID, Kind: cfg.Kind, Name: cfg.Name, DefaultModel: cfg.DefaultModel}, nil
		}
	}
	id = cfg.ID
	key := ""
	if len(cfg.APIKey) > 0 {
		b, err := m.vault.Decrypt(ctx, workspaceID, cfg.APIKey)
		if err != nil {
			return nil, Info{}, fmt.Errorf("decrypt provider key: %w", err)
		}
		key = string(b)
	}
	p, err := Build(cfg.Kind, cfg.BaseURL, key, cfg.DefaultModel)
	if err != nil {
		return nil, Info{}, err
	}
	m.cache[workspaceID+"/"+id] = p
	m.specs[workspaceID+"/"+id] = Spec{Kind: cfg.Kind, BaseURL: cfg.BaseURL, APIKey: key, Model: cfg.DefaultModel}
	return p, Info{ID: cfg.ID, Kind: cfg.Kind, Name: cfg.Name, DefaultModel: cfg.DefaultModel}, nil
}

func (m *Manager) cached(id string, mk func() Provider) Provider {
	if p, ok := m.cache[id]; ok {
		return p
	}
	p := mk()
	m.cache[id] = p
	return p
}

// NvidiaBaseURL is NVIDIA's hosted, OpenAI-compatible API (build.nvidia.com).
const NvidiaBaseURL = "https://integrate.api.nvidia.com/v1"

// Build constructs a provider from its configuration.
func Build(kind, baseURL, apiKey, model string) (Provider, error) {
	if url, ok := hostedURLs[kind]; ok {
		if baseURL == "" {
			baseURL = url
		}
		return NewOpenAICompat(kind, baseURL, apiKey, model), nil
	}
	switch kind {
	case "anthropic":
		return NewAnthropic(apiKey, baseURL, model), nil
	case "ollama":
		if baseURL == "" {
			baseURL = "http://localhost:11434"
		}
		return NewOpenAICompat("ollama", baseURL+"/v1", apiKey, model), nil
	case "codex":
		return NewCodex(baseURL, model), nil
	case "opencode":
		return NewOpenCode(baseURL, model), nil
	case "claudecode":
		return NewClaudeCode(baseURL, model), nil
	case "antigravity":
		return NewAntigravity(baseURL, model), nil
	case "openai_compat":
		if baseURL == "" {
			return nil, errors.New("base URL is required for OpenAI-compatible providers")
		}
		return NewOpenAICompat("openai_compat", baseURL, apiKey, model), nil
	}
	return nil, fmt.Errorf("unknown provider kind %q", kind)
}

// Complete implements nodes.LLM for AI nodes inside workflows.
func (m *Manager) Complete(ctx context.Context, req nodes.CompleteRequest) (string, error) {
	p, _, err := m.Get(ctx, req.WorkspaceID, req.ProviderID)
	if err != nil {
		return "", err
	}
	max := req.MaxTokens
	if max <= 0 {
		max = 16000
	}
	r := Request{Model: req.Model, System: req.System, MaxTokens: max, JSON: req.JSON, Effort: "low",
		Schema: req.Schema, Temperature: req.Temperature,
		Messages: []Message{{Role: "user", Parts: []Part{{Type: "text", Text: req.Prompt}}}}}
	resp, err := streamWithFallback(ctx, p, r)
	if err != nil {
		return "", err
	}
	if resp.StopReason == "refusal" {
		return "", errors.New("the model declined this request")
	}
	return resp.Message.Text(), nil
}
