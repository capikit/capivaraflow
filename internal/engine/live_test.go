package engine_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
)

// untilItRests submits a run and waits for its end or its pause.
func untilItRests(t *testing.T, eng *engine.Engine, ex *domain.Execution, soon time.Duration) (domain.Execution, []engine.Wait) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	res, waits, err := eng.WaitOrPause(ctx, "", ex.ID, soon)
	if err != nil {
		t.Fatal(err)
	}
	return res, waits
}

// steps are "name status" of a run's steps, in order.
func steps(ex domain.Execution) string {
	var out []string
	for _, r := range ex.NodeRuns {
		out = append(out, r.NodeName+" "+string(r.Status))
	}
	return strings.Join(out, ", ")
}

// One branch waits for a person while the other works: the run rests only
// when the second is done, and shows what it did although nothing is stored
// yet.
func TestAPausedRunShowsWhatItDid(t *testing.T) {
	eng, st := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Short wait", Params: map[string]any{"amount": 0.6}},
		{Op: "add_node", ID: "s", Type: "core.set", Name: "Work", Params: map[string]any{"fields": map[string]any{"done": "yes"}}},
		{Op: "add_node", ID: "after", Type: "core.noop", Name: "After"},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "t", Target: "w"},
		{Op: "connect", Source: "w", Target: "s"},
		{Op: "connect", Source: "a", SourcePort: "approved", Target: "after"},
	})
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	res, waits := untilItRests(t, eng, ex, 5*time.Second)
	if len(waits) != 1 || waits[0].NodeName != "Approve" || waits[0].Kind != "approval" {
		t.Fatalf("waits: %+v", waits)
	}
	got := strings.Split(steps(res), ", ")
	sort.Strings(got)
	if strings.Join(got, ", ") != "Approve waiting, Short wait success, Start success, Work success" || res.NodeRuns[0].NodeName != "Start" {
		t.Fatalf("steps while it waits: %s", steps(res))
	}
	if out := runsOf(res, "s")[0].Output["main"]; len(out) != 1 || out[0]["done"] != "yes" {
		t.Fatalf("what a step gave: %v", out)
	}
	if stored, _ := st.Execution(context.Background(), "ws", ex.ID); len(stored.NodeRuns) != 0 {
		t.Fatal("the stored run has its steps already: this test proves nothing")
	}
	if _, err := eng.Resume(waits[0].ID, map[string]any{"decision": "approved"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	end, waits, err := eng.WaitOrPause(ctx, "", ex.ID, 0)
	if err != nil || len(waits) != 0 || end.Status != domain.StatusSuccess {
		t.Fatalf("after the answer: %s %v %v", end.Status, waits, err)
	}
	if again, err := eng.Execution(ctx, "ws", ex.ID); err != nil || len(again.NodeRuns) != 5 {
		t.Fatalf("the ended run: %s %v", steps(again), err)
	}
	if _, _, err := eng.WaitOrPause(ctx, "", ex.ID, 0); err != nil {
		t.Fatalf("a run that ended before: %v", err)
	}
}

// A pause inside a loop, or in a workflow the run calls, is a pause of the
// run; and answers given beforehand reach both.
func TestPausesInsideLoopsAndCalledWorkflows(t *testing.T) {
	eng, st := setup(t)
	ctx := context.Background()
	callee := &domain.Workflow{WorkspaceID: "ws", Name: "Ask", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Boss", Params: map[string]any{"message": "ok?"}},
		{Op: "connect", Source: "t", Target: "a"},
	})}
	if err := st.CreateWorkflow(ctx, callee); err != nil {
		t.Fatal(err)
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Two", Params: map[string]any{"code": "return [{json:{n:1}},{json:{n:2}}]"}},
		{Op: "add_node", ID: "loop", Type: "core.loop", Name: "Each", Params: map[string]any{"batchSize": 1}},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Call", Params: map[string]any{"mode": "webhook"}},
		{Op: "add_node", ID: "call", Type: "flow.call", Name: "Ask the boss", Params: map[string]any{"workflowId": callee.ID}},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "loop"},
		{Op: "connect", Source: "loop", SourcePort: "batch", Target: "w"},
		{Op: "connect", Source: "loop", SourcePort: "done", Target: "call"},
	})
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	res, waits := untilItRests(t, eng, ex, 0)
	if len(waits) != 1 || waits[0].NodeName != "Call" || !strings.HasSuffix(steps(res), "Each running, Call waiting") {
		t.Fatalf("in the loop: %+v, %s", waits, steps(res))
	}
	for i := 0; i < 2; i++ {
		if _, err := eng.Resume(waits[0].ID, map[string]any{}); err != nil {
			t.Fatal(err)
		}
		var err error
		if res, waits, err = eng.WaitOrPause(ctx, "", ex.ID, 0); err != nil || len(waits) != 1 {
			t.Fatalf("round %d: %+v %v", i, waits, err)
		}
	}
	if waits[0].NodeName != "Boss" || waits[0].ExecutionID == ex.ID || !strings.HasSuffix(steps(res), "Ask the boss running") {
		t.Fatalf("in the called workflow: %+v, %s", waits, steps(res))
	}
	if !eng.Cancel(ex.ID) {
		t.Fatal("not stopped")
	}

	again := &domain.Execution{ID: domain.NewID(), WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	eng.Decide(again.ID, map[string]engine.Decision{"w": {Data: map[string]any{"body": "hi"}}, "Boss": {Data: map[string]any{"decision": "rejected"}}})
	res, waits = untilItRests(t, eng, again, 0)
	if len(waits) != 0 || res.Status != domain.StatusSuccess || len(runsOf(res, "w")) != 2 {
		t.Fatalf("answered beforehand: %s %+v, %s", res.Status, waits, steps(res))
	}
	if got := runsOf(res, "w")[0]; got.Output["main"][0]["resume"].(map[string]any)["body"] != "hi" || len(got.Logs) != 2 || !strings.Contains(got.Logs[1].Message, "the answer came with the run") {
		t.Fatalf("the call's data: %v %v", got.Output, got.Logs)
	}
}

