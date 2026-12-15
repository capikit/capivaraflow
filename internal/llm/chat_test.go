package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/nodes"
)

// fakeOpenAI is an OpenAI-compatible server (the shape llama.cpp serves)
// that records request bodies and answers with scripted SSE streams.
type fakeOpenAI struct {
	mu     sync.Mutex
	bodies []map[string]any
	reply  func(n int, body map[string]any) (int, string)
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(b, &body)
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	n := len(f.bodies)
	f.mu.Unlock()
	code, out := f.reply(n, body)
	if code != 200 {
		w.WriteHeader(code)
		io.WriteString(w, out)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, out)
}

func sseText(text string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": text}}}})
	return "data: " + string(b) + "\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
}

func sseToolCall(id, name, args string) string {
	half := len(args) / 2
	return fmt.Sprintf(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]}}]}`+"\n\n"+
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}}]}`+"\n\n"+
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", id, name, args[:half], args[half:])
}

func testManager(t *testing.T, f *fakeOpenAI) *Manager {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return NewManager(nil, nil, EnvConfig{OpenAIKey: "test", OpenAIBaseURL: srv.URL})
}

func TestCompleteSendsSchemaAndTemperature(t *testing.T) {
	f := &fakeOpenAI{reply: func(int, map[string]any) (int, string) { return 200, sseText(`{"category":"bug"}`) }}
	m := testManager(t, f)
	temp := 0.0
	schema := map[string]any{"type": "object", "properties": map[string]any{"category": map[string]any{"type": "string"}}}
	out, err := m.Complete(context.Background(), nodes.CompleteRequest{ProviderID: "env-openai", Model: "small",
		Prompt: "x", JSON: true, Schema: schema, Temperature: &temp})
	if err != nil || out != `{"category":"bug"}` {
		t.Fatalf("out=%q err=%v", out, err)
	}
	rf, _ := f.bodies[0]["response_format"].(map[string]any)
	if rf["type"] != "json_schema" {
		t.Fatalf("response_format = %v", rf)
	}
	js, _ := rf["json_schema"].(map[string]any)
	if js["schema"] == nil || js["name"] == "" {
		t.Fatalf("json_schema = %v", js)
	}
	if v, ok := f.bodies[0]["temperature"].(float64); !ok || v != 0 {
		t.Fatalf("temperature = %v", f.bodies[0]["temperature"])
	}
}

func TestCompleteRetriesWithoutSchemaWhenRejected(t *testing.T) {
	f := &fakeOpenAI{reply: func(_ int, body map[string]any) (int, string) {
		if body["response_format"] != nil {
			return 400, `{"error":{"message":"unknown response_format"}}`
		}
		return 200, sseText("plain")
	}}
	m := testManager(t, f)
	out, err := m.Complete(context.Background(), nodes.CompleteRequest{ProviderID: "env-openai", Model: "m", Prompt: "x",
		Schema: map[string]any{"type": "object"}})
	if err != nil || out != "plain" || len(f.bodies) != 2 {
		t.Fatalf("out=%q err=%v requests=%d", out, err, len(f.bodies))
	}
}

func TestChatToolLoopMessages(t *testing.T) {
	f := &fakeOpenAI{reply: func(n int, _ map[string]any) (int, string) {
		if n == 1 {
			return 200, sseToolCall("call_1", "lookup", `{"id":"42"}`)
		}
		return 200, sseText("done")
	}}
	m := testManager(t, f)
	tools := []nodes.ToolSpec{{Name: "lookup", Description: "find", Schema: map[string]any{"type": "object",
		"properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}}}}
	msgs := []nodes.ChatMessage{{Role: "user", Text: "find 42"}}
	r, err := m.Chat(context.Background(), nodes.ChatRequest{ProviderID: "env-openai", Model: "m", Messages: msgs, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Name != "lookup" || string(r.ToolCalls[0].Arguments) != `{"id":"42"}` {
		t.Fatalf("calls = %+v", r.ToolCalls)
	}
	msgs = append(msgs, nodes.ChatMessage{Role: "assistant", ToolCalls: r.ToolCalls},
		nodes.ChatMessage{Role: "tool", ToolCallID: "call_1", Text: `{"name":"x"}`})
	r, err = m.Chat(context.Background(), nodes.ChatRequest{ProviderID: "env-openai", Model: "m", Messages: msgs, Tools: tools})
	if err != nil || r.Text != "done" {
		t.Fatalf("text=%q err=%v", r.Text, err)
	}
	sent, _ := json.Marshal(f.bodies[1]["messages"])
	for _, want := range []string{`"role":"tool"`, `"tool_call_id":"call_1"`, `"tool_calls"`, `"name":"lookup"`} {
		if !strings.Contains(string(sent), want) {
			t.Fatalf("second request misses %s: %s", want, sent)
		}
	}
	if f.bodies[0]["tools"] == nil {
		t.Fatal("tools were not sent")
	}
}

func TestToolsGatedForExternalAgents(t *testing.T) {
	if SupportsTools(NewCodex("", "")) || SupportsTools(NewOpenCode("", "")) {
		t.Fatal("external agents must not take workflow tools")
	}
	if !SupportsTools(NewOpenAICompat("openai_compat", "http://x", "", "")) || !SupportsTools(NewAnthropic("k", "", "")) {
		t.Fatal("API providers support tools")
	}
	err := fmt.Errorf("%w: codex", nodes.ErrNoToolCalls)
	if !errors.Is(err, nodes.ErrNoToolCalls) {
		t.Fatal("wrapped error")
	}
}

func TestToMessagesGroupsToolResults(t *testing.T) {
	got := ToMessages([]nodes.ChatMessage{
		{Role: "user", Text: "q"},
		{Role: "assistant", ToolCalls: []nodes.ToolCall{{ID: "a", Name: "t"}, {ID: "b", Name: "t"}}},
		{Role: "tool", ToolCallID: "a", Text: "1"},
		{Role: "tool", ToolCallID: "b", Text: "2", IsError: true},
	})
	if len(got) != 3 || len(got[2].Parts) != 2 || !got[2].Parts[1].IsError {
		t.Fatalf("messages = %+v", got)
	}
}
