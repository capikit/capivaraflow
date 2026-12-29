package engine

import (
	"context"
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// Drain makes the engine start no more executions: it is how the server
// stops without cutting work short. What is running goes on to its end;
// what is submitted from now on stays queued in the database and runs when
// the server is back (Start queues it again). An execution that has paused
// starts no more steps: it goes on from there when the server is back.
func (e *Engine) Drain() { e.draining.Store(true) }

// Draining reports whether the engine was asked to stop starting executions.
func (e *Engine) Draining() bool { return e.draining.Load() }

// drainWait is the server's wait for running work before it stops: until
// when, and the signal that someone asked to stop waiting.
type drainWait struct {
	mu    sync.Mutex
	until time.Time
	cut   chan struct{}
}

func (w *drainWait) ch() chan struct{} {
	if w.cut == nil {
		w.cut = make(chan struct{})
	}
	return w.cut
}

// WaitUntil records when the server stops waiting for running work at the
// latest, for whoever asks what a restart is waiting for.
func (e *Engine) WaitUntil(t time.Time) {
	e.drainWait.mu.Lock()
	e.drainWait.until = t
	e.drainWait.mu.Unlock()
}

// WaitingUntil is the time WaitUntil recorded (zero: the server is not waiting).
func (e *Engine) WaitingUntil() time.Time {
	e.drainWait.mu.Lock()
	defer e.drainWait.mu.Unlock()
	return e.drainWait.until
}

// StopWaiting cuts the wait short: the server stops now, ending what still
// runs. It reports false when the engine is not draining (nothing to cut).
func (e *Engine) StopWaiting() bool {
	if !e.Draining() {
		return false
	}
	e.drainWait.mu.Lock()
	defer e.drainWait.mu.Unlock()
	c := e.drainWait.ch()
	select {
	case <-c:
	default:
		close(c)
	}
	return true
}

// WaitStopped is closed once someone asked to stop waiting (StopWaiting).
func (e *Engine) WaitStopped() <-chan struct{} {
	e.drainWait.mu.Lock()
	defer e.drainWait.mu.Unlock()
	return e.drainWait.ch()
}

// Busy counts the executions that are running a step right now. One that
// only waits (for a date, a call or a person, itself or in a workflow it
// calls) does not count: it may wait for days, so stopping the server never
// waits for it.
func (e *Engine) Busy() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for id := range e.cancel {
		if l := e.live[id]; l == nil || !l.idle() {
			n++
		}
	}
	return n
}

// WaitIdle returns when nothing is running any more, or when ctx ends; it
// says how many executions were still running then.
func (e *Engine) WaitIdle(ctx context.Context) int {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		n := e.Busy()
		if n == 0 {
			return 0
		}
		select {
		case <-ctx.Done():
			return n
		case <-t.C:
		}
	}
}

// SubmitNow is Submit for a caller that waits for the result (a test run,
// the assistant, a webhook that answers with the run's output): while the
// engine drains it refuses with domain.ErrUnavailable, since the execution
// would only start after the restart and the caller would wait for nothing.
func (e *Engine) SubmitNow(ctx context.Context, ex *domain.Execution) error {
	if e.Draining() {
		return domain.ErrUnavailable
	}
	return e.Submit(ctx, ex)
}
