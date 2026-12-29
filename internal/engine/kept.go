package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// This file holds what lets a run that waits go on after the server
// restarts (an update, a crash).
//
// A run lives in the memory of the process. From its first pause on, each of
// its steps is also written to the database, as it starts and as it ends,
// with all it gave (table paused_steps). When the server is back the run
// starts over what was kept: a step that ended gives what it gave, without
// running; a step that steers the run (a loop, a called workflow, a pause:
// Descriptor.Resumes) is entered again and what it asks of the engine is
// answered from what was kept, up to the pause it was in, which goes on with
// the same id and deadline. A step the server cut in the middle of anything
// else runs again only when it changes nothing; otherwise it fails and says so.

// errStopping is the cause of a run ended because the server stops.
var errStopping = errors.New("the server is stopping")

// errCut fails a step that changes things and was running when the server
// stopped: nobody knows whether it did.
var errCut = errors.New("the server stopped while this step was running, so it may have done its work or not; it was not run again")

// maxKept bounds what is kept of one run, in bytes. A run that holds more
// goes on as long as the server does.
var maxKept = 64 << 20

// record is what is kept of a step, or of one thing a step asked of the
// engine (a turn of a loop, a call of a workflow, a pause). Servers hold
// records of earlier versions: fields are only added.
type record struct {
	// Run is how a step went (without its output, which is Out); a step that
	// did not end has no FinishedAt.
	Run *domain.NodeRun `json:"run,omitempty"`
	// Order is how the items of its inputs came together: the ids of the
	// connections, the first to bring items first.
	Order []string                 `json:"order,omitempty"`
	Ended bool                     `json:"ended,omitempty"`
	Out   map[string][]domain.Item `json:"out,omitempty"`
	// From says which of the items it got each of Out was made from (see
	// origin.go).
	From map[string][][]int `json:"from,omitempty"`
	// Branch are the runs of the steps inside a loop.
	Branch []domain.NodeRun `json:"branch,omitempty"`
	Error  string           `json:"error,omitempty"`
	// Child is the execution of a called workflow.
	Child string `json:"child,omitempty"`
	// Wait is a pause; once Ended, Answer is what it was answered with.
	Wait     *Wait          `json:"wait,omitempty"`
	Answer   map[string]any `json:"answer,omitempty"`
	TimedOut bool           `json:"timedOut,omitempty"`
}

// keeper is what a run remembers, by where in the run it happened: the ids of
// the steps from the outside in, with the number of the turn or call between
// a step and the ones it runs ("loop/2/ask"). A run with no step that may
// pause has none (nil).
type keeper struct {
	store Store
	log   *slog.Logger
	run   string // the run that started it all
	mu    sync.Mutex
	recs  map[string]*record
	kids  map[string]map[string]bool // the places inside a place, one level down
	rows  map[string]keptRow         // what the database holds
	size  int
	on    bool // the run paused: from now on it is written down
	off   bool // it cannot be written down (see giveUp)
	stale bool // the database still holds a run that gave up
	// waits are the pauses the run was in when the server came back, until
	// the steps that made them are at them again.
	waits map[string]*waitEntry
}

type keptRow struct {
	id   string
	size int
}

