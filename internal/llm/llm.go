// Package llm abstracts model providers (Anthropic, OpenAI, Ollama and any
// OpenAI-compatible API) behind one streaming interface with tool use.
package llm

import (
	"context"
	"encoding/json"
)

// Part is one piece of a message. Thinking parts carry the provider's
// signature so they can be replayed unchanged on the next request.
type Part struct {
	Type      string          `json:"type"` // text | tool_call | tool_result | thinking | redacted_thinking
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"isError,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Data      string          `json:"data,omitempty"`
	Origin    string          `json:"origin,omitempty"` // provider kind that produced a thinking part or a signed tool call
	Hidden    bool            `json:"hidden,omitempty"` // context for the model, not shown in the UI
	Meta      json.RawMessage `json:"meta,omitempty"`   // app data never sent to models (e.g. a subagent record)
}

// Message is a conversation turn.
type Message struct {
	Role  string `json:"role"` // user | assistant
	Parts []Part `json:"parts"`
}

// Tool is a function the model may call.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema"`
}

// Request is a model call.
type Request struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []Tool
	MaxTokens int
	JSON      bool
	Effort    string // low | medium | high | max (Anthropic models that support it)
	// Reasoning is the user's explicit choice for OpenAI-compatible models:
	// off, low, medium, high or max. Empty sends nothing, so models that
	// cannot reason are never sent a field they reject.
	Reasoning string
	// Schema constrains the answer to a JSON object matching this JSON
	// schema (OpenAI-compatible response_format json_schema, which llama.cpp
	// turns into a grammar; Anthropic structured outputs). Other providers
	// ignore it.
	Schema map[string]any
	// Temperature is the sampling temperature; nil keeps the provider's.
	Temperature *float64
}

// Usage counts tokens.
type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

// Response is the final assistant message.
type Response struct {
	Message    Message
	Model      string // the model that answered, when the provider was left to choose or tried several
	StopReason string // end_turn | tool_use | max_tokens | refusal
	Usage      Usage
}

// Event is a streaming update.
type Event struct {
	Type string // text_delta | thinking_delta | tool_start
	Text string
	Name string
}

// Provider is a model backend.
type Provider interface {
	Kind() string
	Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error)
	Models(ctx context.Context) ([]string, error)
	DefaultModel() string
}

// Text concatenates the text parts of a message.
func (m Message) Text() string {
	s := ""
	for _, p := range m.Parts {
		if p.Type == "text" {
			s += p.Text
		}
	}
	return s
}
