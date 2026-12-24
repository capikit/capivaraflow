package llm

import (
	"context"
	"errors"
	"testing"
)

type modelsFake struct {
	busy  map[string]bool
	tried []string
}

func (f *modelsFake) Stream(_ context.Context, r Request, _ func(Event)) (*Response, error) {
	f.tried = append(f.tried, r.Model)
	if f.busy[r.Model] {
		return nil, &HTTPError{Status: 503}
	}
	if r.Model == "gone" {
		return nil, &HTTPError{Status: 404}
	}
	if r.Model == "bad" {
		return nil, errors.New("HTTP 400: bad request")
	}
	return &Response{Message: Message{Role: "assistant", Parts: []Part{{Type: "text", Text: r.Model}}}}, nil
}
func (f *modelsFake) DefaultModel() string                     { return "" }
func (f *modelsFake) Kind() string                             { return "fake" }
func (f *modelsFake) Models(context.Context) ([]string, error) { return nil, nil }

func TestStreamModels(t *testing.T) {
	f := &modelsFake{busy: map[string]bool{"a": true}}
	resp, err := StreamModels(context.Background(), f, Request{Model: " a , b,c"}, func(Event) {})
	if err != nil || resp.Message.Text() != "b" || len(f.tried) != 2 {
		t.Fatalf("%v %v %v", resp, err, f.tried)
	}
	f = &modelsFake{}
	if _, err := StreamModels(context.Background(), f, Request{Model: "bad, b"}, func(Event) {}); err == nil || len(f.tried) != 1 {
		t.Fatalf("a refused request must not move on: %v %v", err, f.tried)
	}
	// A model that is not there for the account gives its place to the next.
	f = &modelsFake{}
	if resp, err := StreamModels(context.Background(), f, Request{Model: "gone, b"}, func(Event) {}); err != nil || resp.Message.Text() != "b" {
		t.Fatalf("a missing model must move on: %v %v", err, f.tried)
	}
	if _, err := StreamModels(context.Background(), f, Request{Model: "gone"}, func(Event) {}); !Missing(err) {
		t.Fatalf("the only model is missing: %v", err)
	}
	if FirstModel("x, y") != "x" || len(Models("")) != 1 {
		t.Fatal("Models")
	}
}

// Every hosted service is built at its own address from a key alone, and
// a base URL given by hand wins.
func TestHostedKinds(t *testing.T) {
	for _, kind := range []string{"openai", "nvidia", "groq", "gemini", "cerebras", "openrouter"} {
		info, ok := Kind(kind)
		if !ok || info.Key != "required" || info.BaseURL != "none" || !Hosted(kind) {
			t.Fatalf("%s: %+v", kind, info)
		}
		p, err := Build(kind, "", "k", "m")
		if err != nil {
			t.Fatal(kind, err)
		}
		o, ok := p.(*OpenAICompat)
		if !ok || o.Kind() != kind || o.baseURL != hostedURLs[kind] || !o.listed() || o.ContextWindow(context.Background(), "m") != 0 {
			t.Fatalf("%s: %+v", kind, p)
		}
	}
	p, _ := Build("groq", "https://proxy.example.com/v1", "k", "")
	if p.(*OpenAICompat).baseURL != "https://proxy.example.com/v1" {
		t.Fatal("a base URL given by hand must win")
	}
	if Hosted("ollama") || Hosted("openai_compat") || Hosted("anthropic") {
		t.Fatal("local servers are not hosted services")
	}
}
