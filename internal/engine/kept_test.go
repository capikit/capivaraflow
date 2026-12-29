package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// server is a server that is stopped and started again over the same data.
type server struct {
	t     *testing.T
	st    *store.Store
	vault *crypto.Vault
	eng   *engine.Engine
	stop  func()
	opts  engine.Options

	mu   sync.Mutex
	did  []string // the work the steps of type test.work did
	cuts int      // how many times the server stopped in the middle of one
	hang bool     // test.work steps called "Slow" work until the server stops
}

func newServer(t *testing.T) *server {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, st: st, vault: crypto.TestVault(), opts: engine.Options{Workers: 2}, stop: func() {}}
	t.Cleanup(func() { s.stop() })
	s.start()
	return s
}

func (s *server) start() {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(work{s, "test.work", nodes.RiskWrite}, work{s, "test.look", nodes.RiskRead}, asker{})
	s.eng = engine.New(reg, script.New(time.Second), s.st, eventbus.New(), s.vault, nil, s.opts,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	eng := s.eng
	s.stop = func() { cancel(); eng.Stop(); s.stop = func() {} }
	s.eng.Start(ctx)
}

func (s *server) restart() {
	s.t.Helper()
	s.stop()
	s.start()
}

func (s *server) submit(ex *domain.Execution) string {
	s.t.Helper()
	ex.WorkspaceID, ex.Mode = "ws", domain.ModeManual
	if ex.WorkflowID == "" {
		ex.WorkflowID = "wf"
	}
	if err := s.eng.Submit(context.Background(), ex); err != nil {
		s.t.Fatal(err)
	}
	return ex.ID
}

func (s *server) end(id string) domain.Execution {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := s.eng.Wait(ctx, "ws", id)
	if err != nil {
		s.t.Fatal(err)
	}
	return res
}

func (s *server) work() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.did, ", ")
}

// resting waits until nothing is at work any more: a pause is there to be
// answered an instant before the step behind it stops counting as work.
func (s *server) resting() {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if n := s.eng.WaitIdle(ctx); n != 0 {
		s.t.Errorf("%d runs at work while they wait", n)
	}
}

func (s *server) kept() int {
	s.t.Helper()
	ids, err := s.st.PausedExecutionIDs(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	return len(ids)
}

// work is a step that does something once per item and passes the items on.
type work struct {
	s    *server
	typ  string
	risk nodes.Risk
}

func (w work) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: w.typ, Kind: nodes.KindAction, Risk: w.risk, Outputs: []string{"main"}, Inputs: []string{"main"}}
}

func (w work) Execute(c nodes.Context) (nodes.Result, error) {
	w.s.mu.Lock()
	hang := w.s.hang && c.Node().Name == "Slow"
	w.s.mu.Unlock()
	if hang {
		<-c.Ctx().Done()
		w.s.mu.Lock()
		w.s.cuts++
		w.s.mu.Unlock()
		return nil, c.Ctx().Err()
	}
	out := []domain.Item{}
	for i, it := range c.Input() {
		what, err := c.String("what", i)
		if err != nil {
			return nil, err
		}
		w.s.mu.Lock()
		w.s.did = append(w.s.did, c.Node().Name+" "+what)
		w.s.mu.Unlock()
		out = append(out, domain.Item{"n": it["n"], "did": what})
	}
	return nodes.Main(out), nil
}

// asker calls a workflow in the middle of work of its own, as an AI agent
// with tools does.
type asker struct{}

func (asker) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.asker", Kind: nodes.KindAction, Risk: nodes.RiskWrite, Outputs: []string{"main"}, Inputs: []string{"main"}}
}

func (asker) Execute(c nodes.Context) (nodes.Result, error) {
	id, _ := c.Raw("workflow").(string)
	out, err := c.CallWorkflow(id, c.Input())
	return nodes.Main(out), err
}

var numbers = domain.PatchOp{Op: "add_node", ID: "n", Type: "core.code", Name: "Numbers",
	Params: map[string]any{"code": "return [1, 2, 3].map(n => ({json: {n}}))"}}

