package llm

import (
	"bufio"
	"bytes"
	"capivaraflow/internal/netguard"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// OpenAICompat speaks the OpenAI Chat Completions API, which also covers
// Ollama, OpenRouter, Groq, DeepSeek, Mistral, LM Studio and vLLM.
type OpenAICompat struct {
	kind         string
	baseURL      string
	apiKey       string
	defaultModel string
	http         *http.Client
	mu           sync.Mutex
	picked       string      // chosen for the user when no model is set
	cut          atomic.Bool // the last answer ended without saying that it had
}

// NewOpenAICompat creates a provider for an OpenAI-compatible endpoint.
func NewOpenAICompat(kind, baseURL, apiKey, defaultModel string) *OpenAICompat {
	// Through the outbound guard: workspace administrators choose the base
	// URL, and a model server on this machine or the LAN must be opened in
	// outbound.allow (or outbound.allow_private) by the server's administrator.
	tr := netguard.Transport()
	tr.ResponseHeaderTimeout = firstAnswer(kind)
	return &OpenAICompat{kind: kind, baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, defaultModel: defaultModel,
		http: &http.Client{Timeout: 15 * time.Minute, Transport: tr}}
}

// firstAnswer is how long a provider may take to start answering. A hosted
// service that says nothing for minutes has the call in a queue it may never
// leave; a model on the user's own machine may first have to be loaded, so
// those get the whole call's time.
func firstAnswer(kind string) time.Duration {
	if kind == "ollama" || kind == "openai_compat" {
		return 0
	}
	return 2 * time.Minute
}

// stallAfter is how long an answer that started may send nothing before
// the call is dropped (a hosted queue that opened the answer and stalled).
// Reasoning and long tool calls still send something every few seconds.
var stallAfter = 90 * time.Second

// pickedModel is the model used when none was chosen or set as the default:
// one of the provider's own list (PickModel for a hosted catalogue, the
// first of the list for a server that holds a few). It is asked for once.
func (o *OpenAICompat) pickedModel(ctx context.Context) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.picked != "" {
		return o.picked
	}
	ms, err := o.Models(ctx)
	if err != nil || len(ms) == 0 {
		return ""
	}
	if o.listed() {
		o.picked = PickModel(ms)
	} else {
		o.picked = ms[0]
	}
	return o.picked
}

// listed reports whether the kind is a hosted catalogue of many unrelated
// models, where the first of the list is no sensible default.
func (o *OpenAICompat) listed() bool { return Hosted(o.kind) }

func (o *OpenAICompat) Kind() string { return o.kind }

// account tells one key from another without holding the key.
func (o *OpenAICompat) account() string {
	sum := sha256.Sum256([]byte(o.baseURL + "\n" + o.apiKey))
	return o.kind + ":" + hex.EncodeToString(sum[:8])
}

// DefaultModel returns the configured model or the first one available.
func (o *OpenAICompat) DefaultModel() string { return o.defaultModel }

func (o *OpenAICompat) newReq(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, o.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	return req, nil
}

// Models lists models from /models.
func (o *OpenAICompat) Models(ctx context.Context) ([]string, error) {
	req, err := o.newReq(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return nil, fmt.Errorf("%s: HTTP %d: %s", o.kind, resp.StatusCode, b)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		out = append(out, m.ID)
	}
	sort.Strings(out)
	if o.listed() {
		// A hosted catalogue mixes in embeddings, filters and speech models.
		out = ChatModels(out)
	}
	return out, nil
}

