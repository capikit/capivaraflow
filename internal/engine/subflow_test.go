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

// A run an app started is one like the others: it can be stopped, and one
// that fails tells the workflow's error workflow.
func TestRunFromApp(t *testing.T) {
	eng, st := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	publish := func(name string, step domain.PatchOp) *domain.Workflow {
		t.Helper()
		wf := &domain.Workflow{WorkspaceID: "ws", Name: name, Graph: graph(t, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"}, step, {Op: "connect", Source: "t", Target: step.ID}})}
		if err := st.CreateWorkflow(ctx, wf); err != nil {
			t.Fatal(err)
		}
		if _, err := st.PublishWorkflow(ctx, *wf, "", ""); err != nil {
			t.Fatal(err)
		}
		return wf
	}
	if _, err := eng.RunFromApp(ctx, "ws", "none", "", domain.Item{}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a workflow that is not there: %v", err)
	}
	draft := &domain.Workflow{WorkspaceID: "ws", Name: "Draft"}
	if err := st.CreateWorkflow(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunFromApp(ctx, "ws", draft.ID, "", domain.Item{}); err == nil || !strings.Contains(err.Error(), "not published") {
		t.Errorf("a draft: %v", err)
	}

	slow := publish("Slow", domain.PatchOp{Op: "add_node", ID: "w", Type: "core.wait", Name: "Wait", Params: map[string]any{"amount": 50, "unit": "seconds"}})
	short, end := context.WithTimeout(ctx, 200*time.Millisecond)
	defer end()
	run, err := eng.RunFromApp(short, "ws", slow.ID, "", domain.Item{"name": "Ana"})
	if err != nil || run.Ended || run.ExecutionID == "" {
		t.Fatalf("longer than the person waits: %+v %v", run, err)
	}
	if !eng.Cancel(run.ExecutionID) {
		t.Fatal("the run ended with the person's wait")
	}
	if res, err := eng.Wait(ctx, "ws", run.ExecutionID); err != nil || res.Status != domain.StatusCanceled {
		t.Errorf("stopped: %s %v", res.Status, err)
	}

	wrong := publish("Wrong", domain.PatchOp{Op: "add_node", ID: "s", Type: "core.stop", Name: "Stop", Params: map[string]any{"message": "no paper"}})
	if run, err := eng.RunFromApp(ctx, "ws", wrong.ID, "", domain.Item{}); err == nil || !strings.Contains(err.Error(), "no paper") || run.Ended {
		t.Errorf("one that fails: %+v %v", run, err)
	}

	// While the server stops, what is sent is kept for when it is back.
	eng.Drain()
	run, err = eng.RunFromApp(ctx, "ws", wrong.ID, "", domain.Item{"name": "Bruno"})
	if err != nil || run.Ended {
		t.Fatalf("while the server stops: %+v %v", run, err)
	}
	if ex, err := st.Execution(ctx, "ws", run.ExecutionID); err != nil || ex.Status != domain.StatusQueued || ex.TriggerData["name"] != "Bruno" {
		t.Errorf("kept: %+v %v", ex, err)
	}
}
