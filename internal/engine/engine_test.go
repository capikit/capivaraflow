package engine_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
)

func setup(t *testing.T) (*engine.Engine, *store.Store) {
	t.Helper()
	return setupWorkers(t, 2)
}

func setupWorkers(t *testing.T, workers int) (*engine.Engine, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("sqlite", "file:"+filepath.Join(dir, "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	vault := crypto.TestVault()
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	eng := engine.New(reg, script.New(time.Second), st, eventbus.New(), vault, nil, engine.Options{Workers: workers},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); eng.Stop() })
	eng.Start(ctx)
	return eng, st
}

func TestBranchingWorkflow(t *testing.T) {
	eng, _ := setup(t)
	g := domain.Graph{}
	g, _, err := domain.ApplyPatch(g, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Orders", Params: map[string]any{
			"code": "return [{json:{id:1,total:100}},{json:{id:2,total:900}},{json:{id:3,total:600}}]"}},
		{Op: "add_node", ID: "if", Type: "core.if", Name: "Big?", Params: map[string]any{"condition": "{{ $json.total > 500 }}"}},
		{Op: "add_node", ID: "vip", Type: "core.set", Name: "VIP", Params: map[string]any{
			"fields": []any{map[string]any{"name": "label", "value": "VIP #{{ $json.id }}"}}}},
		{Op: "add_node", ID: "agg", Type: "core.aggregate", Name: "All VIP"},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "if"},
		{Op: "connect", Source: "if", SourcePort: "true", Target: "vip"},
		{Op: "connect", Source: "vip", Target: "agg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	var agg domain.NodeRun
	for _, r := range res.NodeRuns {
		if r.NodeID == "agg" {
			agg = r
		}
	}
	items := agg.Output["main"]
	if len(items) != 1 || items[0]["count"].(float64) != 2 {
		t.Fatalf("unexpected aggregate output: %#v", items)
	}
	list := items[0]["items"].([]any)
	if list[0].(map[string]any)["label"] != "VIP #2" {
		t.Fatalf("unexpected label: %#v", list[0])
	}
}

// A key/value parameter saved as an object ({label: ...}) instead of the
// list of {name, value} pairs is read as that list.
func TestKeyValueParamSavedAsAnObject(t *testing.T) {
	eng, _ := setup(t)
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "s", Type: "core.set", Name: "Label", Params: map[string]any{
			"fields": map[string]any{"label": "VIP #{{ 1 + 1 }}", "day": "Dec 15"}}},
		{Op: "connect", Source: "t", Target: "s"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil || res.Status != domain.StatusSuccess {
		t.Fatalf("%v %+v", err, res)
	}
	for _, r := range res.NodeRuns {
		if r.NodeID == "s" {
			it := r.Output["main"][0]
			if it["label"] != "VIP #2" || it["day"] != "Dec 15" {
				t.Fatalf("fields not set: %#v", it)
			}
			return
		}
	}
	t.Fatal("the step did not run")
}

func TestFailingNode(t *testing.T) {
	eng, _ := setup(t)
	g, _, _ := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual"},
		{Op: "add_node", ID: "c", Type: "core.code", Params: map[string]any{"code": "throw new Error('boom')"}},
		{Op: "connect", Source: "t", Target: "c"},
	})
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	_ = eng.Submit(context.Background(), ex)
	res, _ := eng.Wait(context.Background(), "", ex.ID)
	if res.Status != domain.StatusError || res.Error == "" {
		t.Fatalf("expected error, got %s %q", res.Status, res.Error)
	}
}

// testNode is a step type made for a test.
type testNode struct {
	d    nodes.Descriptor
	exec func(c nodes.Context) (nodes.Result, error)
}

func (n testNode) Descriptor() nodes.Descriptor                  { return n.d }
func (n testNode) Execute(c nodes.Context) (nodes.Result, error) { return n.exec(c) }

