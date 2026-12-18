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
}

// NewManager creates a manager.
func NewManager(store ProviderStore, vault *crypto.Vault, env EnvConfig) *Manager {
	return &Manager{store: store, vault: vault, env: env, cache: map[string]Provider{}}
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
	m.mu.Unlock()
}

// ErrNoProvider says the workspace has no AI provider yet. It is the person's
// next step, not a fault of the server.
var ErrNoProvider = errors.New("no AI provider is configured: add one in Settings → AI providers")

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
	switch id {
	case "env-anthropic":
		if m.env.AnthropicKey != "" {
			p := m.cached(id, func() Provider { return NewAnthropic(m.env.AnthropicKey, "", m.env.DefaultModel) })
			return p, Info{ID: id, Kind: "anthropic", Name: "Claude (environment)", DefaultModel: p.DefaultModel(), FromEnv: true}, nil
		}
	case "env-openai":
		if m.env.OpenAIKey != "" {
			p := m.cached(id, func() Provider { return NewOpenAICompat("openai", m.env.OpenAIBaseURL, m.env.OpenAIKey, "") })
			return p, Info{ID: id, Kind: "openai", Name: "OpenAI (environment)", FromEnv: true}, nil
		}
	case "env-nvidia":
		if m.env.NvidiaKey != "" {
			p := m.cached(id, func() Provider { return NewOpenAICompat("nvidia", NvidiaBaseURL, m.env.NvidiaKey, "") })
			return p, Info{ID: id, Kind: "nvidia", Name: "NVIDIA (environment)", FromEnv: true}, nil
		}
	case "env-ollama":
		if m.env.OllamaBaseURL != "" {
			p := m.cached(id, func() Provider { return NewOpenAICompat("ollama", m.env.OllamaBaseURL+"/v1", "", "") })
			return p, Info{ID: id, Kind: "ollama", Name: "Ollama (environment)", FromEnv: true}, nil
		}
	}
	if p, ok := m.cache[workspaceID+"/"+id]; ok {
		return p, Info{ID: id, Kind: p.Kind(), DefaultModel: p.DefaultModel()}, nil
	}
	cfg, err := m.store.Provider(ctx, workspaceID, id)
	if err != nil {
		// Steps may name the provider as people see it ("NVIDIA").
		found := false
		if ps, lerr := m.store.ListProviders(ctx, workspaceID); lerr == nil {
			for _, p := range ps {
				if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(id)) {
					cfg, found = p, true
					break
				}
			}
		}
		if !found {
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
	switch kind {
	case "anthropic":
		return NewAnthropic(apiKey, baseURL, model), nil
	case "openai":
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return NewOpenAICompat("openai", baseURL, apiKey, model), nil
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
	case "nvidia":
		if baseURL == "" {
			baseURL = NvidiaBaseURL
		}
		return NewOpenAICompat("nvidia", baseURL, apiKey, model), nil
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
