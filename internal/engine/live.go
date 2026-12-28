package engine

import (
	"context"
	"sort"
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// This file holds what the engine knows of a run that has not ended. The
// stored run gets its steps when it ends; without this, one that waits days
// for somebody would show nothing of what it did before.

type liveKey struct{}

// liveRun is one run under way: the steps it has finished and the ones it is
// at. A run called by another shares the caller's tree.
type liveRun struct {
	*tree
	done []domain.NodeRun
	now  map[int]domain.NodeRun
	next int
}

// tree is what a run and the workflows it calls share: how many steps are at
// work (not the ones that wait, nor the ones that only run others) and the
// ones that wait.
type tree struct {
	root  string // the run that started it all
	mu    sync.Mutex
	busy  int
	held  int // steps that start only when the server is back (see holds)
	moves int // grows with every change
	waits map[string]Wait
}

// track starts following a run; the returned function forgets it.
func (e *Engine) track(ctx context.Context, id string) (context.Context, func()) {
	l := &liveRun{now: map[int]domain.NodeRun{}}
	if caller := liveOf(ctx); caller != nil {
		l.tree = caller.tree
	} else {
		l.tree = &tree{root: id, waits: map[string]Wait{}}
	}
	e.mu.Lock()
	e.live[id] = l
	e.mu.Unlock()
	return context.WithValue(ctx, liveKey{}, l), func() {
		e.mu.Lock()
		delete(e.live, id)
		e.mu.Unlock()
	}
}

func liveOf(ctx context.Context) *liveRun {
	l, _ := ctx.Value(liveKey{}).(*liveRun)
	return l
}

// begin records a step that starts; the returned function, how it ended.
func (l *liveRun) begin(run domain.NodeRun) func(domain.NodeRun) {
	if l == nil {
		return func(domain.NodeRun) {}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.next
	l.next++
	l.busy++
	l.moves++
	l.now[n] = run
	return func(run domain.NodeRun) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.busy--
		l.moves++
		delete(l.now, n)
		l.done = append(l.done, run)
	}
}

// passed records steps that did not have to run.
func (l *liveRun) passed(runs ...domain.NodeRun) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.moves++
	l.done = append(l.done, runs...)
}

// hold counts a step that does not start while the server stops; the
// returned function takes it out.
func (l *liveRun) hold() func() {
	if l == nil {
		return func() {}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.held--
	}
}

// idle reports whether nothing of the run is at work: what is left of it
// waits, for somebody or for the server to be back.
func (l *liveRun) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.busy == 0 && len(l.waits)+l.held > 0
}

// aside takes a step out of those at work, while it waits (w says for what)
// or while the steps it runs do the work; the returned function puts it back.
func (l *liveRun) aside(w *Wait) func() {
	if l == nil {
		return func() {}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.busy--
	l.moves++
	if w != nil {
		l.waits[w.ID] = *w
	}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.busy++
		l.moves++
		if w != nil {
			delete(l.waits, w.ID)
		}
	}
}

// steps are the ones finished so far and the ones under way, in the order
// they started, as the stored run has them.
func (l *liveRun) steps(id string) []domain.NodeRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]domain.NodeRun{}, l.done...)
	for _, run := range l.now {
		run.Status, run.Output = domain.StatusRunning, map[string][]domain.Item{}
		for _, w := range l.waits {
			if w.ExecutionID == id && w.NodeID == run.NodeID {
				run.Status = domain.StatusWaiting
			}
		}
		out = append(out, run)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

// resting returns what a run waits for when nothing else of it is at work,
// leaving out pauses that end by themselves within soon. moves tells whether
// anything changed since the last look: between two steps nothing is at work
// for an instant.
func (l *liveRun) resting(soon time.Duration) (waits []Wait, moves int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy > 0 {
		return nil, l.moves
	}
	for _, w := range l.waits {
		if w.Deadline != nil && time.Until(*w.Deadline) < soon {
			return nil, l.moves
		}
		waits = append(waits, w)
	}
	sort.Slice(waits, func(i, j int) bool { return waits[i].CreatedAt.Before(waits[j].CreatedAt) })
	return waits, l.moves
}

func (e *Engine) liveRun(id string) *liveRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.live[id]
}