func TestCheckRunChangesNothing(t *testing.T) {
	eng, _ := setup(t)
	var wrote, applied atomic.Int32
	eng.Registry().Register(
		// Changes things and cannot say what beforehand: skipped.
		testNode{nodes.Descriptor{Type: "test.write", Risk: nodes.RiskWrite, Inputs: []string{"main"}, Outputs: []string{"main"}},
			func(c nodes.Context) (nodes.Result, error) {
				wrote.Add(1)
				return nodes.Main([]domain.Item{{"wrote": true}}), nil
			}},
		// Honours check runs: says what it would do.
		testNode{nodes.Descriptor{Type: "test.ensure", Risk: nodes.RiskWrite, Check: true, Inputs: []string{"main"}, Outputs: []string{"main"}},
			func(c nodes.Context) (nodes.Result, error) {
				if !c.Check() {
					applied.Add(1)
				}
				return nodes.Main([]domain.Item{
					{"name": "web", "changed": true, "action": "created"},
					{"name": "db", "changed": false, "action": "unchanged"}}), nil
			}},
	)
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "s", Type: "core.set", Name: "Read", Params: map[string]any{
			"fields": []any{map[string]any{"name": "host", "value": "a"}}}},
		{Op: "add_node", ID: "w", Type: "test.write", Name: "Write"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "e", Type: "test.ensure", Name: "Ensure"},
		{Op: "connect", Source: "t", Target: "s"},
		{Op: "connect", Source: "s", Target: "w"},
		{Op: "connect", Source: "w", Target: "a"},
		{Op: "connect", Source: "a", SourcePort: "approved", Target: "e"},
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(check bool) domain.Execution {
		ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g, Check: check}
		if err := eng.Submit(context.Background(), ex); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := eng.Wait(ctx, "ws", ex.ID)
		if err != nil {
			t.Fatal(err) // a real run would stay at the approval; a check run does not wait
		}
		return res
	}
	res := run(true)
	if res.Status != domain.StatusSuccess || !res.Check {
		t.Fatalf("check run: %s %s", res.Status, res.Error)
	}
	if wrote.Load() != 0 || applied.Load() != 0 {
		t.Fatalf("a check run changed things: wrote %d, applied %d", wrote.Load(), applied.Load())
	}
	byName := map[string]domain.PlanStep{}
	for _, st := range res.Plan {
		byName[st.NodeName] = st
	}
	if len(res.Plan) != 2 || byName["Write"].Status != "skipped" {
		for _, nr := range res.NodeRuns {
			t.Logf("%s %s check=%q err=%s", nr.NodeName, nr.Status, nr.Check, nr.Error)
		}
		t.Fatalf("plan: %+v", res.Plan)
	}
	en := byName["Ensure"]
	if en.Status != "change" || len(en.Changes) != 1 || en.Changes[0].Action != "created" || en.Changes[0].Target != "web" || en.Unchanged != 1 {
		t.Errorf("Ensure: %+v", en)
	}
	// The skipped step passed its input on, so the steps after it were checked.
	for _, nr := range res.NodeRuns {
		if nr.NodeName == "Write" && (nr.Check != domain.CheckSkipped || len(nr.Output["main"]) != 1 || nr.Output["main"][0]["host"] != "a") {
			t.Errorf("Write: %+v", nr)
		}
	}
}

func TestCodeAllModeFirstItem(t *testing.T) {
	eng, _ := setup(t)
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.code", Name: "Rows", Params: map[string]any{
			"code": "return [{json:{rows:[{id:7}]}},{json:{rows:[]}}]"}},
		{Op: "add_node", ID: "b", Type: "core.code", Name: "First", Params: map[string]any{
			"code": "return [{json:{id:$json.rows[0].id, n:items.length}}]"}},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", Target: "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil || res.Status != domain.StatusSuccess {
		t.Fatalf("%v %+v", err, res)
	}
	for _, r := range res.NodeRuns {
		if r.NodeID == "b" {
			out := r.Output["main"]
			if len(out) != 1 || out[0]["id"] != float64(7) || out[0]["n"] != float64(2) {
				t.Fatalf("%#v", out)
			}
		}
	}
}

// A workflow saved with a step type taken out of capivaraflow still runs up
// to that step, which fails with a clear message instead of crashing.
func TestRetiredStepFailsClearly(t *testing.T) {
	eng, _ := setup(t)
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "v", Type: "media.video", Name: "Video", Params: map[string]any{"volume": "media"}},
		{Op: "connect", Source: "t", Target: "v"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	const want = "step type media.video is no longer part of capivaraflow"
	if res.Status != domain.StatusError || !strings.Contains(res.Error, want) {
		t.Fatalf("status %s: %q", res.Status, res.Error)
	}
	for _, r := range res.NodeRuns {
		if r.NodeID == "v" {
			if r.Status != domain.StatusError || !strings.Contains(r.Error, want) {
				t.Fatalf("step run %s: %q", r.Status, r.Error)
			}
			return
		}
	}
	t.Fatal("the retired step has no run")
}
