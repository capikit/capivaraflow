package domain

import "time"

// Credential is a named secret bundle. Data is always encrypted at rest and is
// never exposed to the agent or returned by the API.
type Credential struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Data        []byte `json:"-"`
	// Connected is set for connections that sign in to an account (not stored).
	Connected *bool     `json:"connected,omitempty"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// LLMProvider is a configured model provider.
type LLMProvider struct {
	ID           string    `json:"id"`
	WorkspaceID  string    `json:"workspaceId"`
	Kind         string    `json:"kind"` // anthropic | openai | ollama | openai_compat
	Name         string    `json:"name"`
	BaseURL      string    `json:"baseUrl"`
	APIKey       []byte    `json:"-"`
	HasAPIKey    bool      `json:"hasApiKey"`
	DefaultModel string    `json:"defaultModel"`
	CreatedAt    time.Time `json:"createdAt"`
}
