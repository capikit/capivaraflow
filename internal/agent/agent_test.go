package agent_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// scripted is a fake model that replays a fixed list of turns and records
// what it was sent.
type scripted struct {
	mu    sync.Mutex
	turns []llm.Message
	seen  []llm.Request
}

func (s *scripted) Kind() string                             { return "fake" }
func (s *scripted) DefaultModel() string                     { return "fake-1" }
func (s *scripted) Models(context.Context) ([]string, error) { return []string{"fake-1"}, nil }
func (s *scripted) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return s, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}
func (s *scripted) Stream(_ context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, req)
	if len(s.turns) == 0 {
		return &llm.Response{Message: llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "done"}}}, StopReason: "end_turn"}, nil
	}
	m := s.turns[0]
	s.turns = s.turns[1:]
	stop := "end_turn"
	for _, p := range m.Parts {
		if p.Type == "text" {
			on(llm.Event{Type: "text_delta", Text: p.Text})
		}
		if p.Type == "tool_call" {
			stop = "tool_use"
		}
	}
	return &llm.Response{Message: m, StopReason: stop}, nil
}

func call(id, name string, input any) llm.Part {
	b, _ := json.Marshal(input)
	return llm.Part{Type: "tool_call", ID: id, Name: name, Input: b}
}

type fixture struct {
	st   *store.Store
	eng  *engine.Engine
	bus  *eventbus.Bus
	log  *slog.Logger
	u    *domain.User
	ws   domain.Workspace
	wf   *domain.Workflow
	conv domain.Conversation
	data *userdata.Store  // the tables the steps use; the assistant has them after SetUserData
	mode domain.AgentMode // of the messages converse sends; "" is auto
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(dir, "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	vault := crypto.TestVault()
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	bus := eventbus.New()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	data := userdata.New(filepath.Join(dir, "tables"))
	t.Cleanup(func() { data.Close() })
	eng := engine.New(reg, script.New(time.Second), st, bus, vault, nil, engine.Options{Workers: 2, UserData: data}, log)
	ectx, cancel := context.WithCancel(ctx)
	t.Cleanup(func() { cancel(); eng.Stop() })
	eng.Start(ectx)

	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, u, "W")
	if err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: ws.ID, Name: "Untitled", CreatedBy: u.ID}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	conv, err := st.ConversationForWorkflow(ctx, *wf, u.ID)
	if err != nil {
		t.Fatal(err)
	}

	return &fixture{st: st, eng: eng, bus: bus, log: log, u: u, ws: ws, wf: wf, conv: conv, data: data}
}

