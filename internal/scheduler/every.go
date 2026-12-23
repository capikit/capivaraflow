package scheduler

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// every is an interval that counts from a fixed moment: it fires at from+d,
// from+2d and so on, whenever the cron runner holding it was built.
type every struct {
	from time.Time
	d    time.Duration
}

// Next is the first tick after t.
func (e every) Next(t time.Time) time.Time {
	if !t.After(e.from) {
		return e.from.Add(e.d)
	}
	n := t.Sub(e.from)/e.d + 1
	return e.from.Add(n * e.d)
}

// everySpec reads the interval of an "@every Nm" spec.
func everySpec(spec string) (time.Duration, bool) {
	rest, ok := strings.CutPrefix(spec, "@every ")
	if !ok {
		return 0, false
	}
	d, err := time.ParseDuration(rest)
	return d, err == nil && d > 0
}

// anchor is when a trigger's interval started counting: remembered for as
// long as the server runs and, with persist, kept in the trigger's state so
// a restart does not start the count again. A changed interval starts anew.
func (s *Scheduler) anchor(ctx context.Context, workflowID, nodeID string, d time.Duration, persist bool) time.Time {
	key := fmt.Sprintf("%s/%s/%s", workflowID, nodeID, d)
	if v, ok := s.anchors.Load(key); ok {
		return v.(time.Time)
	}
	from := time.Now().UTC().Truncate(time.Second)
	if persist {
		state, _ := s.store.TriggerState(ctx, workflowID, nodeID)
		saved, _ := state["since"].(string)
		t, err := time.Parse(time.RFC3339, saved)
		if err == nil && state["every"] == d.String() && !t.After(from) {
			from = t
		} else if err := s.store.SaveTriggerState(ctx, workflowID, nodeID, map[string]any{"since": from.Format(time.RFC3339), "every": d.String()}); err != nil {
			s.log.Warn("schedule start not saved", "workflow", workflowID, "error", err)
		}
	}
	v, _ := s.anchors.LoadOrStore(key, from)
	return v.(time.Time)
}
