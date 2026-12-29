package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetryable(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&HTTPError{Status: 429}, true},
		{&HTTPError{Status: 529}, true},
		{&HTTPError{Status: 503}, true},
		{&HTTPError{Status: 400}, false},
		{&HTTPError{Status: 401}, false},
		{fmt.Errorf("ollama: %w", syscall.ECONNREFUSED), true},
		{context.Canceled, false},
		{errors.New("bad tool schema"), false},
	}
	for _, c := range cases {
		if got, _ := Retryable(c.err); got != c.want {
			t.Errorf("Retryable(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestRetryAfterHeader(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "7")
	if retryAfter(h) != 7*time.Second {
		t.Fatal("seconds")
	}
	h.Set("Retry-After", "100000")
	if retryAfter(h) != 2*time.Minute {
		t.Fatal("capped at two minutes")
	}
}

func TestRetryWaitsAndStops(t *testing.T) {
	calls, waits := 0, 0
	v, err := Retry(context.Background(), 5, func() (int, bool, error) {
		calls++
		if calls < 3 {
			return 0, false, &HTTPError{Status: 429, RetryAfter: time.Millisecond}
		}
		return 42, false, nil
	}, func(int, time.Duration, error) { waits++ })
	if err != nil || v != 42 || calls != 3 || waits != 2 {
		t.Fatalf("v=%d err=%v calls=%d waits=%d", v, err, calls, waits)
	}
	// A call that already streamed output is not repeated.
	calls = 0
	_, err = Retry(context.Background(), 5, func() (int, bool, error) {
		calls++
		return 0, true, &HTTPError{Status: 529}
	}, nil)
	if err == nil || calls != 1 {
		t.Fatalf("started calls must not repeat: calls=%d", calls)
	}
	// Errors that will not change are returned at once.
	calls = 0
	_, _ = Retry(context.Background(), 5, func() (int, bool, error) { calls++; return 0, false, &HTTPError{Status: 400} }, nil)
	if calls != 1 {
		t.Fatalf("a 400 is final: calls=%d", calls)
	}
}

// A limit of requests in a minute is over before the attempts are, also when
// the provider does not say how long it takes. One that is only busy is asked
// again soon.
func TestRetryOutlastsALimitPerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		v, err := Retry(t.Context(), 4, func() (int, bool, error) {
			if time.Since(start) < time.Minute {
				return 0, false, &HTTPError{Status: 429, Body: `{"status":429,"title":"Too Many Requests"}`}
			}
			return 42, false, nil
		}, nil)
		if took := time.Since(start); err != nil || v != 42 || took > 90*time.Second {
			t.Fatalf("v=%d err=%v after %v", v, err, took)
		}
		start = time.Now()
		_, _ = Retry(t.Context(), 4, func() (int, bool, error) { return 0, false, &HTTPError{Status: 503} }, nil)
		if took := time.Since(start); took > 20*time.Second {
			t.Fatalf("a busy provider was waited for %v", took)
		}
	})
}

func TestContextOverflow(t *testing.T) {
	llama := &HTTPError{Status: 400, Body: `{"error":{"message":"the request exceeds the available context size, try increasing it"}}`}
	openai := &HTTPError{Status: 400, Body: `This model's maximum context length is 128000 tokens`}
	other := &HTTPError{Status: 400, Body: `invalid tool name`}
	if !ContextOverflow(llama) || !ContextOverflow(openai) || ContextOverflow(other) || ContextOverflow(&HTTPError{Status: 429, Body: "too long"}) {
		t.Fatal("overflow detection")
	}
}

func TestBackoffGrows(t *testing.T) {
	if Backoff(1) < 2*time.Second || Backoff(1) > 3*time.Second || Backoff(10) > 36*time.Second {
		t.Fatalf("%v %v", Backoff(1), Backoff(10))
	}
}
