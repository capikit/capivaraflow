package store

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

func TestPausedSteps(t *testing.T) { pausedSteps(t, newStore(t)) }

// The same on another database, named as in TestMigrationLockElsewhere.
func TestPausedStepsElsewhere(t *testing.T) {
	driver, dsn := os.Getenv("CAPIVARAFLOW_TEST_DB_DRIVER"), os.Getenv("CAPIVARAFLOW_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("no database named in CAPIVARAFLOW_TEST_DB_DSN")
	}
	st, err := Open(driver, dsn)
	must(t, err)
	defer st.Close()
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	pausedSteps(t, st)
}

// What a paused run remembers is written and replaced together, and goes
// with its workflow.
func pausedSteps(t *testing.T, st *Store) {
	ctx := context.Background()
	_, ws := seed(t, st)
	wf := &domain.Workflow{WorkspaceID: ws.ID, Name: "Ask"}
	must(t, st.CreateWorkflow(ctx, wf))
	run := &domain.Execution{WorkspaceID: ws.ID, WorkflowID: wf.ID, Mode: domain.ModeManual}
	must(t, st.CreateExecution(ctx, run))

	// More than one statement takes.
	long := json.RawMessage(`"` + strings.Repeat("a", pausedBatch/2) + `"`)
	put := []domain.PausedStep{{ID: "1", Path: "a", Data: long}, {ID: "2", Path: "b", Data: long}, {ID: "3", Path: "c", Data: json.RawMessage(`{"n":1}`)}}
	must(t, st.SavePausedSteps(ctx, run.ID, put, nil))
	must(t, st.SavePausedSteps(ctx, "other", []domain.PausedStep{{ID: "9", Path: "a", Data: json.RawMessage(`{}`)}}, nil))
	must(t, st.SavePausedSteps(ctx, run.ID, []domain.PausedStep{{ID: "4", Path: "c", Data: json.RawMessage(`{"n":2}`)}}, []string{"2", "3", "9"}))
	got, err := st.PausedSteps(ctx, run.ID)
	must(t, err)
	data := map[string]string{}
	for _, s := range got {
		data[s.Path] = string(s.Data)
	}
	if len(got) != 2 || data["a"] != string(long) || strings.ReplaceAll(data["c"], " ", "") != `{"n":2}` {
		t.Errorf("%d steps, c = %s", len(got), data["c"])
	}
	// All or nothing: a row that is there already.
	if err := st.SavePausedSteps(ctx, run.ID, []domain.PausedStep{{ID: "4", Path: "c", Data: json.RawMessage(`{}`)}}, []string{"1"}); err == nil {
		t.Error("the same row was written twice")
	}
	if got, _ := st.PausedSteps(ctx, run.ID); len(got) != 2 {
		t.Errorf("%d steps after a write that failed", len(got))
	}
	ids, err := st.PausedExecutionIDs(ctx)
	must(t, err)
	if len(ids) != 2 {
		t.Errorf("runs: %v", ids)
	}
	must(t, st.DropPausedSteps(ctx, "other"))
	must(t, st.DeleteWorkflow(ctx, ws.ID, wf.ID))
	if ids, _ := st.PausedExecutionIDs(ctx); len(ids) != 0 {
		t.Errorf("runs of a deleted workflow: %v", ids)
	}
}

// Old runs are cleaned up once they ended; one that still waits stays, with
// what the server needs to go on with it.
func TestRunsThatDidNotEndAreKept(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	_, ws := seed(t, st)
	add := func(status domain.ExecStatus) string {
		ex := &domain.Execution{WorkspaceID: ws.ID, WorkflowID: "wf", Mode: domain.ModeManual, Status: status}
		must(t, st.CreateExecution(ctx, ex))
		must(t, st.SaveNodeRuns(ctx, []domain.NodeRun{{ExecutionID: ex.ID, NodeID: "a", NodeName: "A", Status: domain.StatusSuccess, StartedAt: time.Now()}}))
		return ex.ID
	}
	ended, waiting, cut := add(domain.StatusRunning), add(domain.StatusWaiting), add(domain.StatusRunning)
	must(t, st.FinishExecution(ctx, ended, domain.StatusSuccess, "", time.Now()))
	if n, err := st.FailInterruptedExecutions(ctx, []string{waiting}); err != nil || n != 1 {
		t.Fatalf("%d runs interrupted, %v", n, err)
	}
	if ex, _ := st.Execution(ctx, "", cut); ex.Status != domain.StatusError {
		t.Errorf("a run that was cut is %s", ex.Status)
	}
	must(t, st.PurgeExecutions(ctx, time.Now().Add(time.Hour)))
	for _, id := range []string{ended, cut} {
		if _, err := st.Execution(ctx, "", id); err == nil {
			t.Error("a run that ended was not cleaned up")
		}
	}
	if ex, err := st.Execution(ctx, "", waiting); err != nil || ex.Status != domain.StatusWaiting || len(ex.NodeRuns) != 1 {
		t.Errorf("the run that waits is gone: %v, %s", err, ex.Status)
	}
	must(t, st.DeleteNodeRuns(ctx, waiting))
	if ex, _ := st.Execution(ctx, "", waiting); len(ex.NodeRuns) != 0 {
		t.Errorf("%d steps left", len(ex.NodeRuns))
	}
}
