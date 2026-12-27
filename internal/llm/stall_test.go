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

// An answer that starts and then sends nothing is dropped after stallAfter
// (keep-alive comments do not count), and may be sent again; one that keeps
// sending finishes.
func TestStreamStall(t *testing.T) {
	old := stallAfter
	stallAfter = 150 * time.Millisecond
	defer func() { stallAfter = old }()
	release := make(chan struct{})
	defer close(release)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		switch r.Header.Get("X-Case") {
		case "stall":
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
			f.Flush()
			for range 5 { // only keep-alives, then nothing
				fmt.Fprint(w, ": keep-alive\n\n")
				f.Flush()
				time.Sleep(40 * time.Millisecond)
			}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		default:
			for i := range 4 {
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%d\"}}]}\n\n", i)
				f.Flush()
				time.Sleep(100 * time.Millisecond) // slower than nothing, under stallAfter
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	defer srv.Close()
	o := NewOpenAICompat("nvidia", srv.URL, "k", "m")

	resp, err := o.Stream(context.Background(), Request{}, nil)
	if err != nil || resp.Message.Parts[0].Text != "0123" {
		t.Fatalf("a slow but steady answer: %v %+v", err, resp)
	}

	o.http.Transport = caseHeader{o.http.Transport, "stall"}
	start := time.Now()
	_, err = o.Stream(context.Background(), Request{}, nil)
	var st *StallError
	if !errors.As(err, &st) || time.Since(start) > 2*time.Second {
		t.Fatalf("stalled answer: %v after %s", err, time.Since(start))
	}
	if ok, _ := Retryable(err); !ok || Problem(err) != ProblemSilent {
		t.Fatalf("retryable %v, problem %q", ok, Problem(err))
	}
	if err.Error() == "" {
		t.Fatal("no message")
	}
	// Cancelled by the caller is not a stall.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := o.Stream(ctx, Request{}, nil); errors.As(err, &st) {
		t.Fatalf("a cancelled call reported as a stall: %v", err)
	}
}

// An answer whose connection closes in the middle is not the whole answer: it
// is asked again, not taken as it is. A server that never says how an answer
// ends is believed the second time.
func TestAnswerCutInTheMiddle(t *testing.T) {
	end := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"The commission is now\"}}]}\n\n"+end)
	}))
	defer srv.Close()
	reason := func(s string) string {
		return "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"" + s + "\"}]}\n\n"
	}
	ask := func(o *OpenAICompat) error {
		_, err := o.Stream(context.Background(), Request{}, nil)
		return err
	}
	for _, whole := range []string{"data: [DONE]\n\n", reason("stop"), reason("STOP"), reason("length")} {
		if end = whole; ask(NewOpenAICompat("openai-compatible", srv.URL, "k", "m")) != nil {
			t.Errorf("an answer that ends with %q was refused", whole)
		}
	}
	for _, cut := range []string{"", reason("error"), reason("network_error") + "data: [DONE]\n\n"} {
		end = cut
		o := NewOpenAICompat("openai-compatible", srv.URL, "k", "m")
		err := ask(o)
		var st *StallError
		if !errors.As(err, &st) || !st.Cut || err.Error() == "" {
			t.Fatalf("an answer that ends with %q: %v", cut, err)
		}
		if again, _ := Retryable(err); !again {
			t.Error("it is not asked again")
		}
		if err := ask(o); err != nil {
			t.Errorf("a server that always ends like this cannot be used: %v", err)
		}
	}
}

type caseHeader struct {
	rt   http.RoundTripper
	name string
}

func (c caseHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set("X-Case", c.name)
	return c.rt.RoundTrip(r)
}
