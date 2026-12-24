package nodes

import (
	"context"
	"encoding/json"
	"errors"
)

// ToolLLM is implemented by LLMs that can hold a conversation with tool
// calls (the AI agent step). Check for it with a type assertion on LLM().
type ToolLLM interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// ErrNoToolCalls is returned (wrapped) by Chat when the chosen provider
// cannot call tools from a workflow step.
var ErrNoToolCalls = errors.New("this AI provider cannot call tools from a workflow step")

// ChatRequest is a multi-turn request with tools.
type ChatRequest struct {
	WorkspaceID string
	ProviderID  string
	Model       string
	System      string
	Messages    []ChatMessage
	Tools       []ToolSpec
	MaxTokens   int
	Temperature *float64
}

// ChatMessage is one turn: role "user", "assistant" (text and/or tool
// calls) or "tool" (the result of the call ToolCallID).
type ChatMessage struct {
	Role       string     `json:"role"`
	Text       string     `json:"text,omitempty"`
	ToolCalls  []ToolCall `json:"toolCalls,omitempty"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	IsError    bool       `json:"isError,omitempty"`
}

// ToolCall is a call the model asked for.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	// Signature and Origin (the provider kind) return with the call to the
	// provider that signed it; nothing else reads them.
	Signature string `json:"-"`
	Origin    string `json:"-"`
}

// ToolSpec describes a tool offered to the model; Schema is the JSON
// schema of its arguments (an object).
type ToolSpec struct {
	Name        string
	Description string
	Schema      map[string]any
}

// ChatResponse is the model's turn.
type ChatResponse struct {
	Text       string
	ToolCalls  []ToolCall
	StopReason string
}
