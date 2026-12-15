package engine

import (
	"context"
	"time"

	"capivaraflow/internal/domain"
)

// Drain makes the engine start no more executions: it is how the server
// stops without cutting work short. What is running goes on to its end;
// what is submitted from now on stays queued in the database and runs when
// the server is back (Start queues it again).
func (e *Engine) Drain() { e.draining.Store(true) }

// Draining reports whether the engine was asked to stop starting executions.
func (e *Engine) Draining() bool { return e.draining.Load() }

// Busy counts the executions that are running a step right now. One that
// is paused (waiting for a date, a call or a person) does not count: it may
// wait for days, so stopping the server never waits for it.
func (e *Engine) Busy() int {
	paused := map[string]bool{}
	for _, w := range e.Waits("", "") {
		paused[w.ExecutionID] = true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for id := range e.cancel {
		if !paused[id] {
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
