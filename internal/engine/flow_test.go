package engine_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/store"
)

func run(t *testing.T, eng *engine.Engine, ex *domain.Execution) domain.Execution {
	t.Helper()
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func graph(t *testing.T, ops []domain.PatchOp) domain.Graph {
	t.Helper()
	g, _, err := domain.ApplyPatch(domain.Graph{}, ops)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func runsOf(ex domain.Execution, nodeID string) []domain.NodeRun {
	var out []domain.NodeRun
	for _, r := range ex.NodeRuns {
		if r.NodeID == nodeID {
			out = append(out, r)
		}
	}
	return out
}

func TestLoopInBatches(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Numbers", Params: map[string]any{
			"code": "return [1,2,3,4,5].map(n => ({json:{n}}))"}},
		{Op: "add_node", ID: "loop", Type: "core.loop", Name: "Loop", Params: map[string]any{"batchSize": 2}},
		{Op: "add_node", ID: "body", Type: "core.code", Name: "Body", Params: map[string]any{
			"code": "return items.map(i => ({json:{n: i.json.n * 10, size: items.length}}))"}},
		{Op: "add_node", ID: "after", Type: "core.aggregate", Name: "After"},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "loop"},
		{Op: "connect", Source: "loop", SourcePort: "batch", Target: "body"},
		{Op: "connect", Source: "loop", SourcePort: "done", Target: "after"},
	})
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g})
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	if n := len(runsOf(res, "body")); n != 3 {
		t.Fatalf("the body ran %d times, want 3 (batches of 2, 2, 1)", n)
	}
	after := runsOf(res, "after")
	if len(after) != 1 {
		t.Fatalf("after ran %d times", len(after))
	}
	out := after[0].Output["main"][0]
	if out["count"].(float64) != 5 {
		t.Fatalf("done got %v items", out["count"])
	}
	list := out["items"].([]any)
	if list[4].(map[string]any)["n"].(float64) != 50 || list[4].(map[string]any)["size"].(float64) != 1 {
		t.Fatalf("unexpected last item %#v", list[4])
	}
}

func TestLoopBodyCannotBeAfterTheLoop(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "loop", Type: "core.loop", Name: "Loop"},
		{Op: "add_node", ID: "x", Type: "core.noop", Name: "Both"},
		{Op: "connect", Source: "t", Target: "loop"},
		{Op: "connect", Source: "loop", SourcePort: "batch", Target: "x"},
		{Op: "connect", Source: "loop", SourcePort: "done", Target: "x"},
	})
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g})
	if res.Status != domain.StatusError || !strings.Contains(res.Error, "both inside the loop and after it") {
		t.Fatalf("got %s %q", res.Status, res.Error)
	}
}

func TestStopWithErrorCallsTheErrorWorkflow(t *testing.T) {
	eng, st := setup(t)
	ctx := context.Background()
	handler := &domain.Workflow{WorkspaceID: "ws", Name: "On failure", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "e", Type: "trigger.error", Name: "Failed"},
		{Op: "add_node", ID: "n", Type: "core.noop", Name: "Note"},
		{Op: "connect", Source: "e", Target: "n"},
	})}
	if err := st.CreateWorkflow(ctx, handler); err != nil {
		t.Fatal(err)
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "s", Type: "core.stop", Name: "Stop", Params: map[string]any{
			"message": "order {{ $json.id }} is invalid", "code": "BAD_ORDER"}},
		{Op: "connect", Source: "t", Target: "s"},
	})
	failing := &domain.Workflow{WorkspaceID: "ws", Name: "Orders", Graph: g, ErrorWorkflowID: handler.ID}
	if err := st.CreateWorkflow(ctx, failing); err != nil {
		t.Fatal(err)
	}
	vid := "v1" // a published run: only those call the error workflow
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: failing.ID, VersionID: &vid, Mode: domain.ModeWebhook,
		Graph: g, TriggerData: map[string]any{"id": 7}})
	if res.Status != domain.StatusError || !strings.Contains(res.Error, "order 7 is invalid (code BAD_ORDER)") {
		t.Fatalf("got %s %q", res.Status, res.Error)
	}
	var errRun domain.Execution
	for i := 0; i < 100; i++ {
		list, err := st.ListExecutions(ctx, store.ExecutionFilter{WorkspaceID: "ws", WorkflowID: handler.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) > 0 && domain.ExecStatus(list[0].Status).Finished() {
			errRun, _ = st.Execution(ctx, "ws", list[0].ID)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if errRun.ID == "" || errRun.Mode != domain.ModeError {
		t.Fatalf("the error workflow did not run: %#v", errRun)
	}
	b, _ := json.Marshal(errRun.TriggerData)
	for _, want := range []string{`"code":"BAD_ORDER"`, `"name":"Stop"`, `"name":"Orders"`, res.ID} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("trigger data lacks %s: %s", want, b)
		}
	}
}

