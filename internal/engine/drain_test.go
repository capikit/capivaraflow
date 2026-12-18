package engine_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
)

// A draining engine finishes what runs, starts nothing new and keeps what
// arrives queued for the next start.
func TestDrain(t *testing.T) {
	eng, st := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Slow", Params: map[string]any{
			"code": "const t = Date.now(); while (Date.now() - t < 500) {} return [{json:{done:true}}]"}},
		{Op: "connect", Source: "t", Target: "c"},
	})
	ctx := context.Background()
	slow := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(ctx, slow); err != nil {
		t.Fatal(err)
	}
	for i := 0; eng.Busy() == 0; i++ {
		if i > 200 {
			t.Fatal("the execution never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	eng.Drain()
	if err := eng.SubmitNow(ctx, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("a run someone waits for was taken while draining: %v", err)
	}
	later := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeSchedule, Graph: g}
	if err := eng.Submit(ctx, later); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if n := eng.WaitIdle(wctx); n != 0 {
		t.Fatalf("%d executions still running", n)
	}
	got, err := st.Execution(ctx, "", slow.ID)
	if err != nil || got.Status != domain.StatusSuccess {
		t.Fatalf("the running execution did not finish: %v %v %s", got.Status, err, got.Error)
	}
	time.Sleep(100 * time.Millisecond)
	if got, _ := st.Execution(ctx, "", later.ID); got.Status != domain.StatusQueued {
		t.Fatalf("an execution started while draining: %s", got.Status)
	}
	ids, _ := st.QueuedExecutionIDs(ctx)
	if len(ids) != 1 || ids[0] != later.ID {
		t.Fatalf("queued for the next start: %v", ids)
	}
}

// The wait before a restart can be cut short, and says until when it lasts.
func TestStopWaiting(t *testing.T) {
	e := &engine.Engine{}
	if e.StopWaiting() {
		t.Fatal("a wait was cut on an engine that is not draining")
	}
	select {
	case <-e.WaitStopped():
		t.Fatal("stopped before anyone asked")
	default:
	}
	until := time.Now().Add(time.Minute)
	e.Drain()
	e.WaitUntil(until)
	if !e.WaitingUntil().Equal(until) {
		t.Errorf("until = %v", e.WaitingUntil())
	}
	if !e.StopWaiting() || !e.StopWaiting() {
		t.Fatal("asking to stop waiting, once or twice, was refused")
	}
	select {
	case <-e.WaitStopped():
	default:
		t.Fatal("the wait was not cut")
	}
}
