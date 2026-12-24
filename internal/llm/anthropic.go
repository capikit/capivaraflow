package llm

import (
	"capivaraflow/internal/netguard"
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
)

// Anthropic talks to Claude through the official Go SDK.
type Anthropic struct {
	messages     anthropic.BetaMessageService
	models       anthropic.ModelService
	defaultModel string
}

// NewAnthropic creates a Claude provider.
func NewAnthropic(apiKey, baseURL, defaultModel string) *Anthropic {
	// The assistant retries with its own waits and tells the user, so the
	// SDK's silent retries are off.
	// Its connections pass the outbound guard: the base URL is configurable.
	opts := []option.RequestOption{option.WithEnvironmentProduction(), option.WithMaxRetries(0), option.WithHTTPClient(netguard.Client(0))}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	if defaultModel == "" {
		defaultModel = "claude-opus-5-5"
	}
	// Only the two services used here: anthropic.Client holds every service of
	// the API, and the binary would carry them all (some 12 MB).
	return &Anthropic{messages: anthropic.NewBetaMessageService(opts...), models: anthropic.NewModelService(opts...), defaultModel: defaultModel}
}

func (a *Anthropic) Kind() string         { return "anthropic" }
func (a *Anthropic) DefaultModel() string { return a.defaultModel }

// Models lists available Claude models.
func (a *Anthropic) Models(ctx context.Context) ([]string, error) {
	page, err := a.models.List(ctx, anthropic.ModelListParams{})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range page.Data {
		out = append(out, m.ID)
	}
	sort.Strings(out)
	return out, nil
}

// fallbackModels support the server-side refusal fallback beta.
var fallbackModels = map[string]bool{
	"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
	"claude-fable-5-2": true, "claude-fable-5-1": true,
}

// adaptiveModels accept adaptive thinking with summarized display.
var adaptiveModels = map[string]bool{
	"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true, "claude-sonnet-5": true,
	"claude-haiku-5-5": true, "claude-opus-4-8": true, "claude-opus-4-7": true, "claude-opus-4-6": true,
	"claude-sonnet-4-6": true, "claude-fable-5-2": true, "claude-fable-5-1": true, "claude-fable-5": true,
}

// Stream sends a request and streams text/thinking deltas.
func (a *Anthropic) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	model := req.Model
	if model == "" {
		model = a.defaultModel
	}
	maxTokens := int64(req.MaxTokens)
	if maxTokens <= 0 {
		maxTokens = 64000
	}
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: maxTokens,
		Messages:  toAnthropicMessages(req.Messages),
	}
	if req.System != "" {
		// Cache tools + system: they are stable across the agent loop.
		params.System = []anthropic.BetaTextBlockParam{{Text: req.System, CacheControl: anthropic.NewBetaCacheControlEphemeralParam()}}
	}
	for _, t := range req.Tools {
		props := t.Schema["properties"]
		var required []string
		switch r := t.Schema["required"].(type) {
		case []string:
			required = r
		case []any: // a schema decoded from JSON
			for _, x := range r {
				if s, ok := x.(string); ok {
					required = append(required, s)
				}
			}
		}
		tool := anthropic.BetaToolParam{
			Name:                t.Name,
			Description:         param.NewOpt(t.Description),
			InputSchema:         anthropic.BetaToolInputSchemaParam{Properties: props, Required: required},
			EagerInputStreaming: param.NewOpt(true),
		}
		params.Tools = append(params.Tools, anthropic.BetaToolUnionParam{OfTool: &tool})
	}
	if adaptiveModels[model] {
		params.Thinking = anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{
			Display: anthropic.BetaThinkingConfigAdaptiveDisplaySummarized}}
		if req.Effort != "" {
			params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(req.Effort)}
		}
	}
	if req.Schema != nil {
		params.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: req.Schema}
	}
	if fallbackModels[model] {
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	stream := a.messages.NewStreaming(ctx, params)
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return nil, err
		}
		if onEvent == nil {
			continue
		}
		switch e := ev.AsAny().(type) {
		case anthropic.BetaRawContentBlockStartEvent:
			if e.ContentBlock.Type == "tool_use" {
				onEvent(Event{Type: "tool_start", Name: e.ContentBlock.Name})
			}
		case anthropic.BetaRawContentBlockDeltaEvent:
			switch d := e.Delta.AsAny().(type) {
			case anthropic.BetaTextDelta:
				onEvent(Event{Type: "text_delta", Text: d.Text})
			case anthropic.BetaThinkingDelta:
				onEvent(Event{Type: "thinking_delta", Text: d.Thinking})
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}
	resp := &Response{
		StopReason: string(msg.StopReason),
		Usage:      Usage{InputTokens: int(msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens), OutputTokens: int(msg.Usage.OutputTokens)},
		Message:    Message{Role: "assistant"},
	}
	for _, b := range msg.Content {
		switch b.Type {
		case "text":
			resp.Message.Parts = append(resp.Message.Parts, Part{Type: "text", Text: b.Text})
		case "thinking":
			resp.Message.Parts = append(resp.Message.Parts, Part{Type: "thinking", Text: b.Thinking, Signature: b.Signature, Origin: "anthropic"})
		case "redacted_thinking":
			resp.Message.Parts = append(resp.Message.Parts, Part{Type: "redacted_thinking", Data: b.Data, Origin: "anthropic"})
		case "tool_use":
			resp.Message.Parts = append(resp.Message.Parts, Part{Type: "tool_call", ID: b.ID, Name: b.Name, Input: json.RawMessage(b.Input)})
		}
	}
	if msg.StopReason == "refusal" {
		resp.Message.Parts = append(resp.Message.Parts, Part{Type: "text", Text: "The model declined to continue this request."})
	}
	return resp, nil
}

func toAnthropicMessages(msgs []Message) []anthropic.BetaMessageParam {
	out := make([]anthropic.BetaMessageParam, 0, len(msgs))
	for _, m := range msgs {
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, p := range m.Parts {
			switch p.Type {
			case "text":
				if p.Text != "" {
					blocks = append(blocks, anthropic.NewBetaTextBlock(p.Text))
				}
			case "tool_result":
				blocks = append(blocks, anthropic.NewBetaToolResultBlock(p.ID, p.Content, p.IsError))
			case "tool_call":
				input := p.Input
				if !json.Valid(input) {
					input = json.RawMessage("{}")
				}
				blocks = append(blocks, anthropic.NewBetaToolUseBlock(p.ID, input, p.Name))
			case "thinking":
				if p.Origin == "anthropic" {
					blocks = append(blocks, anthropic.NewBetaThinkingBlock(p.Signature, p.Text))
				}
			case "redacted_thinking":
				if p.Origin == "anthropic" {
					blocks = append(blocks, anthropic.NewBetaRedactedThinkingBlock(p.Data))
				}
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if m.Role == "assistant" {
			out = append(out, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks}})
		} else {
			out = append(out, anthropic.NewBetaUserMessage(blocks...))
		}
	}
	return out
}
