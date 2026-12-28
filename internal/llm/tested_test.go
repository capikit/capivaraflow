package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// A provider that was just saved is asked for its models: what came of it, and
// how much of the provider that tried.
func TestProviderIsTested(t *testing.T) {
	const list = `{"data":[{"id":"small"},{"id":"large"}]}`
	answers := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }
	}
	onlyWith := func(key string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+key {
				answers(401, `{"error":{"message":"Invalid API Key","type":"invalid_request_error"}}`)(w, r)
				return
			}
			answers(200, list)(w, r)
		}
	}
	for _, c := range []struct {
		name, kind, key string
		h               http.HandlerFunc
		tested, words   string
		problem         string
		noList          bool
	}{
		{"the key is right", "openai_compat", "right", onlyWith("right"), TestedAll, "", "", false},
		{"the key is wrong", "openai_compat", "wrong", onlyWith("right"), "", "Invalid API Key", ProblemAuth, false},
		{"it takes no key", "ollama", "", answers(200, list), TestedAll, "", "", false},
		{"anybody sees the list", "openai_compat", "any", answers(200, list), TestedAddress, "", "", false},
		{"an address without a list", "openai_compat", "any", answers(404, ""), "", "HTTP 404", ProblemModel, true},
		{"a hosted service always has one", "groq", "any", answers(404, `{"error":{"message":"Not found"}}`), "", "Not found", ProblemModel, false},
		{"the address of a page", "openai_compat", "", answers(200, "<html></html>"), "", "openai_compat: this address does not answer with a list of models: check it", "", false},
	} {
		srv := httptest.NewServer(c.h)
		p := NewOpenAICompat(c.kind, srv.URL, c.key, "")
		models, tested, err := Test(context.Background(), p)
		srv.Close()
		if tested != c.tested || (err == nil) != (c.words == "") || (err == nil && len(models) != 2) {
			t.Errorf("%s: %v %q %v", c.name, models, tested, err)
			continue
		}
		if err == nil {
			continue
		}
		if got := Words(err); got != c.words {
			t.Errorf("%s: it says %q", c.name, got)
		}
		if got := Problem(err); got != c.problem {
			t.Errorf("%s: the problem is %q", c.name, got)
		}
		if NoModelList(p, err) != c.noList {
			t.Errorf("%s: no list of models = %v", c.name, !c.noList)
		}
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	_, _, err := Test(context.Background(), NewOpenAICompat("ollama", gone.URL, "", ""))
	if err == nil || Problem(err) != ProblemNetwork || Words(err) == err.Error() {
		t.Errorf("nobody at the address: %v", err)
	}

	srv := httptest.NewServer(answers(401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
	defer srv.Close()
	a := NewAnthropic("wrong", srv.URL, "")
	a.models.Options = append(a.models.Options, option.WithMaxRetries(0))
	if _, _, err := Test(context.Background(), a); err == nil || Words(err) != "invalid x-api-key" || Problem(err) != ProblemAuth || NoModelList(a, err) {
		t.Errorf("a key refused by Claude: %v", err)
	}
	// The list of a tool on this server does not tell whether it is signed in.
	if _, tested, err := Test(context.Background(), &ClaudeCode{}); err != nil || tested != TestedNothing {
		t.Errorf("a tool: %q %v", tested, err)
	}
}
