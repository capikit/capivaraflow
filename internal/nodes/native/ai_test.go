package native

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// fakeLLM answers completions with a function and chats from a script.
type fakeLLM struct {
	mu       sync.Mutex
	reqs     []nodes.CompleteRequest
	complete func(n int, req nodes.CompleteRequest) string
	chats    []nodes.ChatRequest
	script   []nodes.ChatResponse
}

func (f *fakeLLM) Complete(_ context.Context, req nodes.CompleteRequest) (string, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	n := len(f.reqs)
	f.mu.Unlock()
	return f.complete(n, req), nil
}

func (f *fakeLLM) Chat(_ context.Context, req nodes.ChatRequest) (nodes.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chats = append(f.chats, req)
	if len(f.chats) > len(f.script) {
		return nodes.ChatResponse{}, fmt.Errorf("unexpected chat %d", len(f.chats))
	}
	return f.script[len(f.chats)-1], nil
}

// plainLLM has no tool support (like a provider without Chat).
type plainLLM struct{ f *fakeLLM }

func (p plainLLM) Complete(ctx context.Context, r nodes.CompleteRequest) (string, error) {
	return p.f.Complete(ctx, r)
}

// fakeCtx is a minimal nodes.Context: params with descriptor defaults and
// "{{ $json.key }}" templates.
type fakeCtx struct {
	nodes.Context
	desc   nodes.Descriptor
	params map[string]any
	in     []domain.Item
	llm    nodes.LLM
	calls  []domain.Item
	flows  func(id string, items []domain.Item) ([]domain.Item, error)
	node   domain.Node
	ctx    context.Context
}

var tplRe = regexp.MustCompile(`\{\{\s*\$json\.(\w+)\s*\}\}`)

func (c *fakeCtx) Ctx() context.Context {
	if c.ctx != nil {
		return c.ctx
	}
	return context.Background()
}
func (c *fakeCtx) Node() domain.Node    { return c.node }
func (c *fakeCtx) Input() []domain.Item { return c.in }
func (c *fakeCtx) LLM() nodes.LLM       { return c.llm }
func (c *fakeCtx) WorkspaceID() string  { return "ws" }
func (c *fakeCtx) Log(string, ...any)   {}
func (c *fakeCtx) Raw(name string) any  { return c.raw(name) }
func (c *fakeCtx) String(n string, i int) (string, error) {
	v, err := c.Param(n, i)
	if v == nil {
		return "", err
	}
	return fmt.Sprint(v), err
}
func (c *fakeCtx) Number(n string, i int) (float64, error) {
	v, _ := c.Param(n, i)
	switch x := v.(type) {
	case float64:
		return x, nil
	case int:
		return float64(x), nil
	}
	return 0, fmt.Errorf("not a number")
}
func (c *fakeCtx) Bool(n string, i int) (bool, error) {
	v, _ := c.Param(n, i)
	return nodes.Truthy(v), nil
}
func (c *fakeCtx) raw(name string) any {
	if v, ok := c.params[name]; ok {
		return v
	}
	for _, p := range c.desc.Params {
		if p.Name == name {
			return p.Default
		}
	}
	return nil
}
func (c *fakeCtx) Param(name string, i int) (any, error) {
	v := c.raw(name)
	if s, ok := v.(string); ok && i < len(c.in) {
		return tplRe.ReplaceAllStringFunc(s, func(m string) string {
			return fmt.Sprint(c.in[i][tplRe.FindStringSubmatch(m)[1]])
		}), nil
	}
	return v, nil
}
func (c *fakeCtx) CallWorkflow(id string, items []domain.Item) ([]domain.Item, error) {
	c.calls = append(c.calls, items...)
	return c.flows(id, items)
}

func run(t *testing.T, n nodes.Node, llm nodes.LLM, params map[string]any, in ...domain.Item) (nodes.Result, *fakeCtx) {
	t.Helper()
	c := &fakeCtx{desc: n.Descriptor(), params: params, in: in, llm: llm}
	res, err := n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	return res, c
}

var ticketCats = []any{
	map[string]any{"name": "bug", "description": "something is broken"},
	map[string]any{"name": "question"},
	map[string]any{"name": "feature"},
}

