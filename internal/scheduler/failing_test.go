package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

type failStore struct {
	scheduleStore
	f   store.Failing
	err error
}

func (m *failStore) FailureStreak(context.Context, string, string, string) (store.Failing, error) {
	return m.f, m.err
}

type countRuns struct {
	n    int
	last *domain.Execution
}

func (c *countRuns) Submit(_ context.Context, ex *domain.Execution) error {
	c.n++
	c.last = ex
	return nil
}

func TestPauseAfter(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 0, 2: 0, 3: 5 * time.Minute, 4: 10 * time.Minute, 6: 40 * time.Minute, 7: time.Hour, 5000: time.Hour} {
		if got := pauseAfter(n); got != want {
			t.Errorf("%d failures: %s, want %s", n, got, want)
		}
	}
}

func TestFailingScheduleWaits(t *testing.T) {
	ctx := context.Background()
	m := &failStore{scheduleStore: scheduleStore{minutes: 1, types: []string{"trigger.schedule"}}}
	runs := &countRuns{}
	s := New(m, runs, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { s.cron.Stop() }()
	active, _ := m.ActiveWorkflows(ctx)
	fires := func(what string, want bool) {
		t.Helper()
		before := runs.n
		s.fire(active[0], "a")
		if (runs.n > before) != want {
			t.Errorf("%s: ran %v", what, !want)
		}
	}
	now := time.Now()
	active[0].Version.Graph.Nodes[0].Params["timezone"] = "Asia/Tokyo"
	fires("nothing failed", true)
	if at, _ := runs.last.TriggerData["scheduledFor"].(string); !strings.HasSuffix(at, ":00+09:00") {
		t.Errorf("the run got %v, not the time on the schedule's clock", runs.last.TriggerData)
	}
	m.f = store.Failing{Runs: 2, LastAt: now}
	fires("two failures", true)
	if s.NextTry(ctx, "wf") != nil {
		t.Error("two failures already wait")
	}
	m.f = store.Failing{Runs: 4, LastAt: now}
	fires("four failures", false)
	next := s.NextTry(ctx, "wf")
	if next == nil || next.Before(now.Add(9*time.Minute)) || next.After(now.Add(11*time.Minute)) {
		t.Errorf("next try %v", next)
	}
	m.f.LastAt = now.Add(-10 * time.Minute)
	fires("the pause is over", true)
	if s.NextTry(ctx, "wf") != nil {
		t.Error("still waiting")
	}
	m.f, m.err = store.Failing{Runs: 9, LastAt: now}, errors.New("no database")
	fires("not known: the schedule runs", true)
	if s.NextTry(ctx, "other") != nil {
		t.Error("a workflow without schedules")
	}
}

// Once an hour or less often: no run is skipped, however long it fails.
func TestSlowScheduleNeverWaits(t *testing.T) {
	ctx := context.Background()
	m := &failStore{scheduleStore: scheduleStore{minutes: 60, types: []string{"trigger.schedule"}}}
	runs := &countRuns{}
	s := New(m, runs, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.f = store.Failing{Runs: 500, LastAt: time.Now().Add(-time.Hour + 5*time.Second)}
	active, _ := m.ActiveWorkflows(ctx)
	if s.fire(active[0], "a"); runs.n != 1 {
		t.Error("an hourly run was skipped")
	}
}