// Execution is a run as it is now: one that has not ended comes with the
// steps it finished so far and the ones it is at.
func (e *Engine) Execution(ctx context.Context, workspaceID, id string) (domain.Execution, error) {
	l := e.liveRun(id) // before the stored run, which may end meanwhile
	ex, err := e.store.Execution(ctx, workspaceID, id)
	if err == nil && l != nil && ex.FinishedAt == nil && len(ex.NodeRuns) == 0 {
		ex.NodeRuns = l.steps(id)
	}
	return ex, err
}

// lookEvery is how often WaitOrPause looks at a run.
const lookEvery = 100 * time.Millisecond

// WaitOrPause blocks until the run ends or until all that is left of it is
// waiting for somebody, for a call or for a date that is further away than
// soon. It returns the run as it is then, with the steps it waits at (its own
// or of a workflow it called; none when it ended). A run that begins or goes
// on only when the server is back, because it is about to stop, ends the wait
// too (domain.ErrUnavailable).
func (e *Engine) WaitOrPause(ctx context.Context, workspaceID, id string, soon time.Duration) (domain.Execution, []Wait, error) {
	ended := make(chan struct{})
	e.mu.Lock()
	if _, pending := e.wait[id]; pending {
		e.wait[id] = append(e.wait[id], ended)
	} else {
		close(ended)
	}
	e.mu.Unlock()
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	seen := -1
	for {
		select {
		case <-ended:
			ex, err := e.store.Execution(ctx, workspaceID, id)
			return ex, nil, err
		case <-ctx.Done():
			return domain.Execution{}, nil, ctx.Err()
		case <-tick.C:
		}
		l := e.liveRun(id)
		if l == nil { // not started yet, or just ended
			if e.Draining() {
				if ex, err := e.store.Execution(ctx, workspaceID, id); err == nil && ex.Status == domain.StatusQueued {
					return ex, nil, domain.ErrUnavailable
				}
			}
			continue
		}
		waits, moves := l.resting(soon)
		if held := e.Draining() && l.idle(); moves == seen && (held || len(waits) > 0) {
			ex, err := e.Execution(ctx, workspaceID, id)
			if err == nil && len(waits) == 0 {
				err = domain.ErrUnavailable
			}
			return ex, waits, err
		}
		seen = moves
	}
}

// Decide gives beforehand what the pauses of a run (and of the workflows it
// calls) are answered with, by the step's name or id: a test run goes on as
// if somebody had approved, the call had come or the time had passed. A pause
// with no answer here waits as always. It is called before the run is
// submitted.
func (e *Engine) Decide(executionID string, answers map[string]Decision) {
	e.flow.mu.Lock()
	defer e.flow.mu.Unlock()
	e.flow.init()
	e.flow.decided[executionID] = answers
}

// Decision is an answer to a pause given beforehand: what the step receives
// (see Resume), or that nobody answered in time.
type Decision struct {
	Data     map[string]any
	TimedOut bool
}

// decided is the answer given beforehand to a step's pauses, if any.
func (e *Engine) decided(l *liveRun, node domain.Node) (d Decision, ok bool) {
	if l == nil {
		return d, false
	}
	e.flow.mu.Lock()
	defer e.flow.mu.Unlock()
	if d, ok = e.flow.decided[l.root][node.Name]; !ok {
		d, ok = e.flow.decided[l.root][node.ID]
	}
	return d, ok
}

func (e *Engine) dropDecisions(executionID string) {
	e.flow.mu.Lock()
	defer e.flow.mu.Unlock()
	delete(e.flow.decided, executionID)
}