type oaMessage struct {
	Role       string       `json:"role"`
	Content    any          `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaToolCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	Extra *oaExtra `json:"extra_content,omitempty"`
}

// oaExtra carries what Google adds to a tool call: a signature of the
// model's reasoning, which it demands back with the call in the next
// request (HTTP 400 without it).
type oaExtra struct {
	Google struct {
		ThoughtSignature string `json:"thought_signature,omitempty"`
	} `json:"google"`
}

func signed(signature string) *oaExtra {
	x := &oaExtra{}
	x.Google.ThoughtSignature = signature
	return x
}

// unsignedCall is what Google documents for a tool call its models did not
// make (a conversation that began with another provider).
const unsignedCall = "skip_thought_signature_validator"

// toOpenAIMessages writes a conversation for the provider kind it goes to:
// a tool call's signature returns only to the kind that made it.
func toOpenAIMessages(kind, system string, msgs []Message) []oaMessage {
	out := []oaMessage{}
	if system != "" {
		out = append(out, oaMessage{Role: "system", Content: system})
	}
	for _, m := range msgs {
		if m.Role == "assistant" {
			am := oaMessage{Role: "assistant"}
			text := ""
			hasSignature := false
			for _, p := range m.Parts {
				switch p.Type {
				case "text":
					text += p.Text
				case "tool_call":
					tc := oaToolCall{ID: p.ID, Type: "function"}
					tc.Function.Name = p.Name
					tc.Function.Arguments = string(p.Input)
					if tc.Function.Arguments == "" {
						tc.Function.Arguments = "{}"
					}
					if p.Signature != "" && p.Origin == kind {
						tc.Extra, hasSignature = signed(p.Signature), true
					}
					am.ToolCalls = append(am.ToolCalls, tc)
				}
			}
			// Calls made at once share the signature of the first.
			if kind == "gemini" && len(am.ToolCalls) > 0 && !hasSignature {
				am.ToolCalls[0].Extra = signed(unsignedCall)
			}
			if text != "" {
				am.Content = text
			}
			if am.Content != nil || len(am.ToolCalls) > 0 {
				out = append(out, am)
			}
			continue
		}
		text := ""
		for _, p := range m.Parts {
			switch p.Type {
			case "tool_result":
				content := p.Content
				if p.IsError {
					content = "ERROR: " + content
				}
				out = append(out, oaMessage{Role: "tool", ToolCallID: p.ID, Content: content})
			case "text":
				text += p.Text
			}
		}
		if text != "" {
			out = append(out, oaMessage{Role: "user", Content: text})
		}
	}
	return out
}

// Stream calls /chat/completions with stream=true.
func (o *OpenAICompat) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	model := req.Model
	if model == "" {
		model = o.defaultModel
	}
	if model == "" {
		model = o.pickedModel(ctx)
	}
	if model == "" {
		return nil, fmt.Errorf("%s: %w", o.kind, ErrNoModel)
	}
	body := map[string]any{
		"model":          model,
		"messages":       toOpenAIMessages(o.kind, req.System, req.Messages),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			tools[i] = map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": t.Schema}}
		}
		body["tools"] = tools
	}
	switch {
	case req.Schema != nil:
		// Strict schemas need every property listed in "required"; the AI
		// steps build them that way (optional values are nullable).
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "answer", "strict": true, "schema": req.Schema}}
	case req.JSON:
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	// A small limit is a deliberate cap (small local models); the large
	// defaults are left to the server, which knows its own maximum.
	if req.MaxTokens > 0 && req.MaxTokens <= 16384 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	o.reasoning(body, req.Reasoning)
	// Cancelled when the answer stalls: nothing for stallAfter.
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	watch := time.AfterFunc(time.Hour, func() { stalled.Store(true); cancel() })
	watch.Stop()
	defer watch.Stop()
	httpReq, err := o.newReq(callCtx, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return nil, err
	}
	resp, err := o.http.Do(httpReq)
	if err != nil {
		if wait := firstAnswer(o.kind); wait > 0 && ctx.Err() == nil && strings.Contains(err.Error(), "awaiting response headers") {
			return nil, &SilentError{Provider: o.kind, After: wait}
		}
		return nil, fmt.Errorf("%s: %w", o.kind, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, httpError(o.kind, resp)
	}
	var text strings.Builder
	calls := map[int]*oaToolCall{}
	finish, done := "", false
	usage := Usage{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	watch.Reset(stallAfter)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue // keep-alive comments do not count as an answer
		}
		watch.Reset(stallAfter)
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string       `json:"content"`
					Reasoning        string       `json:"reasoning"`
					ReasoningContent string       `json:"reasoning_content"`
					ToolCalls        []oaToolCall `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return nil, fmt.Errorf("%s: %s", o.kind, chunk.Error.Message)
		}
		if chunk.Usage != nil {
			usage = Usage{InputTokens: chunk.Usage.PromptTokens, OutputTokens: chunk.Usage.CompletionTokens}
		}
		for _, ch := range chunk.Choices {
			d := ch.Delta
			if d.Content != "" {
				text.WriteString(d.Content)
				if onEvent != nil {
					onEvent(Event{Type: "text_delta", Text: d.Content})
				}
			}
			if r := d.Reasoning + d.ReasoningContent; r != "" && onEvent != nil {
				onEvent(Event{Type: "thinking_delta", Text: r})
			}
			for _, tc := range d.ToolCalls {
				idx := len(calls)
				if tc.Index != nil {
					idx = *tc.Index
				}
				cur, ok := calls[idx]
				if !ok {
					cur = &oaToolCall{ID: tc.ID}
					calls[idx] = cur
				}
				if tc.ID != "" {
					cur.ID = tc.ID
				}
				if tc.Function.Name != "" {
					if cur.Function.Name == "" && onEvent != nil {
						onEvent(Event{Type: "tool_start", Name: tc.Function.Name})
					}
					cur.Function.Name += tc.Function.Name
				}
				cur.Function.Arguments += tc.Function.Arguments
				if tc.Extra != nil && tc.Extra.Google.ThoughtSignature != "" {
					cur.Extra = tc.Extra
				}
			}
			if ch.FinishReason != nil {
				finish = *ch.FinishReason
			}
		}
	}
	if watch.Stop(); stalled.Load() && ctx.Err() == nil {
		return nil, &StallError{Provider: o.kind, After: stallAfter}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", o.kind, err)
	}
	// A connection that closes in the middle looks like the end of the answer:
	// half a sentence, or half a call. It is dropped, as one that stalls. A
	// server that never says how an answer ends is taken at its word the
	// second time.
	if whole := ended(finish, done); whole {
		o.cut.Store(false)
	} else if !o.cut.Swap(true) {
		return nil, &StallError{Provider: o.kind, Cut: true}
	}
	out := &Response{Message: Message{Role: "assistant"}, Model: model, Usage: usage}
	if text.Len() > 0 {
		out.Message.Parts = append(out.Message.Parts, Part{Type: "text", Text: text.String()})
	}
	idxs := make([]int, 0, len(calls))
	for i := range calls {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	for _, i := range idxs {
		c := calls[i]
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		}
		args := c.Function.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		part := Part{Type: "tool_call", ID: id, Name: c.Function.Name, Input: json.RawMessage(args)}
		if c.Extra != nil {
			part.Signature, part.Origin = c.Extra.Google.ThoughtSignature, o.kind
		}
		out.Message.Parts = append(out.Message.Parts, part)
	}
	switch {
	case len(calls) > 0:
		out.StopReason = "tool_use"
	case finish == "length":
		out.StopReason = "max_tokens"
	default:
		out.StopReason = "end_turn"
	}
	return out, nil
}

// ended reports whether an answer came to its end: the server said why it
// stopped, or that there is nothing more. Reasons such as "error" or
// "network_error", which some give, say that it did not.
func ended(finish string, done bool) bool {
	switch strings.ToLower(finish) {
	case "":
		return done
	case "stop", "length", "tool_calls", "function_call", "content_filter", "eos", "eos_token", "stop_sequence", "end_turn", "max_tokens", "model_length":
		return true
	}
	return false
}

// reasoning sets how much the model thinks. OpenAI and NVIDIA take
// reasoning_effort; local servers (llama.cpp, Ollama) take it too, and
// "off" also turns thinking off in the chat template (Qwen3 and similar).
func (o *OpenAICompat) reasoning(body map[string]any, level string) {
	switch level {
	case "":
		return
	case "off":
		body["reasoning_effort"] = "none"
		if !Hosted(o.kind) {
			body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		}
	case "max":
		body["reasoning_effort"] = "high"
	default:
		body["reasoning_effort"] = level
	}
}
