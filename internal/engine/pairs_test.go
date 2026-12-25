package engine_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/nodes/native"
)

// Name/value settings arrive as they were written: numbers whole, a setting
// that is one expression giving all the pairs, and an expression that fails
// stopping the step instead of going out as text.
func TestNameValueSettings(t *testing.T) {
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	eng, _ := setup(t)
	engine.RegisterForTest(eng, native.All()...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		io.WriteString(w, r.RequestURI+" "+r.Header.Get("X-Shop")+" "+r.Header.Get("X-Count")+" "+string(body))
	}))
	t.Cleanup(srv.Close)

	runStep := func(typ string, params map[string]any) domain.Execution {
		t.Helper()
		return run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual,
			TriggerData: domain.Item{"shop": "North side", "more": map[string]any{"X-Shop": "n1", "X-Count": 2500000}, "tpl": map[string]any{"a": "{{ 1 + 1 }}"}},
			Graph: graph(t, []domain.PatchOp{
				{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
				{Op: "add_node", ID: "s", Type: typ, Name: "Step", Params: params},
				{Op: "connect", Source: "t", Target: "s"},
			})})
	}
	pair := func(name string, value any) map[string]any { return map[string]any{"name": name, "value": value} }

	res := runStep("http.request", map[string]any{"url": srv.URL + "/list?sort=when%20desc", "method": "POST", "bodyType": "form",
		"query": []any{pair("chat", 1234567890), pair("q", "{{ $json.shop }}"), pair("", "")}, "headers": "{{ $json.more }}",
		"form": map[string]any{"total": 1500000.5}})
	if res.Status != domain.StatusSuccess {
		t.Fatalf("%s: %s", res.Status, res.Error)
	}
	if got := runsOf(res, "s")[0].Output["main"][0]["data"]; got != "/list?sort=when%20desc&chat=1234567890&q=North%20side n1 2500000 total=1500000.5" {
		t.Errorf("sent %v", got)
	}

	res = runStep("core.set", map[string]any{"fields": "{{ $json.tpl }}", "keepOnlySet": true})
	if got := runsOf(res, "s")[0].Output["main"][0]; res.Status != domain.StatusSuccess || len(got) != 1 || got["a"] != "{{ 1 + 1 }}" {
		t.Errorf("fields from one expression: %s %v", res.Error, got)
	}

	// An object kept from before such settings were stored as a list.
	res = runStep("core.set", map[string]any{"fields": map[string]any{"b": "{{ $json.shop }}", "a": 1}, "keepOnlySet": true})
	if got := runsOf(res, "s")[0].Output["main"][0]; res.Status != domain.StatusSuccess || len(got) != 2 || got["b"] != "North side" {
		t.Errorf("fields as an object: %s %v", res.Error, got)
	}

	for _, c := range []struct {
		typ    string
		params map[string]any
		want   string
	}{
		{"http.request", map[string]any{"url": srv.URL, "headers": []any{pair("X-Shop", "{{ $json.none.trim() }}")}}, "headers: X-Shop: "},
		{"http.request", map[string]any{"url": srv.URL, "query": "{{ $json.shop }}"}, "query: expected pairs, got text"},
		{"http.request", map[string]any{"url": srv.URL, "bodyType": "form", "form": "{{ $json.none.trim() }}"}, "form: "},
		{"core.set", map[string]any{"fields": []any{pair("id", "{{ $json.none.trim() }}")}}, "field id: "},
	} {
		if res := runStep(c.typ, c.params); res.Status != domain.StatusError || !strings.Contains(res.Error, c.want) {
			t.Errorf("%s %v: %s %q, want %q", c.typ, c.params, res.Status, res.Error, c.want)
		}
	}
}

// Another source when a step fails: the step goes on with its error, and a
// condition right after it sends only what failed there. The assistant, the
// command line and the error for an output that is not there all say so.
func TestAnotherSourceWhenAStepFails(t *testing.T) {
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	eng, _ := setup(t)
	engine.RegisterForTest(eng, native.All()...)
	first := http.StatusTooManyRequests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/first" {
			w.WriteHeader(first)
		}
		io.WriteString(w, `{"from": "`+r.URL.Path+`"}`)
	}))
	t.Cleanup(srv.Close)
	on := true
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "http.request", Name: "First", ContinueOnFail: &on, Params: map[string]any{"url": srv.URL + "/first"}},
		{Op: "add_node", ID: "if", Type: "core.if", Name: "Failed?", Params: map[string]any{"condition": "{{ $json.error }}"}},
		{Op: "add_node", ID: "b", Type: "http.request", Name: "Second", Params: map[string]any{"url": srv.URL + "/second"}},
		{Op: "add_node", ID: "end", Type: "core.set", Name: "End"},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", Target: "if"},
		{Op: "connect", Source: "if", SourcePort: "true", Target: "b"},
		{Op: "connect", Source: "if", SourcePort: "false", Target: "end"},
		{Op: "connect", Source: "b", Target: "end"},
	})
	for status, want := range map[int]string{http.StatusTooManyRequests: "/second", http.StatusOK: "/first"} {
		first = status
		res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g})
		if res.Status != domain.StatusSuccess {
			t.Fatalf("the first answers %d: %s %s", status, res.Status, res.Error)
		}
		if got := runsOf(res, "end")[0].Output["main"]; len(got) != 1 || got[0]["from"] != want {
			t.Errorf("the first answers %d: %v, want the answer of %s", status, got, want)
		}
	}
}
