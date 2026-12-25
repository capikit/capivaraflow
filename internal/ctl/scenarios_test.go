package ctl

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

func writeScenario(t *testing.T, body string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "s.yaml")
	if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// A scenario file says what to ask and what to expect; a field it does not
// know, a missing message and a mode that would wait for a person are refused.
func TestLoadScenario(t *testing.T) {
	s, err := loadScenario(writeScenario(t, "scenario: Rates\nask: get the rates\nthen: [and the euro]\nexpect:\n  steps: [http.request]\n  check_run: true\n"))
	if err != nil || s.Mode != "auto" || s.Timeout != 10*time.Minute || len(s.Then) != 1 || !s.Expect.CheckRun {
		t.Fatalf("%+v %v", s, err)
	}
	for name, body := range map[string]string{
		"unknown field": "scenario: a\nask: b\nexpects: {}\n",
		"no message":    "scenario: a\n",
		"mode ask":      "scenario: a\nask: b\nmode: ask\n",
	} {
		if _, err := loadScenario(writeScenario(t, body)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := loadScenario(filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Error("a missing file was accepted")
	}
}

// The scenarios that come with the repository load, name steps and blocks that
// exist, and use what was built: steps alone say nothing of whether it works.
func TestRepositoryScenarios(t *testing.T) {
	files, _ := filepath.Glob("../../scenarios/*.yaml")
	if len(files) < 9 {
		t.Fatalf("scenarios found: %v", files)
	}
	known := map[string]bool{}
	for _, n := range append(core.All(), native.All()...) {
		known[n.Descriptor().Type] = true
	}
	for _, b := range domain.AppBlockTypes {
		known["app."+b] = true
	}
	for _, f := range files {
		s, err := loadScenario(f)
		if err != nil {
			t.Error(err)
			continue
		}
		e := s.Expect
		if !e.CheckRun && e.Runs == 0 && len(e.Requests) == 0 && len(e.Forms) == 0 {
			t.Errorf("%s: nothing it builds is used", f)
		}
		for _, step := range e.Steps {
			for _, kind := range strings.Split(step, "|") {
				if !known[kind] {
					t.Errorf("%s: there is no %q", f, kind)
				}
			}
		}
	}
}

// A scenario's tables write their dates by the distance from today, and a
// line for each of several days at once.
func TestScenarioDays(t *testing.T) {
	now := time.Date(2026, 3, 2, 15, 0, 0, 0, time.UTC)
	got := withDays("day,month,what\ntoday,month,a\ntoday-2,month-1,b\ntoday-0..2,month-3,c\n2026-01-01,-,todays", now)
	want := "day,month,what\n2026-03-02,2026-03-01,a\n2026-02-28,2026-02-01,b\n" +
		"2026-03-02,2025-12-01,c\n2026-03-01,2025-12-01,c\n2026-02-28,2025-12-01,c\n2026-01-01,-,todays"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Numbers count by their value and words by their letters, whatever way they
// are written; a row holds values, each in a column of its own.
func TestScenarioWords(t *testing.T) {
	for _, c := range []struct {
		text string
		want any
		yes  bool
	}{
		{"Total: R$ 1.234,50", 1234.5, true}, {"Total: R$ 1.234,50", 1234, false}, {`{"total":225}`, "225", true}, {"1225 items", 225, false},
		{"35 pedidos.", "35|40", true}, {"São Paulo, praça da SÉ", "Praca da Sé", true}, {"nothing found", "não|not found", false}, {"it was not found", "não|not found", true},
		{"", "a", false},
	} {
		if says(c.text, c.want) != c.yes {
			t.Errorf("%q says %v: %v", c.text, c.want, !c.yes)
		}
	}
	row := map[string]any{"id": 7.0, "who": "Ana", "total": 15000.0, "part": "850,00", "extra": nil}
	for _, c := range []struct {
		want []any
		yes  bool
	}{
		{[]any{"ana", 15000, 850}, true}, {[]any{850, "Ana"}, true}, {[]any{"Ana", 7}, false}, {[]any{"Ana", "Ana"}, false}, {[]any{15000, 15000}, false}, {nil, true},
	} {
		if holdsRow(row, c.want) != c.yes {
			t.Errorf("%v in the row: %v", c.want, !c.yes)
		}
	}
}

// scenarioServer is a server whose assistant "builds" a workflow after one
// poll, or misbehaves as told. What it is asked to delete is in deleted.
type scenarioServer struct {
	mu      sync.Mutex
	steps   []string
	pending bool
	lastErr string
	busy    bool // never finishes
	run     string
	sent    []string
	deleted []string
	stopped bool
	polls   int
}

func (f *scenarioServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, p, _ := strings.Cut(r.URL.Path, "/workspaces/")
	_, p, _ = strings.Cut(p, "/")
	out := func(v any) { json.NewEncoder(w).Encode(v) }
	workflow := map[string]any{"id": "wf1", "name": "Rates", "projectId": "p1"}
	switch r.Method + " " + p {
	case "POST projects":
		out(map[string]any{"id": "p1"})
	case "POST workflows":
		out(workflow)
	case "GET projects/p1":
		out(map[string]any{"project": map[string]any{"id": "p1"}, "workflows": []any{workflow}, "counts": map[string]any{"infra": 1}})
	case "GET workflows/wf1":
		var nodes []map[string]any
		for _, s := range f.steps {
			nodes = append(nodes, map[string]any{"id": s, "type": s, "name": s})
		}
		workflow["graph"] = map[string]any{"nodes": nodes}
		out(workflow)
	case "GET apps":
		out([]any{map[string]any{"id": "a1", "name": "Page"}})
	case "GET apps/a1":
		out(map[string]any{"id": "a1", "name": "Page", "pages": []any{}})
	case "GET tables":
		out([]any{map[string]any{"name": "rates"}})
	case "GET infra/volume":
		out([]any{map[string]any{"name": "files"}})
	case "POST workflows/wf1/conversation/messages":
		var b struct{ Text string }
		json.NewDecoder(r.Body).Decode(&b)
		f.sent = append(f.sent, b.Text)
		f.polls = 0
		out(map[string]any{})
	case "POST workflows/wf1/conversation/stop":
		f.stopped = true
		out(map[string]any{})
	case "GET workflows/wf1/conversation":
		f.polls++
		conv := map[string]any{"messages": []map[string]any{{"role": "user"}, {"role": "assistant", "inputTokens": 120, "outputTokens": 7, "parts": []any{map[string]any{"type": "text", "text": "Done."}}}},
			"busy": f.busy || f.polls < 2, "lastError": f.lastErr}
		if f.pending {
			conv["pending"] = []map[string]any{{"id": "i1", "kind": "question"}}
		}
		out(conv)
	case "POST workflows/wf1/run":
		out(map[string]any{"executionId": "ex1"})
	case "GET executions": // one the assistant left paused
		out([]any{map[string]any{"id": "ex0", "status": "waiting"}})
	case "GET waits":
		out([]any{})
	case "GET executions/ex1":
		out(map[string]any{"id": "ex1", "status": f.run, "error": "boom", "check": true})
	case "POST executions/ex0/stop":
		f.deleted = append(f.deleted, "run ex0")
		out(map[string]any{})
	default:
		if r.Method == "DELETE" {
			f.deleted = append(f.deleted, p)
			out(map[string]any{})
			return
		}
		http.Error(w, `{"error":{"message":"no `+r.Method+" "+p+`"}}`, 404)
	}
}

func checkScenario(t *testing.T, f *scenarioServer, file string, more ...string) (string, error) {
	t.Helper()
	covServer(t, f.handle)
	old := scenarioPoll
	scenarioPoll = time.Millisecond
	t.Cleanup(func() { scenarioPoll = old })
	cmd := assistantCheckCmd()
	cmd.SetArgs(append([]string{file}, more...))
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	var err error
	out := cliStdout(t, func() { err = cmd.Execute() })
	return out, err
}

const ratesScenario = "scenario: Rates\nask: get the rates\nthen: [and the euro]\nexpect:\n  steps: [trigger.schedule, http.request]\n  check_run: true\n"

// The whole path: a project is made, each message is sent in turn, the result
// is judged, and everything goes away, what still runs first.
func TestAssistantCheckPasses(t *testing.T) {
	f := &scenarioServer{steps: []string{"trigger.schedule", "http.request"}, run: "success"}
	out, err := checkScenario(t, f, writeScenario(t, ratesScenario), "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Join(f.sent, "|") != "get the rates|and the euro" {
		t.Errorf("sent %v", f.sent)
	}
	if got := strings.Join(f.deleted, " "); got != "run ex0 workflows/wf1 infra/volume/files apps/a1 tables/rates projects/p1" {
		t.Errorf("deleted %s", got)
	}
	for _, want := range []string{`"passed": true`, `"steps": 2`, `"tokensIn": 120`, `"tokensOut": 7`, `"said": "Done."`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
}

// What makes a scenario fail: a missing step, a failed check run, a
// question nobody answers, an assistant that stops with an error or never ends.
func TestAssistantCheckFails(t *testing.T) {
	built := []string{"trigger.schedule", "http.request"}
	for want, f := range map[string]*scenarioServer{
		"no http.request":                         {steps: built[:1], run: "success"},
		"the check run ended in error: boom":      {steps: built, run: "error"},
		"the assistant stopped to ask (question)": {steps: built, pending: true},
		"the assistant stopped: quota":            {steps: built, lastErr: "quota"},
	} {
		out, err := checkScenario(t, f, writeScenario(t, ratesScenario))
		if err == nil || !strings.Contains(err.Error(), "0 of 1") || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s", want, err, out)
		}
	}
	slow := &scenarioServer{busy: true}
	out, err := checkScenario(t, slow, writeScenario(t, "scenario: Slow\nask: x\ntimeout: 30ms\n"), "--keep")
	if err == nil || !slow.stopped || len(slow.deleted) > 0 || !strings.Contains(out, "still working") || !strings.Contains(out, `left in the project "scenario: Slow`) {
		t.Fatalf("a scenario out of time: %v, stopped %v, deleted %v\n%s", err, slow.stopped, slow.deleted, out)
	}
	if _, err := checkScenario(t, &scenarioServer{}, filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Fatal("a missing file ran")
	}
}
