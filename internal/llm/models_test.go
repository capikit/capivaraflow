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
	if FirstModel("x, y") != "x" || len(Models("")) != 1 {
		t.Fatal("Models")
	}
}