// keeps reports whether the run goes on after the server restarts.
func (k *keeper) keeps() bool {
	if k == nil {
		return false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.on
}

// at is what is kept of a place in the run (nil: nothing yet).
func (k *keeper) at(path string) *record {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.recs[path]
}

// put records what happened at a place. What is over takes the place of what
// happened inside it.
func (k *keeper) put(path string, r *record) {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.set(path, r)
	var drop []string
	if r.Ended {
		drop = k.empty(path, nil)
	}
	if k.on {
		k.write([]string{path}, drop)
	} else if k.stale {
		k.clear()
	}
}

func (k *keeper) set(path string, r *record) {
	k.recs[path] = r
	for i := strings.LastIndexByte(path, '/'); i > 0; i = strings.LastIndexByte(path, '/') {
		in := path[:i]
		if k.kids[in] == nil {
			k.kids[in] = map[string]bool{}
		}
		k.kids[in][path], path = true, in
	}
}

// empty forgets what happened inside a place; it adds the places the
// database holds to drop.
func (k *keeper) empty(path string, drop []string) []string {
	for p := range k.kids[path] {
		drop = k.empty(p, drop)
		delete(k.recs, p)
		if row, ok := k.rows[p]; ok {
			drop = append(drop, p)
			k.size -= row.size
		}
	}
	delete(k.kids, path)
	return drop
}

// pause records a pause. With the first one the run begins to be written
// down. It returns why the run would not survive a restart, or "".
func (k *keeper) pause(path string, w *Wait) string {
	if k == nil {
		return ""
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.set(path, &record{Wait: w})
	paths := []string{path}
	if !k.on && !k.off {
		k.on = true
		paths = paths[:0]
		for p := range k.recs {
			paths = append(paths, p)
		}
	}
	if k.on {
		return k.write(paths, nil)
	}
	return ""
}

// answered records how a pause ended.
func (k *keeper) answered(path string, w *Wait, data map[string]any, timedOut bool) {
	k.put(path, &record{Wait: w, Ended: true, Answer: data, TimedOut: timedOut})
}

// write stores records and forgets others. It is called with the lock held,
// so what the database holds is always a state the run was in.
func (k *keeper) write(paths, drop []string) string {
	put := make([]domain.PausedStep, 0, len(paths))
	old := []string{}
	for _, p := range paths {
		b, err := json.Marshal(k.recs[p])
		if err != nil {
			return k.giveUp("a value of it cannot be stored: " + err.Error())
		}
		if row, ok := k.rows[p]; ok {
			old = append(old, row.id)
			k.size -= row.size
		}
		put = append(put, domain.PausedStep{ID: domain.NewID(), Path: p, Data: b})
		k.size += len(b)
	}
	if k.size > maxKept {
		return k.giveUp(fmt.Sprintf("it holds more than %d MB", maxKept>>20))
	}
	for _, p := range drop {
		old = append(old, k.rows[p].id)
		delete(k.rows, p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := k.store.SavePausedSteps(ctx, k.run, put, old); err != nil {
		return k.giveUp(err.Error())
	}
	for _, s := range put {
		k.rows[s.Path] = keptRow{s.ID, len(s.Data)}
	}
	return ""
}

// giveUp forgets a run that cannot be kept: going on from half of it would
// do things twice.
func (k *keeper) giveUp(why string) string {
	k.on, k.off, k.rows, k.size = false, true, map[string]keptRow{}, 0
	k.log.Warn("this run will not go on after a restart", "execution", k.run, "reason", why)
	k.clear()
	return why
}

// clear removes what the database holds of the run. When it cannot, the next
// step of the run tries again.
func (k *keeper) clear() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := k.store.DropPausedSteps(ctx, k.run)
	if err != nil {
		k.log.Error("forget a paused run", "execution", k.run, "error", err)
	}
	k.stale = err != nil
}

// forget removes what was kept of a run that ended.
func (k *keeper) forget() {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.on || k.stale {
		k.on = false
		k.clear()
	}
}

// stepStarted records that a step begins, or is entered again.
func (k *keeper) stepStarted(path string, run domain.NodeRun, order []string) {
	k.put(path, &record{Run: &run, Order: order})
}

// stepEnded records what a step gave.
func (k *keeper) stepEnded(path string, run domain.NodeRun, out nodes.Result, from map[string][][]int, branch []domain.NodeRun) {
	run.Output = nil
	k.put(path, &record{Run: &run, Ended: true, Out: out, From: from, Branch: branch})
}

// callEnded records what a turn of a loop or a called workflow gave back.
func (k *keeper) callEnded(ctx context.Context, path string, items []domain.Item, from [][]int, branch []domain.NodeRun, err error) {
	r := &record{Ended: true, Out: map[string][]domain.Item{"main": items}, Branch: branch}
	if len(from) > 0 {
		r.From = map[string][][]int{"main": from}
	}
	if err != nil {
		if k.leaving(ctx) {
			return // it is not over
		}
		r.Out, r.From, r.Error = nil, nil, err.Error()
	}
	k.put(path, r)
}

// gave is what a turn of a loop or a called workflow gave back.
func (r *record) gave() ([]domain.Item, error) {
	if r.Error != "" {
		return nil, errors.New(r.Error)
	}
	if r.Out["main"] == nil {
		return []domain.Item{}, nil
	}
	return r.Out["main"], nil
}

// answer is how a pause ended.
func (r *record) answer() (nodes.WaitAnswer, error) {
	if r.TimedOut {
		return nodes.WaitAnswer{}, nodes.ErrWaitTimeout
	}
	return nodes.WaitAnswer{Data: r.Answer}, nil
}

// run is how a step that ended went.
func (r *record) run() domain.NodeRun {
	run := *r.Run
	run.Output = map[string][]domain.Item{}
	for port, items := range r.Out {
		run.Output[port] = capItems(items)
	}
	return run
}

// open reads what the database holds of a run.
func (k *keeper) open(steps []domain.PausedStep) error {
	k.on = true
	for _, s := range steps {
		var r record
		if err := json.Unmarshal(s.Data, &r); err != nil {
			return fmt.Errorf("%s: %w", s.Path, err)
		}
		// JSON makes every number a float, which expressions compare and
		// write another way.
		r.Out = integers(r.Out)
		r.Answer, _ = script.Normalize(r.Answer).(map[string]any)
		k.set(s.Path, &r)
		k.rows[s.Path] = keptRow{s.ID, len(s.Data)}
		k.size += len(s.Data)
	}
	return nil
}

func newKeeper(st Store, log *slog.Logger, run string) *keeper {
	return &keeper{store: st, log: log, run: run, recs: map[string]*record{}, kids: map[string]map[string]bool{},
		rows: map[string]keptRow{}, waits: map[string]*waitEntry{}}
}

// keeperFor is the memory a run needs: none when nothing in it may pause, and
// none for a test whose pauses were answered beforehand (see Decide).
func (e *Engine) keeperFor(ex *domain.Execution) *keeper {
	e.flow.mu.Lock()
	tested := len(e.flow.decided[ex.ID]) > 0
	e.flow.mu.Unlock()
	if ex.Check || tested {
		return nil
	}
	for _, n := range ex.Graph.Nodes {
		if t, ok := e.reg.Get(n.Type); ok && !n.Disabled && t.Descriptor().Resumes {
			return newKeeper(e.store, e.log, ex.ID)
		}
	}
	return nil
}

// --- where in a run something happens ---

type scopeKey struct{}

// scope is a place steps run in: the run itself, a turn of a loop, a called
// workflow.
type scope struct {
	kept *keeper
	path string
	// whole says the step these run in cannot be entered again (an AI agent
	// that called a workflow): what it began is worth finishing.
	whole bool
	// follow says that the items of these steps are followed (origin.go).
	follow bool
}

func scopeOf(ctx context.Context) scope {
	s, _ := ctx.Value(scopeKey{}).(scope)
	return s
}

func inScope(ctx context.Context, s scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

// step is the place of a step in the scope.
func (s scope) step(id string) string {
	if s.kept == nil {
		return ""
	}
	id = url.PathEscape(id)
	if s.path == "" {
		return id
	}
	return s.path + "/" + id
}

// nextCall is the place of the next thing the step asks of the engine. A step
// asks the same in the same order when it is entered again.
func (c *nodeContext) nextCall() string {
	return c.path + "/" + strconv.Itoa(int(c.calls.Add(1)-1))
}

// inside is the context of the steps this step runs at a place.
func (c *nodeContext) inside(path string) context.Context {
	place := scopeOf(c.ctx)
	place.path, place.whole = path, place.whole || !c.desc.Resumes
	return inScope(c.ctx, place)
}

// leaving reports whether a run ends only because the server stops, and goes
// on when it is back.
func (k *keeper) leaving(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errStopping) && k.keeps()
}

// holds keeps a step from starting while the server stops: the run goes on
// with it when the server is back. It reports whether it did.
func (e *Engine) holds(ctx context.Context, s scope) bool {
	if !e.Draining() || s.whole || !s.kept.keeps() {
		return false
	}
	b, _ := ctx.Value(budgetKey{}).(*budget)
	b.pause()
	defer b.resume()
	defer liveOf(ctx).hold()()
	<-ctx.Done()
	return true
}

// abandon ends what began inside a place before the server stopped and that
// nobody goes on with: the workflows called there, and their pauses.
func (e *Engine) abandon(ctx context.Context, k *keeper, path string) {
	if path != "" {
		path += "/"
	}
	k.mu.Lock()
	var children, waits []string
	for p, r := range k.recs {
		if strings.HasPrefix(p, path) && !r.Ended && r.Child != "" {
			children = append(children, r.Child)
		}
	}
	for p, w := range k.waits {
		if strings.HasPrefix(p, path) {
			waits = append(waits, w.ID)
			delete(k.waits, p)
		}
	}
	k.mu.Unlock()
	for _, id := range waits {
		e.takeWait(id)
	}
	for _, id := range children {
		if err := e.store.FinishExecution(ctx, id, domain.StatusError, errCut.Error(), time.Now()); err != nil {
			e.log.Error("finish execution", "execution", id, "error", err)
		}
	}
}

// waitAt hands over the pause the run was in at a place when the server came
// back (nil: it makes one now).
func (k *keeper) waitAt(path string) *waitEntry {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	w := k.waits[path]
	delete(k.waits, path)
	return w
}

// --- the server is back ---

// pausedRun is a run that waited when the server stopped.
type pausedRun struct {
	ex   domain.Execution
	kept *keeper
}

// pausedRuns reads the runs that waited when the server stopped, and puts
// their pauses where they can be seen and answered. It also returns the ids
// of the executions that go on, the called workflows included.
func (e *Engine) pausedRuns(ctx context.Context) (runs []pausedRun, alive []string) {
	ids, err := e.store.PausedExecutionIDs(ctx)
	if err != nil {
		e.log.Error("read the runs that were waiting", "error", err)
		return nil, nil
	}
	for _, id := range ids {
		k := newKeeper(e.store, e.log, id)
		ex, err := e.store.Execution(ctx, "", id)
		var kept []domain.PausedStep
		if err == nil && !ex.Status.Finished() {
			if kept, err = e.store.PausedSteps(ctx, id); err == nil {
				err = k.open(kept)
			}
		}
		if err != nil || ex.Status.Finished() {
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				e.log.Error("a run that was waiting cannot go on", "execution", id, "error", err)
			}
			if err := e.store.DropPausedSteps(ctx, id); err != nil {
				e.log.Error("forget a paused run", "execution", id, "error", err)
			}
			continue
		}
		runs, alive = append(runs, pausedRun{ex, k}), append(alive, id)
		e.flow.mu.Lock()
		e.flow.init()
		for path, r := range k.recs {
			if r.Child != "" && !r.Ended {
				alive = append(alive, r.Child)
			}
			if r.Wait != nil && !r.Ended {
				w := &waitEntry{Wait: *r.Wait, ch: make(chan map[string]any, 1), kept: k, path: path, copied: e.opts.Paused}
				k.waits[path], e.flow.waits[w.ID] = w, w
			}
		}
		e.flow.mu.Unlock()
	}
	return runs, alive
}

// goOn continues a run that waited when the server stopped. One that still
// waits takes a slot only when its pause ends.
func (e *Engine) goOn(parent context.Context, p pausedRun) {
	defer e.finished(p.ex.ID)
	if len(p.kept.waits) == 0 {
		if !e.slots.acquire(parent) {
			return
		}
		e.slots.begin(p.ex.ID)
	} else {
		e.slots.join(p.ex.ID)
	}
	defer e.slots.end(p.ex.ID)
	e.again(parent, &p.ex)
	e.run(parent, p.ex, p.kept)
}

// again prepares a run, or a workflow it called, to go on: its pauses, if it
// is still in one, mark it as waiting when it is back at them.
func (e *Engine) again(ctx context.Context, ex *domain.Execution) {
	if len(ex.NodeRuns) > 0 {
		// The server stopped between storing its steps and its end.
		if err := e.store.DeleteNodeRuns(ctx, ex.ID); err != nil {
			e.log.Error("forget the steps of a run", "execution", ex.ID, "error", err)
		}
		ex.NodeRuns = nil
	}
	if err := e.store.SetExecutionStatus(ctx, ex.ID, domain.StatusRunning); err != nil {
		e.log.Warn("execution status", "execution", ex.ID, "error", err)
	}
	e.changed(ex, domain.StatusRunning)
}

// arrival is what one connection brought to a step.
type arrival struct {
	edge domain.Edge
	lot
}

// gather puts together the items of each input of a step: what it was
// started with, then what each connection brought, in the order they came. A
// step that is entered again gets them in the order they had come.
func gather(start map[string]lot, arrived []arrival, before *record) (in map[string]lot, order []string) {
	if before != nil && len(before.Order) > 0 {
		at := func(a arrival) int { return slices.Index(before.Order, a.edge.ID) }
		slices.SortStableFunc(arrived, func(a, b arrival) int { return at(a) - at(b) })
	}
	in = map[string]lot{}
	for port, l := range start {
		in[port] = in[port].and(l)
	}
	for _, a := range arrived {
		in[a.edge.TargetPort] = in[a.edge.TargetPort].and(a.lot)
		order = append(order, a.edge.ID)
	}
	if len(order) < 2 {
		order = nil
	}
	return in, order
}
