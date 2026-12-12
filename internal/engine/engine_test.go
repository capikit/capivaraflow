package engine_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"llmflow/internal/crypto"
	"llmflow/internal/domain"
	"llmflow/internal/engine"
	"llmflow/internal/eventbus"
	"llmflow/internal/nodes"
	"llmflow/internal/nodes/core"
	"llmflow/internal/script"
	"llmflow/internal/store"
)

func setup(t *testing.T) (*engine.Engine, *store.Store) {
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
	vault, err := crypto.NewVault("", filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	eng := engine.New(reg, script.New(time.Second), st, eventbus.New(), vault, nil, engine.Options{Workers: 2},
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