func waitFor(t *testing.T, eng *engine.Engine, kind string) engine.Wait {
	t.Helper()
	for i := 0; i < 200; i++ {
		for _, w := range eng.Waits("ws", "") {
			if w.Kind == kind {
				return w
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %s wait", kind)
	return engine.Wait{}
}

func TestApprovalAndWebhookWait(t *testing.T) {
	eng, st := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{
			"message": "Refund {{ $json.amount }}?", "comment": "required"}},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Call", Params: map[string]any{"mode": "webhook", "timeout": 1, "timeoutUnit": "hours"}},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", SourcePort: "approved", Target: "w"},
	})
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g, TriggerData: map[string]any{"amount": 30}}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	a := waitFor(t, eng, "approval")
	if a.Info["message"] != "Refund 30?" || a.Info["comment"] != "required" {
		t.Fatalf("unexpected approval info %#v", a.Info)
	}
	// The wait is listed a moment before the run is saved as waiting.
	var got domain.Execution
	for i := 0; i < 200; i++ {
		if got, _ = st.Execution(context.Background(), "ws", ex.ID); got.Status == domain.StatusWaiting {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.Status != domain.StatusWaiting {
		t.Fatalf("status while waiting: %s", got.Status)
	}
	if _, err := eng.Resume(a.ID, map[string]any{"decision": "approved", "comment": "ok"}); err != nil {
		t.Fatal(err)
	}
	w := waitFor(t, eng, "webhook")
	if !eng.CheckLinkToken(ex.ID, eng.LinkToken(ex.ID)) || eng.CheckLinkToken(ex.ID, "nope") {
		t.Fatal("link tokens do not check")
	}
	if _, err := eng.Resume(w.ID, map[string]any{"body": map[string]any{"code": "42"}}); err != nil {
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
	out := runsOf(res, "w")[0].Output["main"][0]
	if out["approval"].(map[string]any)["decision"] != "approved" || out["resume"].(map[string]any)["body"].(map[string]any)["code"] != "42" {
		t.Fatalf("unexpected output %#v", out)
	}
}

func TestApprovalTimeout(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{
			"message": "ok?", "timeout": 0.2, "timeoutUnit": "seconds"}},
		{Op: "connect", Source: "t", Target: "a"},
	})
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g})
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	if out := runsOf(res, "a")[0].Output; len(out["timeout"]) != 1 || len(out["approved"]) != 0 {
		t.Fatalf("unexpected ports %#v", out)
	}
}

func TestRespondStep(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.webhook", Name: "Hook", Params: map[string]any{"path": "x", "respond": "respondNode"}},
		{Op: "add_node", ID: "r", Type: "core.respond", Name: "Answer", Params: map[string]any{
			"respondWith": "json", "json": `{"got": "{{ $json.body.name }}"}`, "status": 201,
			"headers": []any{map[string]any{"name": "X-Test", "value": "{{ $json.body.name }}"}}}},
		{Op: "connect", Source: "t", Target: "r"},
	})
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeWebhook, Graph: g,
		TriggerData: map[string]any{"body": map[string]any{"name": "Ana"}}}
	answer, forget := eng.ExpectResponse(ex.ID)
	defer forget()
	run(t, eng, ex)
	select {
	case a := <-answer:
		if a.Status != 201 || string(a.Body) != `{"got":"Ana"}` || a.Headers["X-Test"] != "Ana" || a.Headers["Content-Type"] != "application/json" {
			t.Fatalf("unexpected answer %d %s %#v", a.Status, a.Body, a.Headers)
		}
	default:
		t.Fatal("no answer")
	}
}

// What a webhook's call gets when the run ends without an answer step.
func TestLastAnswer(t *testing.T) {
	ex := domain.Execution{ID: "e1", Status: domain.StatusSuccess}
	if status, body := engine.LastAnswer(ex); status != 200 || body.(map[string]any)["status"] != "success" {
		t.Fatalf("nothing came out: %d %#v", status, body)
	}
	ex.NodeRuns = []domain.NodeRun{{Output: map[string][]domain.Item{"main": {{"n": 0}}}}, {Output: map[string][]domain.Item{"main": {{"n": 1}}}}}
	if status, body := engine.LastAnswer(ex); status != 200 || body.(domain.Item)["n"] != 1 {
		t.Fatalf("one item: %d %#v", status, body)
	}
	ex.NodeRuns[1].Output["main"] = []domain.Item{{"n": 1}, {"n": 2}}
	if status, body := engine.LastAnswer(ex); status != 200 || len(body.([]domain.Item)) != 2 {
		t.Fatalf("two items: %d %#v", status, body)
	}
	ex.Status, ex.Error = domain.StatusError, "no paper"
	if status, body := engine.LastAnswer(ex); status != 500 || body.(map[string]any)["error"] != "no paper" {
		t.Fatalf("a failure: %d %#v", status, body)
	}
}

