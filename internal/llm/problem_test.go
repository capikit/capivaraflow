package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProblem(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&HTTPError{Status: 401}, ProblemAuth},
		{&HTTPError{Status: 403}, ProblemAccess},
		{&HTTPError{Status: 402}, ProblemQuota},
		{&HTTPError{Status: 429, Body: "You exceeded your current quota"}, ProblemQuota},
		{&HTTPError{Status: 429}, ProblemRateLimit},
		{&HTTPError{Status: 404}, ProblemModel},
		{&HTTPError{Status: 503, Body: `{"type":"Overloaded"}`}, ProblemOverloaded},
		{&HTTPError{Status: 500}, ProblemServer},
		{&HTTPError{Status: 400}, ProblemRequest},
		{fmt.Errorf("nvidia: %w", ErrNoModel), ProblemNoModel},
		{&SilentError{Provider: "nvidia", After: time.Minute}, ProblemSilent},
		{errors.New("a tool broke"), ""},
		{context.Canceled, ""},
	} {
		if got := Problem(c.err); got != c.want {
			t.Errorf("Problem(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	if ok, _ := Retryable(&SilentError{}); ok {
		t.Error("a silent provider must not be called again")
	}
}

// With no model chosen and a list that cannot be read, the call fails with
// a reason of its own.
func TestNoModelChosen(t *testing.T) {
	for _, kind := range []string{"nvidia", "openai"} {
		_, err := NewOpenAICompat(kind, "http://127.0.0.1:1", "k", "").Stream(context.Background(), Request{}, func(Event) {})
		if !errors.Is(err, ErrNoModel) {
			t.Errorf("%s: got %v, want ErrNoModel", kind, err)
		}
	}
}

// A person who chose no model gets a chat model of the catalogue, never an
// embedding, speech or filter model that happens to come first.
func TestPickModel(t *testing.T) {
	list := []string{"bigcode/starcoder2-15b", "fastino/gliner2-pii", "google/gemma-3-12b-it", "minimaxai/minimax-m2",
		"moonshotai/kimi-k3", "nvidia/ai-synthetic-video-detector", "nvidia/cosmos-reason1-7b", "nvidia/embed-qa-4",
		"nvidia/nemotron-3.5-super", "nvidia/parakeet-ctc-1.1b-asr"}
	if got := PickModel(list); got != "nvidia/nemotron-3.5-super" {
		t.Errorf("picked %q", got)
	}
	if got := PickModel([]string{"text-embedding-3-large", "whisper-1", "o9-mini", "gpt-5-mini"}); got != "gpt-5-mini" {
		t.Errorf("picked %q", got)
	}
	google := []string{"models/gemini-2.5-computer-use-preview", "models/gemini-3.5-flash", "models/gemini-flash-latest", "models/gemini-live-1", "models/gemma-4-26b", "models/lyria-4"}
	if got := PickModel(google); got != "models/gemini-flash-latest" {
		t.Fatalf("Google's catalogue: %q", got)
	}
	if got := ChatModels(google); len(got) != 3 {
		t.Fatalf("models that hold no conversation are left out: %v", got)
	}
	if got := PickModel([]string{"acme/embed-1", "acme/talker-1"}); got != "acme/talker-1" {
		t.Errorf("picked %q", got)
	}
	if got := PickModel([]string{"nvidia/embed-qa-4", "whisper-1"}); got != "" {
		t.Errorf("picked %q from a list with no chat model", got)
	}
}

// A provider that accepts the call and then says nothing fails as silent.
func TestSilentProvider(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	p := NewOpenAICompat("nvidia", srv.URL, "k", "m")
	p.http.Transport.(*http.Transport).ResponseHeaderTimeout = 50 * time.Millisecond
	_, err := p.Stream(context.Background(), Request{}, func(Event) {})
	var se *SilentError
	if !errors.As(err, &se) || Problem(err) != ProblemSilent {
		t.Fatalf("got %v, want a SilentError", err)
	}
}
