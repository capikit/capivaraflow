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

// A hosted catalogue with no model chosen fails with a reason instead of
// taking the first model of the list.
func TestNoModelChosen(t *testing.T) {
	for _, kind := range []string{"nvidia", "openai"} {
		_, err := NewOpenAICompat(kind, "http://127.0.0.1:1", "k", "").Stream(context.Background(), Request{}, func(Event) {})
		if !errors.Is(err, ErrNoModel) {
			t.Errorf("%s: got %v, want ErrNoModel", kind, err)
		}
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