func ask(id, name string) domain.PatchOp {
	return domain.PatchOp{Op: "add_node", ID: id, Type: "core.approval", Name: name, Params: map[string]any{"message": "Go on?"}}
}

func do(id, name, what string) domain.PatchOp {
	return domain.PatchOp{Op: "add_node", ID: id, Type: "test.work", Name: name, Params: map[string]any{"what": what}}
}

func link(from, port, to string) domain.PatchOp {
	return domain.PatchOp{Op: "connect", Source: from, SourcePort: port, Target: to}
}

func yes(t *testing.T, eng *engine.Engine, w engine.Wait) {
	t.Helper()
	if _, err := eng.Resume(w.ID, map[string]any{"decision": "approved", "comment": "ok"}); err != nil {
		t.Fatal(err)
	}
}

// A run that waits for a person goes on after the server restarts: the same
// pause, answered through the same link, and nothing done twice.
func TestAPausedRunGoesOnAfterARestart(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers,
		do("w", "Prepare", "{{ $json.n }}"), ask("a", "Boss"),
		{Op: "add_node", ID: "s", Type: "core.set", Name: "Sum", Params: map[string]any{"fields": map[string]any{
			"kind": "{{ typeof $json.n }} {{ $json.n + 1 }}", "first": "{{ $node['Prepare'].json.did }}", "by": "{{ $json.approval.comment }}"}}},
		link("t", "", "n"), link("n", "", "w"), link("w", "", "a"), link("a", "approved", "s"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	before := waitFor(t, s.eng, "approval")
	began, _ := s.st.Execution(context.Background(), "", id)
	token := s.eng.LinkToken(id)

	s.restart()
	after := waitFor(t, s.eng, "approval")
	if after.ID != before.ID || !after.Deadline.Equal(*before.Deadline) || after.Info["message"] != "Go on?" {
		t.Fatalf("another pause: %+v, not %+v", after, before)
	}
	if !s.eng.CheckLinkToken(id, token) {
		t.Error("the link that was sent does not answer it any more")
	}
	// It is seen as it was: waiting, with what it did.
	seen, waits, err := s.eng.WaitOrPause(context.Background(), "ws", id, 0)
	if err != nil || len(waits) != 1 || seen.Status != domain.StatusWaiting {
		t.Fatalf("%v %v %s", err, waits, seen.Status)
	}
	if got := steps(seen); got != "Start success, Numbers success, Prepare success, Boss waiting" {
		t.Errorf("steps: %s", got)
	}
	s.resting()

	yes(t, s.eng, after)
	res := s.end(id)
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	if got := s.work(); got != "Prepare 1, Prepare 2, Prepare 3" {
		t.Errorf("work done: %s", got)
	}
	if got := steps(res); got != "Start success, Numbers success, Prepare success, Boss success, Sum success" {
		t.Errorf("steps: %s", got)
	}
	last := runsOf(res, "s")[0].Output["main"]
	if len(last) != 3 || last[1]["kind"] != "number 3" || last[1]["first"] != "1" || last[1]["by"] != "ok" {
		t.Errorf("the last step gave %v", last)
	}
	if !res.StartedAt.Equal(*began.StartedAt) {
		t.Errorf("began at %s, not %s", res.StartedAt, began.StartedAt)
	}
	if s.kept() != 0 {
		t.Error("the run ended and is still kept")
	}
}

// aDayGoesBy makes the date a run waits for a past one, while the server is off.
func (s *server) aDayGoesBy(id string, w engine.Wait) {
	s.t.Helper()
	ctx := context.Background()
	kept, err := s.st.PausedSteps(ctx, id)
	if err != nil {
		s.t.Fatal(err)
	}
	then, _ := w.Deadline.MarshalJSON()
	past, _ := time.Now().Add(-time.Minute).UTC().MarshalJSON()
	for i, k := range kept {
		if strings.Contains(string(k.Data), string(then)) {
			put := domain.PausedStep{ID: domain.NewID(), Path: k.Path, Data: []byte(strings.Replace(string(k.Data), string(then), string(past), 1))}
			if err := s.st.SavePausedSteps(ctx, id, []domain.PausedStep{put}, []string{kept[i].ID}); err != nil {
				s.t.Fatal(err)
			}
			return
		}
	}
	s.t.Fatalf("no deadline %s in %v", then, kept)
}

// What ends by itself while the server is off ends as soon as it is back.
func TestADatePassesWhileTheServerIsOff(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Tomorrow", Params: map[string]any{"amount": 1, "unit": "days"}},
		do("d", "Remind", "ana"), link("t", "", "w"), link("w", "", "d"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	w := waitFor(t, s.eng, "time")
	s.stop()

	s.aDayGoesBy(id, w)
	s.start()
	res := s.end(id)
	if res.Status != domain.StatusSuccess || s.work() != "Remind ana" {
		t.Fatalf("status %s: %s, did %q", res.Status, res.Error, s.work())
	}
}

// A copy of a server opened paused shows the runs that wait and leaves them
// where they are, also one whose date has passed: they go on in the server it
// was copied from, not twice.
func TestACopyLeavesTheRunsThatWait(t *testing.T) {
	s := newServer(t)
	id := s.submit(&domain.Execution{Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		ask("a", "Send it?"), do("d", "Send", "ana"), link("t", "", "a"), link("a", "approved", "d"),
	})})
	soon := s.submit(&domain.Execution{Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Tomorrow", Params: map[string]any{"amount": 1, "unit": "days"}},
		do("d", "Remind", "bruno"), link("t", "", "w"), link("w", "", "d"),
	})})
	waitFor(t, s.eng, "approval")
	date := waitFor(t, s.eng, "time")
	s.stop()
	s.aDayGoesBy(soon, date)
	s.opts.Paused = true
	s.start()
	w := waitFor(t, s.eng, "approval")
	time.Sleep(200 * time.Millisecond) // the time it would take to go on
	if _, err := s.eng.Resume(w.ID, map[string]any{"decision": "approved"}); !errors.Is(err, engine.ErrCopied) || !errors.Is(err, domain.ErrConflict) {
		t.Errorf("answered in the copy: %v", err)
	}
	for _, id := range []string{id, soon} {
		if ex, err := s.st.Execution(t.Context(), "ws", id); err != nil || ex.Status != domain.StatusWaiting {
			t.Errorf("in the copy it is %s (%v)", ex.Status, err)
		}
	}
	if s.work() != "" {
		t.Errorf("the copy did %q", s.work())
	}

	s.opts.Paused = false
	s.restart()
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	if a, b := s.end(id), s.end(soon); a.Status != domain.StatusSuccess || b.Status != domain.StatusSuccess {
		t.Errorf("not paused any more: %s %s, %s %s", a.Status, a.Error, b.Status, b.Error)
	}
	if got := s.work(); !strings.Contains(got, "Send ana") || !strings.Contains(got, "Remind bruno") {
		t.Errorf("it did %q", got)
	}
}

