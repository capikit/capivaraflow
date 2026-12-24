package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const groqLarge = `{"error":{"message":"Request too large for model ` + "`m`" + ` in organization ` + "`org_01abcdefgh1234`" + ` service tier ` + "`on_demand`" + ` on tokens per minute (TPM): Limit 8000, Requested 9108, please reduce your message size and try again. Upgrade at https://example.com/settings/billing","type":"tokens","code":"rate_limit_exceeded"}}`

func TestTooLarge(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		limit  int
		ok     bool
	}{
		{413, groqLarge, 8000, true},
		{429, "Request too large on tokens per min (TPM): Limit 30000, Requested 40000", 30000, true},
		{413, "too many input tokens per minute", defaultLimit, true},
		{429, "Rate limit on tokens per minute (TPM): Limit 8000, Used 7000, Requested 2000", 0, false},
		{413, "body too large", 0, false},
		{400, "maximum context length", 0, false},
	} {
		err := &HTTPError{Provider: "x", Status: c.status, Body: c.body}
		limit, ok := TooLarge(err)
		if ok != c.ok || (ok && limit != c.limit) {
			t.Errorf("%d %.40s: %d %v", c.status, c.body, limit, ok)
		}
		if again, _ := Retryable(err); ok && again {
			t.Error("a request too large for the plan is not sent again as it is")
		}
	}
	large := &HTTPError{Provider: "groq", Status: 413, Body: groqLarge}
	if Problem(large) != ProblemTooLarge || ContextOverflow(large) {
		t.Errorf("problem %q", Problem(large))
	}
	// A minute's limit is a matter of waiting, not of an empty account.
	if got := Problem(&HTTPError{Status: 429, Body: "tokens per minute: upgrade at /billing"}); got != ProblemRateLimit {
		t.Errorf("got %q", got)
	}
}

// Error answers are said in words: no JSON, no account identifiers.
func TestErrorsInWords(t *testing.T) {
	for body, want := range map[string]string{
		groqLarge: "Request too large for model `m` service tier",
		`[{"error":{"code":503,"message":"High demand.","status":"UNAVAILABLE"}}]`:                                                                                                      "High demand.",
		`{"error":{"message":"Provider returned error","code":404,"metadata":{"raw":"{\"status\":404,\"detail\":\"Not found for account 'abc-DEF'\"}"}},"user_id":"user_3Fabcdefgh12"}`: "Not found for this account",
		`plain text`: "plain text",
	} {
		got := (&HTTPError{Provider: "p", Status: 500, Body: body}).Error()
		if !strings.HasPrefix(got, "p: HTTP 500: "+want) || strings.Contains(got, "org_") || strings.Contains(got, "user_") || strings.Contains(got, "{") {
			t.Errorf("%s", got)
		}
	}
}

func TestRetryDelayInBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"error":{"details":[{"retryDelay": "16.5s"}]}}`))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if e := httpError("gemini", resp); e.RetryAfter != 16500*time.Millisecond {
		t.Fatalf("%v", e.RetryAfter)
	}
}

type pickyFake struct {
	modelsFake
	kind string
	errs map[string]error
	slow string
}

func (f *pickyFake) Kind() string { return f.kind }
func (f *pickyFake) Stream(ctx context.Context, r Request, on func(Event)) (*Response, error) {
	f.tried = append(f.tried, r.Model)
	if r.Model == f.slow {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err := f.errs[r.Model]; err != nil {
		return nil, err
	}
	on(Event{Type: "text_delta", Text: "x"})
	return &Response{}, nil
}

// A model that is busy, silent or takes only small requests gives way at
// once, and is asked last for a while.
func TestModelsThatFailGoLast(t *testing.T) {
	old := quickAnswer
	quickAnswer = 30 * time.Millisecond
	defer func() { quickAnswer = old }()
	f := &pickyFake{kind: "groq", slow: "silent", errs: map[string]error{
		"busy": &HTTPError{Status: 503}, "small": &HTTPError{Status: 413, Body: groqLarge}}}
	req := Request{Model: "busy, small, silent, good"}
	nothing := func(Event) {}
	resp, err := StreamModels(context.Background(), f, req, nothing)
	if err != nil || resp.Model != "good" || len(f.tried) != 4 {
		t.Fatalf("%+v %v %v", resp, err, f.tried)
	}
	f.tried = nil
	if resp, err = StreamModels(context.Background(), f, req, nothing); err != nil || resp.Model != "good" || len(f.tried) != 1 {
		t.Fatalf("the models that failed are not asked first again: %v %v", f.tried, err)
	}
	if RequestLimit(f, "small") != 8000 || RequestLimit(f, "small, good") != 0 {
		t.Fatal("the limit that was learned")
	}
	// A list that ends in silence says so; a person's stop is not silence.
	quickAnswer = 10 * time.Millisecond
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer stop()
	if _, err := StreamModels(ctx, f, Request{Model: "silent"}, nothing); err != context.DeadlineExceeded {
		t.Fatalf("the only model has its full time: %v", err)
	}
	// What one key learns is not another's.
	a, _ := Build("groq", "", "key-a", "")
	b, _ := Build("groq", "", "key-b", "")
	learn(a, "m", func(l *lesson) { l.limit, l.until = 5, time.Now().Add(time.Minute) })
	if RequestLimit(a, "m") != 5 || RequestLimit(b, "m") != 0 || strings.Contains(account(a), "key-a") {
		t.Fatal("limits are kept by key, without holding it")
	}
}
