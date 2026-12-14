package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContextWindow(t *testing.T) {
	llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/props" || r.URL.Query().Get("model") != "small" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"default_generation_settings":{"n_ctx":8192}}`))
	}))
	defer llama.Close()
	if n := NewOpenAICompat("openai_compat", llama.URL+"/v1", "", "small").ContextWindow(context.Background(), ""); n != 8192 {
		t.Fatalf("llama.cpp: %d", n)
	}

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/show" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"parameters":"stop \"<end>\"\nnum_ctx 16384"}`))
	}))
	defer ollama.Close()
	if n := NewOpenAICompat("ollama", ollama.URL+"/v1", "", "").ContextWindow(context.Background(), "qwen"); n != 16384 {
		t.Fatalf("ollama: %d", n)
	}

	silent := httptest.NewServer(http.NotFoundHandler())
	defer silent.Close()
	if n := NewOpenAICompat("openai_compat", silent.URL+"/v1", "", "m").ContextWindow(context.Background(), ""); n != 0 {
		t.Fatalf("unknown server: %d", n)
	}
	if n := NewOpenAICompat("openai", llama.URL+"/v1", "", "small").ContextWindow(context.Background(), ""); n != 0 {
		t.Fatalf("cloud API must not be probed: %d", n)
	}
}