// Sample data pinned on a trigger is for runs nothing started: a request to
// the test address, and data given with a run, are worked on as they came.
func TestWhatStartedARunWinsOverThePinnedSample(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.webhook", Name: "Hook", Params: map[string]any{"path": "x"},
			PinnedData: []map[string]any{{"body": map[string]any{"name": "Sample"}}}},
		{Op: "add_node", ID: "s", Type: "core.set", Name: "Who", Params: map[string]any{
			"fields": []any{map[string]any{"name": "who", "value": "{{ $json.body.name }}"}}}},
		{Op: "connect", Source: "t", Target: "s"},
	})
	who := func(data map[string]any) any {
		res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g, TriggerData: data})
		if res.Status != domain.StatusSuccess {
			t.Fatalf("status %s: %s", res.Status, res.Error)
		}
		return runsOf(res, "s")[0].Output["main"][0]["who"]
	}
	if got := who(nil); got != "Sample" {
		t.Fatalf("a run nothing started got %v, not the sample", got)
	}
	if got := who(map[string]any{"body": map[string]any{"name": "Ana"}}); got != "Ana" {
		t.Fatalf("the request of Ana was answered with %v", got)
	}
}

// Stopping a run while a step set to continue on failure is working ends the
// run as stopped: the stop is not turned into an "error" item for the next step.
func TestStopIsNotAFailureToContinueFrom(t *testing.T) {
	eng, _ := setup(t)
	on := true
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Call", ContinueOnFail: &on,
			Params: map[string]any{"mode": "webhook", "timeout": 1, "timeoutUnit": "hours"}},
		{Op: "add_node", ID: "after", Type: "core.aggregate", Name: "After"},
		{Op: "connect", Source: "t", Target: "w"},
		{Op: "connect", Source: "w", Target: "after"},
	})
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	if err := eng.Submit(context.Background(), ex); err != nil {
		t.Fatal(err)
	}
	waitFor(t, eng, "webhook")
	eng.Cancel(ex.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != domain.StatusCanceled {
		t.Fatalf("status %s, want canceled", res.Status)
	}
	if len(runsOf(res, "after")) != 0 {
		t.Fatal("the step after a stopped one still ran")
	}
}

// Paused runs hold no slot: with two slots, three runs wait for a person
// and a fourth still runs to its end; the paused ones then finish too.
func TestPausedRunsDoNotHoldTheOthers(t *testing.T) {
	eng, _ := setup(t)
	paused := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "connect", Source: "t", Target: "a"},
	})
	var ids []string
	for i := 0; i < 3; i++ {
		ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: paused}
		if err := eng.Submit(context.Background(), ex); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ex.ID)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(eng.Waits("", "")) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of 3 runs reached their pause", len(eng.Waits("", "")))
		}
		time.Sleep(10 * time.Millisecond)
	}
	plain := graph(t, []domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}})
	if res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: plain}); res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	for _, w := range eng.Waits("", "") {
		if _, err := eng.Resume(w.ID, map[string]any{"decision": "approved"}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, id := range ids {
		res, err := eng.Wait(ctx, "", id)
		if err != nil || res.Status != domain.StatusSuccess {
			t.Fatalf("paused run %s: %v %s", id, err, res.Status)
		}
	}
}

// With a single worker, a paused run goes on when it is answered, with
// nothing else to run: a place is held by runs only, never while waiting for
// the next one.
func TestAPausedRunGoesOnWithASingleWorker(t *testing.T) {
	eng, _ := setupWorkers(t, 1)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Approve", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "d", Type: "core.noop", Name: "Done"},
		{Op: "connect", Source: "t", Target: "a"},
		{Op: "connect", Source: "a", SourcePort: "approved", Target: "d"},
	})
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
	_, waits := untilItRests(t, eng, ex, 0)
	if len(waits) != 1 {
		t.Fatalf("waits: %+v", waits)
	}
	time.Sleep(50 * time.Millisecond) // whoever hands out the runs is back to waiting for one
	if _, err := eng.Resume(waits[0].ID, map[string]any{"decision": "approved"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if res, err := eng.Wait(ctx, "", ex.ID); err != nil || res.Status != domain.StatusSuccess || len(runsOf(res, "d")) != 1 {
		t.Fatalf("after the answer: %v, %s", err, res.Status)
	}
}