func TestClassifyRoutesAndSendsSchema(t *testing.T) {
	f := &fakeLLM{complete: func(_ int, r nodes.CompleteRequest) string {
		switch {
		case strings.Contains(r.Prompt, "crash"):
			return `{"category":"bug"}`
		case strings.Contains(r.Prompt, "how"):
			return "```json\n{\"category\": \"Question\",}\n```" // fenced, wrong case, trailing comma
		case strings.Contains(r.Prompt, "weather"):
			return `{"category":"other"}`
		}
		return `<think>hmm</think>It is a feature request.` // no JSON at all
	}}
	res, _ := run(t, aiClassify(), f, map[string]any{"categories": ticketCats},
		domain.Item{"text": "app crash on save"}, domain.Item{"text": "how do I export?"},
		domain.Item{"text": "nice weather"}, domain.Item{"text": "please add dark mode"}, domain.Item{"text": ""})
	if len(res["0"]) != 1 || len(res["1"]) != 1 || len(res["2"]) != 1 || len(res["fallback"]) != 2 {
		t.Fatalf("routes = %v", res)
	}
	if res["1"][0]["category"] != "question" || res["2"][0]["category"] != "feature" || res["fallback"][0]["category"] != nil {
		t.Fatalf("fields = %v", res)
	}
	if len(f.reqs) != 4 { // empty text skips the model
		t.Fatalf("requests = %d", len(f.reqs))
	}
	r := f.reqs[0]
	enum := r.Schema["properties"].(map[string]any)["category"].(map[string]any)["enum"].([]any)
	if !r.JSON || len(enum) != 4 || enum[3] != "other" || r.Temperature == nil || *r.Temperature != 0 {
		t.Fatalf("request = %+v", r)
	}
	if !strings.Contains(r.System, "- bug: something is broken") {
		t.Fatalf("system = %s", r.System)
	}
}

func TestClassifyRetriesOnceThenFallback(t *testing.T) {
	f := &fakeLLM{complete: func(n int, r nodes.CompleteRequest) string {
		if n == 1 {
			return `{"category":"bugz"}`
		}
		if !strings.Contains(r.Prompt, "not valid") {
			t.Errorf("retry prompt lacks the correction: %s", r.Prompt)
		}
		return `{"category":"bug"}`
	}}
	res, _ := run(t, aiClassify(), f, map[string]any{"categories": ticketCats}, domain.Item{"text": "x"})
	if len(res["0"]) != 1 || len(f.reqs) != 2 {
		t.Fatalf("routes = %v requests = %d", res, len(f.reqs))
	}
	f = &fakeLLM{complete: func(int, nodes.CompleteRequest) string { return "no idea" }}
	res, _ = run(t, aiClassify(), f, map[string]any{"categories": ticketCats}, domain.Item{"text": "x"})
	if len(res["fallback"]) != 1 || res["fallback"][0]["aiError"] == nil || len(f.reqs) != 2 {
		t.Fatalf("routes = %v", res)
	}
}

func TestClassifyMultiple(t *testing.T) {
	f := &fakeLLM{complete: func(int, nodes.CompleteRequest) string { return `{"categories":["bug","feature"],"score":0.8}` }}
	res, _ := run(t, aiClassify(), f, map[string]any{"categories": ticketCats, "multiple": true, "score": true},
		domain.Item{"text": "x"})
	if len(res["0"]) != 1 || len(res["2"]) != 1 || len(res["1"]) != 0 {
		t.Fatalf("routes = %v", res)
	}
	got := res["0"][0]
	if fmt.Sprint(got["category"]) != "[bug feature]" || got["categoryScore"] != 0.8 {
		t.Fatalf("item = %v", got)
	}
	if _, ok := f.reqs[0].Schema["properties"].(map[string]any)["categories"]; !ok {
		t.Fatal("multiple uses a list schema")
	}
}

func TestSentimentDefaultsAndScore(t *testing.T) {
	f := &fakeLLM{complete: func(_ int, r nodes.CompleteRequest) string {
		if strings.Contains(r.Prompt, "love") {
			return `{"category":"positive","score":95}`
		}
		return `{"category":"negative","score":0.7}`
	}}
	res, _ := run(t, aiSentiment(), f, map[string]any{"score": true},
		domain.Item{"text": "I love it"}, domain.Item{"text": "awful"})
	if len(res["0"]) != 1 || len(res["2"]) != 1 {
		t.Fatalf("routes = %v", res)
	}
	if res["0"][0]["sentiment"] != "positive" || res["0"][0]["sentimentScore"] != 0.95 {
		t.Fatalf("item = %v", res["0"][0])
	}
	if strings.Contains(f.reqs[0].System, "other") {
		t.Fatal("sentiment offers no other")
	}
}

var invoiceFields = []any{
	map[string]any{"name": "customer", "type": "string", "required": true},
	map[string]any{"name": "amount", "type": "number"},
	map[string]any{"name": "paid", "type": "boolean"},
	map[string]any{"name": "due", "type": "date"},
	map[string]any{"name": "items", "type": "list"},
}