func TestAgentBuildsAndTestsWorkflow(t *testing.T) {
	f := setup(t)
	ctx, st, eng, bus, log, u, ws, wf, conv := context.Background(), f.st, f.eng, f.bus, f.log, f.u, f.ws, f.wf, f.conv
	_ = eng
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{
			{Type: "text", Text: "Building it."},
			call("c1", "get_node_type", map[string]any{"type": "core.set"}),
		}},
		{Role: "assistant", Parts: []llm.Part{
			call("c2", "apply_patch", map[string]any{"summary": "Manual trigger and a field", "operations": []any{
				map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Start"},
				map[string]any{"op": "add_node", "id": "set", "type": "core.set", "name": "Greeting",
					"params": map[string]any{"fields": []any{map[string]any{"name": "msg", "value": "hi {{ 1 + 1 }}"}}}},
				map[string]any{"op": "connect", "source": "start", "target": "set"},
			}}),
			call("c3", "set_workflow_info", map[string]any{"name": "Greeter", "renameAsked": true}),
		}},
		{Role: "assistant", Parts: []llm.Part{call("c4", "run_workflow", map[string]any{})}},
		{Role: "assistant", Parts: []llm.Part{call("c5", "apply_patch", map[string]any{"summary": "bad", "operations": []any{
			map[string]any{"op": "add_node", "type": "does.not.exist"},
		}})}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "It works: msg is hi 2."}}},
	}}

	events, unsub := bus.Subscribe(eventbus.WorkflowTopic(wf.ID))
	defer unsub()
	ag := agent.New(st, eng, model, bus, log)
	if _, err := ag.Send(*u, *wf, conv, "make a greeter", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(10 * time.Second)
	updated := false
wait:
	for {
		select {
		case ev := <-events:
			switch ev.Type {
			case "workflow.updated":
				updated = true
			case "agent.finished":
				if e, _ := ev.Data.(map[string]any)["error"]; e != nil {
					t.Fatalf("agent failed: %v", e)
				}
				break wait
			}
		case <-deadline:
			t.Fatal("agent did not finish")
		}
	}
	if !updated {
		t.Error("no workflow.updated event")
	}

	got, _ := st.Workflow(ctx, ws.ID, wf.ID)
	if got.Name != "Greeter" || len(got.Graph.Nodes) != 2 || len(got.Graph.Edges) != 1 {
		t.Fatalf("workflow not built as asked: name=%q nodes=%d edges=%d", got.Name, len(got.Graph.Nodes), len(got.Graph.Edges))
	}

	// Inspect what the model was told after each tool call.
	results := map[string]llm.Part{}
	for _, req := range model.seen {
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if p.Type == "tool_result" {
					results[p.ID] = p
				}
			}
		}
	}
	if r := results["c4"]; r.IsError || !json.Valid([]byte(r.Content)) {
		t.Fatalf("run_workflow result: %+v", r)
	} else {
		var out struct {
			Status string `json:"status"`
			Nodes  []struct {
				Node   string `json:"node"`
				Sample string `json:"sample"`
			} `json:"nodes"`
		}
		_ = json.Unmarshal([]byte(r.Content), &out)
		if out.Status != "success" {
			t.Fatalf("test run status %q: %s", out.Status, r.Content)
		}
	}
	if !results["c5"].IsError {
		t.Error("unknown node type was accepted")
	}
	// The per-turn context is hidden from the UI but sent to the model.
	first := model.seen[0].Messages[0]
	if len(first.Parts) < 2 || !first.Parts[1].Hidden {
		t.Errorf("hidden context note missing: %+v", first.Parts)
	}
	for i := 0; ag.Busy(conv.ID); i++ {
		if i > 100 {
			t.Fatal("agent still busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// router answers as the assistant or as a subagent, by system prompt.
type router struct {
	scripted
	mu   sync.Mutex
	reqs map[string][]llm.Request
}

func (r *router) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return r, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}

func (r *router) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	who := "main"
	switch {
	case strings.Contains(req.System, "research subagent"):
		who = "researcher"
	case strings.Contains(req.System, "review subagent"):
		who = "reviewer"
	}
	r.mu.Lock()
	r.reqs[who] = append(r.reqs[who], req)
	n := len(r.reqs[who])
	r.mu.Unlock()
	reply := func(parts ...llm.Part) (*llm.Response, error) {
		stop := "end_turn"
		for _, p := range parts {
			if p.Type == "tool_call" {
				stop = "tool_use"
			}
		}
		return &llm.Response{Message: llm.Message{Role: "assistant", Parts: parts}, StopReason: stop}, nil
	}
	switch who {
	case "researcher":
		if n == 1 {
			return reply(call("r1", "get_workflow", map[string]any{}))
		}
		return reply(llm.Part{Type: "text", Text: "Use GET /repos/{owner}/{repo}; no auth needed."})
	case "reviewer":
		return reply(llm.Part{Type: "text", Text: "Nothing serious."})
	}
	if n == 1 {
		return reply(
			call("d1", "delegate_task", map[string]any{"role": "researcher", "title": "API do GitHub", "task": "How to read a repo?"}),
			call("d2", "delegate_task", map[string]any{"role": "reviewer", "title": "Revisão", "task": "Review it"}),
		)
	}
	return reply(llm.Part{Type: "text", Text: "Done."})
}

func TestSubagentsRunInParallelWithTheirOwnTools(t *testing.T) {
	f := setup(t)
	model := &router{reqs: map[string][]llm.Request{}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "build it", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}
	subEvents := 0
	deadline := time.After(10 * time.Second)
wait:
	for {
		select {
		case ev := <-events:
			switch ev.Type {
			case "agent.subagent":
				subEvents++
			case "agent.finished":
				if e := ev.Data.(map[string]any)["error"]; e != nil {
					t.Fatalf("agent failed: %v", e)
				}
				break wait
			}
		case <-deadline:
			t.Fatal("agent did not finish")
		}
	}
	if subEvents < 4 {
		t.Errorf("expected subagent progress events, got %d", subEvents)
	}
	// Subagents only see their role's tools and never delegate_task.
	for _, tl := range model.reqs["researcher"][0].Tools {
		if tl.Name == "apply_patch" || tl.Name == "delegate_task" {
			t.Errorf("researcher was given %s", tl.Name)
		}
	}
	// The assistant receives each report, and the stored result keeps the record.
	last := model.reqs["main"][len(model.reqs["main"])-1]
	results := map[string]llm.Part{}
	for _, m := range last.Messages {
		for _, p := range m.Parts {
			if p.Type == "tool_result" {
				results[p.ID] = p
			}
		}
	}
	if r := results["d1"]; r.IsError || !strings.Contains(r.Content, "GET /repos") || len(r.Meta) == 0 {
		t.Fatalf("researcher result: %+v", r)
	}
	if r := results["d2"]; r.IsError || !strings.Contains(r.Content, "Nothing serious") {
		t.Fatalf("reviewer result: %+v", r)
	}
	var meta struct {
		Steps []map[string]any `json:"steps"`
	}
	_ = json.Unmarshal(results["d1"].Meta, &meta)
	if len(meta.Steps) != 1 || meta.Steps[0]["name"] != "get_workflow" {
		t.Errorf("researcher steps: %+v", meta.Steps)
	}
	for i := 0; ag.Busy(f.conv.ID); i++ {
		if i > 100 {
			t.Fatal("agent still busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
