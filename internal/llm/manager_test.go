package llm

import (
	"context"
	"errors"
	"testing"

	"capivaraflow/internal/domain"
)

type providerStore []domain.LLMProvider

func (s providerStore) ListProviders(context.Context, string) ([]domain.LLMProvider, error) {
	return s, nil
}

func (s providerStore) Provider(_ context.Context, _, id string) (domain.LLMProvider, error) {
	for _, p := range s {
		if p.ID == id {
			return p, nil
		}
	}
	return domain.LLMProvider{}, errors.New("not found")
}

func TestGetByName(t *testing.T) {
	m := NewManager(providerStore{{ID: "p1", Kind: "ollama", Name: "NVIDIA", BaseURL: "http://localhost:1"}}, nil, EnvConfig{})
	for _, ref := range []string{"p1", "NVIDIA", "nvidia"} {
		_, info, err := m.Get(context.Background(), "ws", ref)
		if err != nil || info.ID != "p1" {
			t.Fatalf("%s: %+v %v", ref, info, err)
		}
	}
	if _, _, err := m.Get(context.Background(), "ws", "other"); err == nil {
		t.Fatal("an unknown provider was found")
	}
}

// A provider the workspace does not have is ErrProviderNotFound, so callers
// can tell it from a provider that exists but fails.
func TestGetUnknownProvider(t *testing.T) {
	m := NewManager(providerStore{{ID: "p1", Kind: "ollama", Name: "NVIDIA", BaseURL: "http://localhost:1"}}, nil, EnvConfig{})
	if _, _, err := m.Get(context.Background(), "ws", "gone"); !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("err = %v, want ErrProviderNotFound", err)
	}
}