func TestAPauseThatNobodyAnsweredInTime(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "late", Type: "core.noop", Name: "Late"},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", SourcePort: "timeout", Target: "late"},
	})
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	eng.Decide(ex.ID, map[string]engine.Decision{"Approve": {TimedOut: true}})
	if res, waits := untilItRests(t, eng, ex, 0); len(waits) != 0 || steps(res) != "Start success, Approve success, Late success" {
		t.Fatalf("%+v, %s", waits, steps(res))
	}
}

// A check run changes nothing, and goes the way it is told to: each way a
// decision can go is looked at before anything is sent to anybody.
func TestACheckRunTakesTheAnswersGivenWithIt(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "yes", Type: "core.noop", Name: "Pay"},
		{Op: "add_node", ID: "no", Type: "core.noop", Name: "Refuse"},
		{Op: "add_node", ID: "late", Type: "core.noop", Name: "Remind"},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", SourcePort: "approved", Target: "yes"},
		{Op: "connect", Source: "a", SourcePort: "rejected", Target: "no"},
		{Op: "connect", Source: "a", SourcePort: "timeout", Target: "late"},
	})
	for want, answers := range map[string]map[string]engine.Decision{
		"Pay":    nil, // the way that covers most
		"Refuse": {"Approve": {Data: map[string]any{"decision": "rejected"}}},
		"Remind": {"Approve": {TimedOut: true}},
	} {
		ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g, Check: true}
		if answers != nil {
			eng.Decide(ex.ID, answers)
		}
		res, waits := untilItRests(t, eng, ex, 0)
		if len(waits) != 0 || res.Status != domain.StatusSuccess {
			t.Fatalf("%s: %s, %+v", want, res.Status, waits)
		}
		for _, id := range []string{"yes", "no", "late"} {
			runs := runsOf(res, id)
			ran := len(runs) == 1 && runs[0].Status == domain.StatusSuccess
			if name := g.Node(id).Name; ran != (name == want) {
				t.Errorf("answered %v: %s ran: %v (%s)", answers, name, ran, steps(res))
			}
		}
	}
}
