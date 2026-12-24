package scheduler

import (
	"context"
	"time"

	"github.com/robfig/cron/v3"

	"capivaraflow/internal/store"
)

// A schedule that keeps failing waits longer between tries, so it does not
// hammer a service that is down or refuses it, nor fill the list of runs.
const (
	pauseFirst = 5 * time.Minute
	pauseMax   = time.Hour
	// A tick this close to the end of the pause is taken: runs are created a
	// moment after their tick.
	pauseSlack = 30 * time.Second
)

// pauseAfter is the least time between tries after n failed runs in a row:
// none before the third, then 5 minutes, doubling up to an hour. A schedule
// that runs once an hour or less often never skips a run.
func pauseAfter(n int) time.Duration {
	if n < store.FailingAlert {
		return 0
	}
	d := pauseFirst
	for range n - store.FailingAlert {
		if d *= 2; d >= pauseMax {
			return pauseMax
		}
	}
	return d
}

// timed is a trigger.schedule step of an active workflow.
type timed struct {
	versionID, nodeID string
	when              cron.Schedule
}

// tryFrom is the moment from which a schedule may run again (zero: now).
func (s *Scheduler) tryFrom(ctx context.Context, workflowID, versionID, nodeID string) time.Time {
	f, err := s.store.FailureStreak(ctx, workflowID, versionID, nodeID)
	if err != nil {
		s.log.Warn("failed runs not counted", "workflow", workflowID, "error", err)
		return time.Time{}
	}
	if d := pauseAfter(f.Runs); d > 0 {
		return f.LastAt.Add(d - pauseSlack)
	}
	return time.Time{}
}

// NextTry is when a workflow whose schedule waits longer, because it keeps
// failing, runs again; nil when no schedule of it is waiting.
func (s *Scheduler) NextTry(ctx context.Context, workflowID string) *time.Time {
	s.mu.RLock()
	list := s.timed[workflowID]
	s.mu.RUnlock()
	now, waiting := time.Now(), false
	var next time.Time
	for _, t := range list {
		from, usual := s.tryFrom(ctx, workflowID, t.versionID, t.nodeID), t.when.Next(now)
		if usual.Before(from) {
			usual, waiting = t.when.Next(from.Add(-time.Nanosecond)), true
		}
		if next.IsZero() || usual.Before(next) {
			next = usual
		}
	}
	if !waiting || next.IsZero() {
		return nil
	}
	next = next.UTC()
	return &next
}
