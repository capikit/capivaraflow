package engine_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

func TestCallWorkflow(t *testing.T) {
	eng, st := setup(t)
	ctx := context.Background()
	callee := domain.Graph{}
	callee, _, err := domain.ApplyPatch(callee, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"},
		{Op: "add_node", ID: "d", Type: "core.code", Name: "Double", Params: map[string]any{
			"code": "return items.map(i => ({json: {n: i.json.n * 2}}))"}},
		{Op: "connect", Source: "t", Target: "d"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cw := &domain.Workflow{WorkspaceID: "ws", Name: "Double", Graph: callee}
	if err := st.CreateWorkflow(ctx, cw); err != nil {
		t.Fatal(err)
	}
	caller := domain.Graph{}
	caller, _, err = domain.ApplyPatch(caller, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Numbers", Params: map[string]any{
			"code": "return [{json:{n:1}},{json:{n:5}}]"}},
		{Op: "add_node", ID: "call", Type: "flow.call", Name: "Call", Params: map[string]any{"workflowId": cw.ID}},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "call"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "caller", Mode: domain.ModeManual, Graph: caller}
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	done, err := eng.Wait(wctx, "ws", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", done.Status, done.Error)
	}
	var out []domain.Item
	for _, r := range done.NodeRuns {
		if r.NodeID == "call" {
			out = r.Output["main"]
		}
	}
	if len(out) != 2 || out[0]["n"] != int64(2) && out[0]["n"] != float64(2) {
		t.Fatalf("unexpected output %v", out)
	}

	// A draft caller may call a draft callee; a published caller may not.
	pub := "v1"
	ex2 := &domain.Execution{WorkspaceID: "ws", WorkflowID: "caller", VersionID: &pub, Mode: domain.ModeManual, Graph: caller}
	if err := eng.Submit(ctx, ex2); err != nil {
		t.Fatal(err)
	}
	done2, err := eng.Wait(wctx, "ws", ex2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done2.Status != domain.StatusError {
		t.Fatalf("published caller of an unpublished callee should fail, got %s", done2.Status)
	}
}

func TestCallWorkflowDepthLimit(t *testing.T) {
	eng, st := setup(t)
	ctx := context.Background()
	w := &domain.Workflow{WorkspaceID: "ws", Name: "Recursive"}
	if err := st.CreateWorkflow(ctx, w); err != nil {
		t.Fatal(err)
	}
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"},
		{Op: "add_node", ID: "c", Type: "flow.call", Name: "Again", Params: map[string]any{"workflowId": w.ID}},
		{Op: "connect", Source: "t", Target: "c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveWorkflowGraph(ctx, w.ID, 0, g); err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: w.ID, Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	done, err := eng.Wait(wctx, "ws", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != domain.StatusError || !strings.Contains(done.Error, "levels deep") {
		t.Fatalf("want the depth limit error, got %s: %s", done.Status, done.Error)
	}
}