// A call that reaches the run's address after a restart goes on with it, and
// a pause that gives up counts from when it began.
func TestTheOtherPausesAfterARestart(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.wait", Name: "Call", Params: map[string]any{"mode": "webhook"}},
		{Op: "add_node", ID: "a", Type: "core.approval", Name: "Boss", Params: map[string]any{"message": "ok?", "timeout": 0.6, "timeoutUnit": "seconds"}},
		do("late", "Late", "{{ $json.resume.body.code }}"),
		link("t", "", "c"), link("c", "", "a"), link("a", "timeout", "late"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	waitFor(t, s.eng, "webhook")
	s.restart()
	if _, err := s.eng.Resume(waitFor(t, s.eng, "webhook").ID, map[string]any{"body": map[string]any{"code": 42}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s.eng, "approval")
	s.stop()
	time.Sleep(700 * time.Millisecond)
	s.start()
	res := s.end(id)
	if res.Status != domain.StatusSuccess || s.work() != "Late 42" {
		t.Fatalf("status %s: %s, did %q", res.Status, res.Error, s.work())
	}
}

// A loop goes on at the turn it was in, with what the turns before returned.
func TestALoopGoesOnAfterARestart(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers,
		{Op: "add_node", ID: "loop", Type: "core.loop", Name: "Each", Params: map[string]any{"batchSize": 1, "pauseSeconds": 0.7}},
		do("w", "Prepare", "{{ $json.n }}"), ask("a", "Boss"), do("p", "Pay", "{{ $json.n }}"),
		{Op: "add_node", ID: "all", Type: "core.aggregate", Name: "All"},
		link("t", "", "n"), link("n", "", "loop"), link("loop", "batch", "w"), link("w", "", "a"), link("a", "approved", "p"), link("loop", "done", "all"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	for turn := range 3 {
		w := waitFor(t, s.eng, "approval")
		began := time.Now()
		s.restart()
		if again := waitFor(t, s.eng, "approval"); again.ID != w.ID {
			t.Fatalf("turn %d: another pause", turn)
		}
		if turn == 2 && time.Since(began) > 700*time.Millisecond {
			t.Errorf("the pauses between the turns were made again: %s", time.Since(began))
		}
		yes(t, s.eng, w)
	}
	res := s.end(id)
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	if got := s.work(); got != "Prepare 1, Pay 1, Prepare 2, Pay 2, Prepare 3, Pay 3" {
		t.Errorf("work done: %s", got)
	}
	if out := runsOf(res, "all")[0].Output["main"][0]; out["count"] != float64(3) {
		t.Errorf("after the loop: %v", out)
	}
	if n := len(runsOf(res, "p")); n != 3 || len(res.NodeRuns) != 3+3*3+1 {
		t.Errorf("%d payments among %d steps: %s", n, len(res.NodeRuns), steps(res))
	}
}

// A workflow another one called goes on too, as the same run.
func TestACalledWorkflowGoesOnAfterARestart(t *testing.T) {
	s := newServer(t)
	ctx := context.Background()
	callee := &domain.Workflow{WorkspaceID: "ws", Name: "Ask", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"}, do("w", "Prepare", "{{ $json.n }}"), ask("a", "Boss"), do("p", "Pay", "{{ $json.n }}"),
		link("t", "", "w"), link("w", "", "a"), link("a", "approved", "p"),
	})}
	if err := s.st.CreateWorkflow(ctx, callee); err != nil {
		t.Fatal(err)
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers,
		{Op: "add_node", ID: "l", Type: "core.limit", Name: "Two", Params: map[string]any{"max": 2}},
		{Op: "add_node", ID: "call", Type: "flow.call", Name: "Ask each", Params: map[string]any{"workflowId": callee.ID, "mode": "each"}},
		link("t", "", "n"), link("n", "", "l"), link("l", "", "call"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	var second engine.Wait
	for second.ID == "" {
		time.Sleep(10 * time.Millisecond)
		if s.work() == "Prepare 1, Pay 1, Prepare 2" {
			second = waitFor(t, s.eng, "approval")
		}
	}
	s.resting()
	s.restart()
	if w := waitFor(t, s.eng, "approval"); w.ID != second.ID || w.ExecutionID != second.ExecutionID || w.ExecutionID == id {
		t.Fatalf("another pause: %+v, not %+v", w, second)
	}
	if _, _, err := s.eng.WaitOrPause(ctx, "ws", id, 0); err != nil { // it is back at the pause
		t.Fatal(err)
	}
	if child, _ := s.eng.Execution(ctx, "ws", second.ExecutionID); child.Status != domain.StatusWaiting || steps(child) != "Called success, Prepare success, Boss waiting" {
		t.Errorf("the called run is %s: %s", child.Status, steps(child))
	}
	yes(t, s.eng, second)
	res := s.end(id)
	if res.Status != domain.StatusSuccess || s.work() != "Prepare 1, Pay 1, Prepare 2, Pay 2" {
		t.Fatalf("status %s: %s, did %q", res.Status, res.Error, s.work())
	}
	if out := runsOf(res, "call")[0].Output["main"]; len(out) != 2 || out[1]["did"] != "2" {
		t.Errorf("the calls returned %v", out)
	}
	list, err := s.st.ListExecutions(ctx, store.ExecutionFilter{WorkspaceID: "ws", WorkflowID: callee.ID})
	if err != nil || len(list) != 2 {
		t.Fatalf("%d runs of the called workflow, %v", len(list), err)
	}
	for _, x := range list {
		child, _ := s.st.Execution(ctx, "ws", x.ID)
		if child.Status != domain.StatusSuccess || len(child.NodeRuns) != 4 {
			t.Errorf("a called run ended as %s with %d steps", child.Status, len(child.NodeRuns))
		}
	}
}

// The step after an answer that came while the server was stopping starts
// when it is back.
func TestAnAnswerWhileTheServerStops(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers, ask("a", "Boss"), do("p", "Pay", "{{ $json.n }}"),
		link("t", "", "n"), link("n", "", "a"), link("a", "approved", "p"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	w := waitFor(t, s.eng, "approval")
	s.eng.Drain()
	yes(t, s.eng, w)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if n := s.eng.WaitIdle(ctx); n != 0 {
		t.Fatalf("%d runs keep the server from stopping", n)
	}
	// Whoever waited for its end is told that it comes later.
	if _, _, err := s.eng.WaitOrPause(ctx, "ws", id, 0); !errors.Is(err, domain.ErrUnavailable) {
		t.Errorf("whoever waited got %v", err)
	}
	if s.work() != "" {
		t.Fatalf("a step started while the server was stopping: %s", s.work())
	}
	s.restart()
	if res := s.end(id); res.Status != domain.StatusSuccess || s.work() != "Pay 1, Pay 2, Pay 3" {
		t.Fatalf("status %s: %s, did %q", res.Status, res.Error, s.work())
	}
}

// While one branch waits the server stops in the middle of a step of another:
// a step that only reads runs again; one that changes things does not, since
// nobody knows whether it did.
func TestAStepCutByTheServerStopping(t *testing.T) {
	on := true
	cut := func(typ string, goOn *bool) (*server, string) {
		s := newServer(t)
		s.hang = true
		slow := do("slow", "Slow", "report")
		slow.Type, slow.ContinueOnFail = typ, goOn
		g := graph(t, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, ask("a", "Boss"), slow,
			{Op: "add_node", ID: "end", Type: "core.noop", Name: "End"},
			link("t", "", "a"), link("t", "", "slow"), link("slow", "", "end"),
		})
		id := s.submit(&domain.Execution{Graph: g})
		waitFor(t, s.eng, "approval")
		for !slices.ContainsFunc(s.eng.Waits("ws", id), func(w engine.Wait) bool { return w.Kind == "approval" }) || s.eng.Busy() == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		s.stop()
		s.mu.Lock()
		s.hang = false
		if s.cuts != 1 {
			t.Errorf("the step was cut %d times", s.cuts)
		}
		s.mu.Unlock()
		s.start()
		return s, id
	}

	s, id := cut("test.look", nil)
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	if res := s.end(id); res.Status != domain.StatusSuccess || s.work() != "Slow report" {
		t.Errorf("a step that reads: %s %s, did %q", res.Status, res.Error, s.work())
	}

	s, id = cut("test.work", nil)
	res := s.end(id)
	if res.Status != domain.StatusError || !strings.Contains(res.Error, `step "Slow": the server stopped while this step was running`) || s.work() != "" {
		t.Errorf("a step that changes things: %s %s, did %q", res.Status, res.Error, s.work())
	}
	if len(s.eng.Waits("ws", "")) != 0 || s.kept() != 0 {
		t.Error("the run ended and still waits")
	}

	s, id = cut("test.work", &on)
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	if res := s.end(id); res.Status != domain.StatusSuccess || !strings.Contains(runsOf(res, "end")[0].Input[0]["error"].(string), "it was not run again") {
		t.Errorf("a step that may fail: %s %s", res.Status, steps(res))
	}
}

// A step with work of its own cannot be entered again: the workflow it had
// called ends with it.
func TestACallFromTheMiddleOfAStep(t *testing.T) {
	s := newServer(t)
	callee := &domain.Workflow{WorkspaceID: "ws", Name: "Ask", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"}, ask("a", "Boss"), link("t", "", "a"),
	})}
	if err := s.st.CreateWorkflow(context.Background(), callee); err != nil {
		t.Fatal(err)
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "x", Type: "test.asker", Name: "Agent", Params: map[string]any{"workflow": callee.ID}},
		{Op: "add_node", ID: "w", Type: "core.wait", Name: "Call", Params: map[string]any{"mode": "webhook"}},
		link("t", "", "x"), link("t", "", "w"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	waitFor(t, s.eng, "webhook")
	child := waitFor(t, s.eng, "approval").ExecutionID
	s.restart()
	if res := s.end(id); res.Status != domain.StatusError || !strings.Contains(res.Error, `step "Agent"`) {
		t.Errorf("ended as %s: %s", res.Status, res.Error)
	}
	if res, _ := s.st.Execution(context.Background(), "ws", child); res.Status != domain.StatusError || res.Error == "" {
		t.Errorf("the called run is %s: %s", res.Status, res.Error)
	}
	if w := s.eng.Waits("ws", ""); len(w) != 0 {
		t.Errorf("still waiting: %+v", w)
	}

	// While the server stops, what such a step called is finished.
	s2 := newServer(t)
	callee = &domain.Workflow{WorkspaceID: "ws", Name: "Ask", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"}, ask("a", "Boss"), do("p", "Pay", "ana"), link("t", "", "a"), link("a", "approved", "p"),
	})}
	if err := s2.st.CreateWorkflow(context.Background(), callee); err != nil {
		t.Fatal(err)
	}
	g = graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, ask("first", "First"),
		{Op: "add_node", ID: "x", Type: "test.asker", Name: "Agent", Params: map[string]any{"workflow": callee.ID}},
		link("t", "", "first"), link("first", "approved", "x"),
	})
	id = s2.submit(&domain.Execution{Graph: g})
	first := waitFor(t, s2.eng, "approval")
	yes(t, s2.eng, first)
	w := first
	for w.ID == first.ID {
		w = waitFor(t, s2.eng, "approval")
	}
	s2.eng.Drain()
	yes(t, s2.eng, w)
	for range 300 {
		if s2.work() != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s2.work() != "Pay ana" {
		t.Error("what the step called was held back, and it cannot go on later")
	}
}

