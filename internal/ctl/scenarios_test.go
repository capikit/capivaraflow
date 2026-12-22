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

// The scenarios that come with the repository load.
func TestRepositoryScenariosLoad(t *testing.T) {
	files, _ := filepath.Glob("../../scenarios/*.yaml")
	if len(files) < 3 {
		t.Fatalf("scenarios found: %v", files)
	}
	for _, f := range files {
		if _, err := loadScenario(f); err != nil {
			t.Error(err)
		}
	}
}

func TestScenarioJudge(t *testing.T) {
	var s scenario
	s.Expect.Steps = []string{"trigger.schedule", "table.insert|table.upsert"}
	s.Expect.MinSteps, s.Expect.MaxSteps = 2, 3
	g := domain.Graph{Nodes: []domain.Node{{Type: "trigger.schedule"}, {Type: "table.upsert"}, {Type: "http.request", Disabled: true}}}
	if p := s.judge(g); len(p) != 0 {
		t.Fatalf("a good workflow: %v", p)
	}
	g.Nodes = []domain.Node{{Type: "trigger.manual"}}
	if p := strings.Join(s.judge(g), "; "); p != "no trigger.schedule step; no table.insert or table.upsert step; 1 steps, at least 2 expected" {
		t.Fatal(p)
	}
	g.Nodes = make([]domain.Node, 5)
	if p := strings.Join(s.judge(g), "; "); !strings.Contains(p, "at most 3") {
		t.Fatal(p)
	}
}

// scenarioServer is a server whose assistant "builds" the given steps after
// one poll, or misbehaves as told.
type scenarioServer struct {
	mu       sync.Mutex
	steps    []string
	pending  bool
	lastErr  string
	busy     bool // never finishes
	runState string
	sent     []string
	deleted  bool
	stopped  bool
	polls    int
}

func (f *scenarioServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	out := func(v any) { json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == "POST" && strings.HasSuffix(p, "/workflows"):
		out(map[string]any{"id": "wf1", "name": "scenario"})
	case r.Method == "POST" && strings.HasSuffix(p, "/conversation/messages"):
		var b struct{ Text string }
		json.NewDecoder(r.Body).Decode(&b)
		f.sent = append(f.sent, b.Text)
		f.polls = 0
		out(map[string]any{})
	case r.Method == "POST" && strings.HasSuffix(p, "/conversation/stop"):
		f.stopped = true
		out(map[string]any{})
	case strings.HasSuffix(p, "/conversation"):
		f.polls++
		conv := map[string]any{"messages": []map[string]any{{"role": "user"}, {"role": "assistant"}}, "busy": f.busy || f.polls < 2, "lastError": f.lastErr}
		if f.pending {
			conv["pending"] = []map[string]any{{"id": "i1", "kind": "question"}}
		}
		out(conv)
	case r.Method == "POST" && strings.HasSuffix(p, "/run"):
		out(map[string]any{"executionId": "ex1"})
	case strings.Contains(p, "/executions/ex1"):
		out(map[string]any{"id": "ex1", "status": f.runState, "error": "boom", "check": true})
	case r.Method == "DELETE":
		f.deleted = true
		out(map[string]any{})
	case r.Method == "GET" && strings.HasSuffix(p, "/workflows/wf1"):
		var nodes []map[string]any
		for _, s := range f.steps {
			nodes = append(nodes, map[string]any{"type": s})
		}
		out(map[string]any{"id": "wf1", "graph": map[string]any{"nodes": nodes}})
	default:
		http.Error(w, `{"error":{"message":"no `+r.Method+" "+p+`"}}`, 404)
	}
}

func checkScenario(t *testing.T, f *scenarioServer, file string, more ...string) error {
	t.Helper()
	covServer(t, f.handle)
	old := scenarioPoll
	scenarioPoll = time.Millisecond
	t.Cleanup(func() { scenarioPoll = old })
	cmd := assistantCheckCmd()
	cmd.SetArgs(append([]string{file}, more...))
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	return cmd.Execute()
}

const ratesScenario = "scenario: Rates\nask: get the rates\nthen: [and the euro]\nexpect:\n  steps: [trigger.schedule, http.request]\n  check_run: true\n"

// The whole path: a workflow is made, each message is sent in turn, the
// result is judged, a check run confirms it and the workflow is deleted.
func TestAssistantCheckPasses(t *testing.T) {
	f := &scenarioServer{steps: []string{"trigger.schedule", "http.request"}, runState: "success"}
	if err := checkScenario(t, f, writeScenario(t, ratesScenario), "-o", "json"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.sent, "|") != "get the rates|and the euro" || !f.deleted {
		t.Fatalf("sent %v, deleted %v", f.sent, f.deleted)
	}
}

// What makes a scenario fail: a missing step, a failed check run, a
// question nobody answers, an assistant that stops with an error or never ends.
func TestAssistantCheckFails(t *testing.T) {
	for name, f := range map[string]*scenarioServer{
		"missing step": {steps: []string{"trigger.schedule"}, runState: "success"},
		"check run":    {steps: []string{"trigger.schedule", "http.request"}, runState: "error"},
		"question":     {steps: []string{"trigger.schedule", "http.request"}, pending: true},
		"error":        {steps: []string{"trigger.schedule", "http.request"}, lastErr: "quota"},
	} {
		if err := checkScenario(t, f, writeScenario(t, ratesScenario)); err == nil || !strings.Contains(err.Error(), "0 of 1") {
			t.Errorf("%s: %v", name, err)
		}
	}
	slow := &scenarioServer{busy: true}
	err := checkScenario(t, slow, writeScenario(t, "scenario: Slow\nask: x\ntimeout: 30ms\n"), "--keep")
	if err == nil || !slow.stopped || slow.deleted {
		t.Fatalf("a scenario out of time: %v, stopped %v, deleted %v", err, slow.stopped, slow.deleted)
	}
	if err := checkScenario(t, &scenarioServer{}, filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Fatal("a missing file ran")
	}
}
