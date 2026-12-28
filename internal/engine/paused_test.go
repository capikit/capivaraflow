package engine_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/script"
)

// A paused engine leaves a run that waited its turn at the last stop where it
// is, and runs what is started now. The next one that is not paused takes it.
func TestPausedLeavesTheQueue(t *testing.T) {
	first, st := setup(t)
	g := graph(t, []domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}})
	ctx := t.Context()
	first.Drain()
	waiting := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeSchedule, Graph: g}
	if err := first.Submit(ctx, waiting); err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	open := func(paused bool) *engine.Engine {
		eng := engine.New(reg, script.New(time.Second), st, eventbus.New(), crypto.TestVault(), nil,
			engine.Options{Workers: 1, Paused: paused}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		ectx, cancel := context.WithCancel(context.Background())
		t.Cleanup(func() { cancel(); eng.Stop() })
		eng.Start(ectx)
		return eng
	}
	status := func(id string) domain.ExecStatus {
		e, err := st.Execution(ctx, "", id)
		if err != nil {
			t.Fatal(err)
		}
		return e.Status
	}
	finished := func(id string) {
		t.Helper()
		for i := 0; status(id) != domain.StatusSuccess; i++ {
			if i > 400 {
				t.Fatalf("%s stayed %s", id, status(id))
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	now := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := open(true).Submit(ctx, now); err != nil {
		t.Fatal(err)
	}
	finished(now.ID)
	if got := status(waiting.ID); got != domain.StatusQueued {
		t.Fatalf("a paused engine took the run that waited: %s", got)
	}
	open(false)
	finished(waiting.ID)
}