// A run that was stopped by a person, or holds more than the server keeps,
// does not come back.
func TestRunsThatAreNotKept(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers, ask("a", "Boss"), do("p", "Pay", "{{ $json.n }}"),
		link("t", "", "n"), link("n", "", "a"), link("a", "approved", "p"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	waitFor(t, s.eng, "approval")
	if s.kept() != 1 {
		t.Fatal("a paused run is not kept")
	}
	s.eng.Cancel(id)
	if res := s.end(id); res.Status != domain.StatusCanceled || s.kept() != 0 {
		t.Errorf("a stopped run is %s and %d are kept", res.Status, s.kept())
	}

	defer engine.SetMaxKept(500)()
	id = s.submit(&domain.Execution{Graph: g})
	w := waitFor(t, s.eng, "approval")
	if s.kept() != 0 {
		t.Error("a run over the limit is kept")
	}
	yes(t, s.eng, w)
	if res := s.end(id); res.Status != domain.StatusSuccess || !slices.ContainsFunc(runsOf(res, "a")[0].Logs, func(l domain.LogLine) bool {
		return strings.Contains(l.Message, "ends if the server restarts")
	}) {
		t.Errorf("a run over the limit: %s, %v", res.Status, runsOf(res, "a")[0].Logs)
	}
	id = s.submit(&domain.Execution{Graph: g})
	waitFor(t, s.eng, "approval")
	s.restart()
	if res, _ := s.st.Execution(context.Background(), "ws", id); res.Status != domain.StatusCanceled {
		t.Errorf("a run over the limit is %s after a restart", res.Status)
	}
}

// What the database holds of a run may be of no use: it ended already, its
// workflow was deleted, or it cannot be read. The server starts all the same.
func TestKeptRunsThatCannotGoOn(t *testing.T) {
	s := newServer(t)
	ctx := context.Background()
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, ask("a", "Boss"), link("t", "", "a"),
	})
	ended, broken := s.submit(&domain.Execution{Graph: g}), s.submit(&domain.Execution{Graph: g})
	for len(s.eng.Waits("ws", "")) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	s.stop()
	row := func(run, data string) {
		if err := s.st.SavePausedSteps(ctx, run, []domain.PausedStep{{ID: domain.NewID(), Path: "x", Data: []byte(data)}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	row("gone", "{}")
	row(broken, `{"run": 1}`)
	if err := s.st.FinishExecution(ctx, ended, domain.StatusSuccess, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	s.start()
	if w := s.eng.Waits("ws", ""); len(w) != 0 || s.kept() != 0 {
		t.Errorf("%d pauses, %d runs kept", len(w), s.kept())
	}
	if res, _ := s.st.Execution(ctx, "ws", broken); res.Status != domain.StatusError || !strings.Contains(res.Error, "interrupted") {
		t.Errorf("a run that cannot be read is %s: %s", res.Status, res.Error)
	}
}

// The server may stop between storing the steps of a run and its end: they
// are not stored twice.
func TestStepsAreStoredOnce(t *testing.T) {
	s := newServer(t)
	ctx := context.Background()
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, ask("a", "Boss"), link("t", "", "a"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	w := waitFor(t, s.eng, "approval")
	s.stop()
	if err := s.st.SaveNodeRuns(ctx, []domain.NodeRun{{ExecutionID: id, NodeID: "t", NodeName: "Start", Status: domain.StatusSuccess, StartedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	s.start()
	yes(t, s.eng, w)
	if got := steps(s.end(id)); got != "Start success, Boss success" {
		t.Errorf("steps: %s", got)
	}
}

// A server whose link key does not open (another master key) makes a new one
// and goes on.
func TestALinkKeyThatDoesNotOpen(t *testing.T) {
	s := newServer(t)
	token := s.eng.LinkToken("run")
	s.stop()
	s.vault = crypto.TestVault()
	s.start()
	other := s.eng.LinkToken("run")
	if other == token {
		t.Fatal("a key opened with another master key")
	}
	s.restart()
	if s.eng.LinkToken("run") != other {
		t.Error("the new key was not kept")
	}
}

// Steps of a loop's body that come both from the loop and from another step
// of the body run once, with what both bring.
func TestAStepOfTheBodyWithTwoWaysIn(t *testing.T) {
	s := newServer(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, numbers,
		{Op: "add_node", ID: "loop", Type: "core.loop", Name: "Each", Params: map[string]any{"batchSize": 3}},
		{Op: "add_node", ID: "one", Type: "core.limit", Name: "One", Params: map[string]any{"max": 1}},
		{Op: "add_node", ID: "both", Type: "core.aggregate", Name: "Both"},
		link("t", "", "n"), link("n", "", "loop"), link("loop", "batch", "one"), link("loop", "batch", "both"), link("one", "", "both"),
	})
	res := s.end(s.submit(&domain.Execution{Graph: g}))
	both := runsOf(res, "both")
	if len(both) != 1 {
		t.Fatalf("it ran %d times", len(both))
	}
	b, _ := json.Marshal(both[0].Output["main"][0]["count"])
	if string(b) != "4" {
		t.Errorf("it got %s items", b)
	}
}