func TestExtractCoercesValues(t *testing.T) {
	f := &fakeLLM{complete: func(int, nodes.CompleteRequest) string {
		return `Here: {"Customer":"ACME","amount":"R$ 1.234,50","paid":"yes","due":"2026-03-01T00:00:00Z","items":"bolts, nuts"}`
	}}
	res, _ := run(t, aiExtract(), f, map[string]any{"fields": invoiceFields}, domain.Item{"text": "invoice", "id": 7})
	got := res["main"][0]
	data := got["data"].(map[string]any)
	if data["customer"] != "ACME" || data["amount"] != 1234.5 || data["paid"] != true || data["due"] != "2026-03-01" ||
		fmt.Sprint(data["items"]) != "[bolts nuts]" || got["id"] != 7 {
		t.Fatalf("data = %v", got)
	}
	s := f.reqs[0].Schema
	req := s["required"].([]string)
	if len(req) != 5 || s["additionalProperties"] != false {
		t.Fatalf("schema = %v", s)
	}
	amount := s["properties"].(map[string]any)["amount"].(map[string]any)
	if amount["anyOf"] == nil {
		t.Fatalf("optional fields are nullable: %v", amount)
	}
}

func TestExtractRetryThenKeepsMissing(t *testing.T) {
	f := &fakeLLM{complete: func(int, nodes.CompleteRequest) string { return `{"customer":null,"amount":"lots"}` }}
	res, _ := run(t, aiExtract(), f, map[string]any{"fields": invoiceFields, "field": ""}, domain.Item{"text": "x"})
	got := res["main"][0]
	if len(f.reqs) != 2 || got["customer"] != nil || got["amount"] != nil || fmt.Sprint(got["missing"]) != "[customer]" {
		t.Fatalf("item = %v requests = %d", got, len(f.reqs))
	}
	if !strings.Contains(f.reqs[1].Prompt, "customer is required") {
		t.Fatalf("retry prompt = %s", f.reqs[1].Prompt)
	}
}

func TestSummarizeMapReduce(t *testing.T) {
	long := strings.Repeat("The meeting decided to ship on Friday. ", 60) // ~2400 chars
	f := &fakeLLM{complete: func(_ int, r nodes.CompleteRequest) string {
		if strings.HasPrefix(r.System, "Condense") {
			return "notes"
		}
		return "final: " + r.Prompt
	}}
	res, _ := run(t, aiSummarize(), f, map[string]any{"chunkChars": 1000, "style": "bullets", "language": "Portuguese"},
		domain.Item{"text": long})
	if res["main"][0]["summary"] != "final: notes\nnotes\nnotes" {
		t.Fatalf("summary = %q", res["main"][0]["summary"])
	}
	last := f.reqs[len(f.reqs)-1].System
	if !strings.Contains(last, "bullet") || !strings.Contains(last, "Portuguese") {
		t.Fatalf("final prompt = %s", last)
	}
}

func TestSummarizeAllItems(t *testing.T) {
	f := &fakeLLM{complete: func(_ int, r nodes.CompleteRequest) string {
		return "sum of " + fmt.Sprint(strings.Count(r.Prompt, "---")+1)
	}}
	res, _ := run(t, aiSummarize(), f, map[string]any{"scope": "all"},
		domain.Item{"text": "a"}, domain.Item{"text": "b"}, domain.Item{"text": "c"})
	if len(res["main"]) != 1 || res["main"][0]["summary"] != "sum of 3" || res["main"][0]["count"] != 3 {
		t.Fatalf("result = %v", res)
	}
}

func TestTranslateKeepsLayout(t *testing.T) {
	text := strings.Repeat("Hello world. ", 10) + "\n\n" + strings.Repeat("Second part here. ", 10)
	f := &fakeLLM{complete: func(_ int, r nodes.CompleteRequest) string {
		return "```\n" + strings.ToUpper(r.Prompt) + "\n```"
	}}
	res, _ := run(t, aiTranslate(), f, map[string]any{"target": "German", "chunkChars": 200}, domain.Item{"text": text})
	got := res["main"][0]["translation"].(string)
	if got != strings.ToUpper(text) { // fences dropped, spaces and blank line kept
		t.Fatalf("translation = %q", got)
	}
	if len(f.reqs) != 2 || !strings.Contains(f.reqs[0].System, "into German") {
		t.Fatalf("requests = %+v", f.reqs)
	}
}

func TestAgentCallsWorkflowAndHTTPTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"path":%q,"days":%q}`, r.URL.Path, r.URL.Query().Get("days"))
	}))
	defer srv.Close()
	f := &fakeLLM{script: []nodes.ChatResponse{
		{ToolCalls: []nodes.ToolCall{
			{ID: "1", Name: "order_status", Arguments: json.RawMessage(`{"order":"A1"}`)},
			{ID: "2", Name: "weather", Arguments: json.RawMessage(`{"city":"São Paulo","days":"2"}`)},
		}},
		{ToolCalls: []nodes.ToolCall{{ID: "3", Name: "nope", Arguments: json.RawMessage(`{}`)}}},
		{Text: "Order A1 shipped; sunny."},
	}}
	tools := []any{
		map[string]any{"name": "order status", "description": "Looks up an order", "kind": "workflow", "workflow": "wf-orders",
			"arguments": `{"type":"object","properties":{"order":{"type":"string"}},"required":["order"]}`},
		map[string]any{"name": "weather", "description": "Weather of a city", "kind": "http", "method": "GET",
			"url": srv.URL + "/w/{city}"},
	}
	n := aiAgent()
	c := &fakeCtx{desc: n.Descriptor(), llm: f, in: []domain.Item{{"q": "where is A1?"}},
		params: map[string]any{"prompt": "{{ $json.q }}", "tools": tools, "keepSteps": true},
		flows: func(id string, items []domain.Item) ([]domain.Item, error) {
			return []domain.Item{{"workflow": id, "status": "shipped"}}, nil
		}}
	res, err := n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	got := res["main"][0]
	if got["answer"] != "Order A1 shipped; sunny." || len(got["answerSteps"].([]any)) != 3 {
		t.Fatalf("item = %v", got)
	}
	if len(c.calls) != 1 || c.calls[0]["order"] != "A1" {
		t.Fatalf("workflow input = %v", c.calls)
	}
	first := f.chats[0]
	if first.Messages[0].Text != "where is A1?" || first.Tools[0].Name != "order_status" {
		t.Fatalf("first request = %+v", first)
	}
	// The weather tool got the default schema (one "input" argument).
	if _, ok := first.Tools[1].Schema["properties"].(map[string]any)["input"]; !ok {
		t.Fatalf("default schema = %v", first.Tools[1].Schema)
	}
	msgs := f.chats[2].Messages
	var results []string
	for _, m := range msgs {
		if m.Role == "tool" {
			results = append(results, m.Text)
		}
	}
	if len(results) != 3 || !strings.Contains(results[0], "shipped") ||
		!strings.Contains(results[1], `"path":"/w/São Paulo"`) || !strings.Contains(results[1], `"days":"2"`) ||
		!strings.Contains(results[2], "unknown tool") || !msgs[len(msgs)-1].IsError {
		t.Fatalf("tool results = %v", results)
	}
}

func TestAgentStopsAtMaxSteps(t *testing.T) {
	loop := nodes.ChatResponse{ToolCalls: []nodes.ToolCall{{ID: "x", Name: "t", Arguments: json.RawMessage(`{"input":"a"}`)}}}
	f := &fakeLLM{script: []nodes.ChatResponse{loop, loop, {Text: "best effort"}}}
	tools := []any{map[string]any{"name": "t", "description": "d", "workflow": "w"}}
	n := aiAgent()
	c := &fakeCtx{desc: n.Descriptor(), llm: f, in: []domain.Item{{}},
		params: map[string]any{"prompt": "go", "tools": tools, "maxSteps": 2},
		flows:  func(string, []domain.Item) ([]domain.Item, error) { return nil, nil }}
	res, err := n.Execute(c)
	if err != nil || res["main"][0]["answer"] != "best effort" {
		t.Fatalf("res = %v err = %v", res, err)
	}
	last := f.chats[2].Messages
	if !strings.Contains(last[len(last)-1].Text, "Stop calling tools") {
		t.Fatalf("last message = %+v", last[len(last)-1])
	}
}

func TestAgentNeedsToolProvider(t *testing.T) {
	n := aiAgent()
	c := &fakeCtx{desc: n.Descriptor(), llm: plainLLM{&fakeLLM{}}, in: []domain.Item{{}}, params: map[string]any{"prompt": "x"}}
	if _, err := n.Execute(c); err == nil || !strings.Contains(err.Error(), "cannot call tools") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseLooseJSONAndChunks(t *testing.T) {
	for _, s := range []string{`{"a":1}`, "```json\n{\"a\":1}\n```", `Sure! {"a": 1,} done`, `<think>{"b":2}</think>{"a":1}`} {
		v, err := parseLooseJSON(s)
		if err != nil || v.(map[string]any)["a"] != 1.0 {
			t.Fatalf("%q → %v %v", s, v, err)
		}
	}
	text := strings.Repeat("Sentence number one. ", 50) + "\n\n" + strings.Repeat("x", 700)
	parts := splitChunks(text, 300)
	if strings.Join(parts, "") != text {
		t.Fatal("chunks must join back to the text")
	}
	for _, p := range parts {
		if len([]rune(p)) > 300 {
			t.Fatalf("chunk too long: %d", len(p))
		}
	}
}
