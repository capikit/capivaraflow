package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/nodes"
)

// streamWithFallback sends a request and, when the server rejects options
// it may not know (a JSON schema, a temperature: older OpenAI-compatible
// servers, reasoning models), sends it once more without them. Workflow AI
// steps validate the answer themselves, so the plain request still works.
func streamWithFallback(ctx context.Context, p Provider, r Request) (*Response, error) {
	resp, err := streamRetrying(ctx, p, r)
	if err == nil || (r.Schema == nil && r.Temperature == nil) || !rejectedRequest(err) {
		return resp, err
	}
	r.Schema, r.Temperature = nil, nil
	return streamRetrying(ctx, p, r)
}

// streamRetrying sends a request, trying again up to three times when the
// provider is busy or briefly unreachable.
func streamRetrying(ctx context.Context, p Provider, r Request) (*Response, error) {
	return Retry(ctx, 4, func() (*Response, bool, error) {
		resp, err := StreamModels(ctx, p, r, func(Event) {})
		return resp, false, err
	}, nil)
}

// rejectedRequest tells whether an error is the server refusing the
// request's shape (HTTP 400/422), not a network or auth failure.
func rejectedRequest(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "HTTP 400") || strings.Contains(s, "HTTP 422") ||
		strings.Contains(s, "400 Bad Request") || strings.Contains(s, "invalid_request_error")
}

// SupportsTools tells whether a provider can call tools for a workflow step:
// API providers can; agents with their own loop (Codex CLI, Claude Code, Antigravity, OpenCode) only
// call capivaraflow's assistant tools.
func SupportsTools(p Provider) bool {
	_, external := p.(ExternalAgent)
	return !external
}

// Chat implements nodes.ToolLLM: one model turn of a conversation with tools,
// for the AI agent step.
func (m *Manager) Chat(ctx context.Context, req nodes.ChatRequest) (nodes.ChatResponse, error) {
	p, info, err := m.Get(ctx, req.WorkspaceID, req.ProviderID)
	if err != nil {
		return nodes.ChatResponse{}, err
	}
	if len(req.Tools) > 0 && !SupportsTools(p) {
		return nodes.ChatResponse{}, fmt.Errorf("%w: %s runs its own agent; choose an API provider (Anthropic, OpenAI, Ollama, NVIDIA or OpenAI-compatible such as llama.cpp)",
			nodes.ErrNoToolCalls, info.Kind)
	}
	max := req.MaxTokens
	if max <= 0 {
		max = 16000
	}
	r := Request{Model: req.Model, System: req.System, MaxTokens: max, Effort: "low", Temperature: req.Temperature,
		Messages: ToMessages(req.Messages)}
	for _, t := range req.Tools {
		r.Tools = append(r.Tools, Tool{Name: t.Name, Description: t.Description, Schema: t.Schema})
	}
	resp, err := streamWithFallback(ctx, p, r)
	if err != nil {
		return nodes.ChatResponse{}, err
	}
	if resp.StopReason == "refusal" {
		return nodes.ChatResponse{}, errors.New("the model declined this request")
	}
	out := nodes.ChatResponse{Text: resp.Message.Text(), StopReason: resp.StopReason}
	for _, part := range resp.Message.Parts {
		if part.Type == "tool_call" {
			args := part.Input
			if !json.Valid(args) {
				args = json.RawMessage("{}")
			}
			out.ToolCalls = append(out.ToolCalls, nodes.ToolCall{ID: part.ID, Name: part.Name, Arguments: args, Signature: part.Signature, Origin: part.Origin})
		}
	}
	return out, nil
}

// ToMessages converts a step's conversation to provider messages. Tool
// results that follow one another travel in one user message, as Anthropic
// requires.
func ToMessages(in []nodes.ChatMessage) []Message {
	var out []Message
	for _, m := range in {
		switch m.Role {
		case "assistant":
			msg := Message{Role: "assistant"}
			if m.Text != "" {
				msg.Parts = append(msg.Parts, Part{Type: "text", Text: m.Text})
			}
			for _, c := range m.ToolCalls {
				msg.Parts = append(msg.Parts, Part{Type: "tool_call", ID: c.ID, Name: c.Name, Input: c.Arguments, Signature: c.Signature, Origin: c.Origin})
			}
			out = append(out, msg)
		case "tool":
			part := Part{Type: "tool_result", ID: m.ToolCallID, Content: m.Text, IsError: m.IsError}
			if n := len(out); n > 0 && out[n-1].Role == "user" && len(out[n-1].Parts) > 0 && out[n-1].Parts[0].Type == "tool_result" {
				out[n-1].Parts = append(out[n-1].Parts, part)
			} else {
				out = append(out, Message{Role: "user", Parts: []Part{part}})
			}
		default:
			out = append(out, Message{Role: "user", Parts: []Part{{Type: "text", Text: m.Text}}})
		}
	}
	return out
}
