package scheduler

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

type scheduleStore struct {
	memStore
	minutes int
	types   []string
}

func (m *scheduleStore) ActiveWorkflows(context.Context) ([]store.ActiveWorkflow, error) {
	aw := store.ActiveWorkflow{}
	aw.Workflow.ID, aw.Workflow.WorkspaceID, aw.Version.ID = "wf", "ws", "v1"
	for i, typ := range m.types {
		aw.Version.Graph.Nodes = append(aw.Version.Graph.Nodes, domain.Node{ID: string(rune('a' + i)), Type: typ,
			Params: map[string]any{"mode": "interval", "minutes": float64(m.minutes), "url": "http://feed.invalid/x"}})
	}
	return []store.ActiveWorkflow{aw}, nil
}

func nextRun(t *testing.T, s *Scheduler) time.Time {
	t.Helper()
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries := s.cron.Entries()
	if len(entries) == 0 {
		t.Fatal("no schedule registered")
	}
	return entries[0].Schedule.Next(time.Now())
}

func TestEveryCountsFromItsStart(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	e := every{from: from, d: time.Hour}
	for at, want := range map[time.Duration]time.Duration{-time.Minute: time.Hour, 0: time.Hour, time.Minute: time.Hour,
		time.Hour: 2 * time.Hour, 90 * time.Minute: 2 * time.Hour} {
		if got := e.Next(from.Add(at)); !got.Equal(from.Add(want)) {
			t.Errorf("next after +%s: %s, want +%s", at, got.Sub(from), want)
		}
	}
	if _, ok := everySpec("0 9 * * *"); ok {
		t.Error("a cron expression is not an interval")
	}
	if d, ok := everySpec("@every 15m"); !ok || d != 15*time.Minute {
		t.Errorf("@every 15m read as %s %v", d, ok)
	}
}

// A reload (another workflow published) and a restart (a new scheduler on
// the same store) leave an interval's next run where it was; a changed
// interval starts counting again.
func TestIntervalSurvivesReloadAndRestart(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := &scheduleStore{minutes: 1440, types: []string{"trigger.schedule"}}
	ctx := context.Background()
	s := New(st, &queued{}, log)
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	first := nextRun(t, s)
	// The start was an hour ago: the next run is 23 hours away, not 24.
	st.mu.Lock()
	since := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	st.state["since"] = since.Format(time.RFC3339)
	st.mu.Unlock()
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := nextRun(t, s); !got.Equal(first) {
		t.Fatalf("a reload moved the next run from %s to %s", first, got)
	}
	restarted := New(st, &queued{}, log)
	if err := restarted.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := nextRun(t, restarted), since.Add(24*time.Hour); !got.Equal(want) {
		t.Fatalf("after a restart the next run is %s, want %s", got, want)
	}
	st.minutes = 60
	if err := restarted.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := nextRun(t, restarted); got.Sub(time.Now()) < 59*time.Minute {
		t.Fatalf("a changed interval did not start again: next in %s", time.Until(got))
	}
	restarted.cron.Stop()
	s.cron.Stop()
}

// Feed and mailbox checks keep their rhythm across reloads too.
func TestPollsKeepTheirRhythmAcrossReloads(t *testing.T) {
	st := &scheduleStore{minutes: 30, types: []string{"trigger.feed"}}
	s := New(st, &queued{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := nextRun(t, s)
	time.Sleep(1100 * time.Millisecond)
	if err := s.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := nextRun(t, s); !got.Equal(first) {
		t.Fatalf("a reload moved the next check from %s to %s", first, got)
	}
	s.cron.Stop()
}

// A schedule nobody can read is told and left out, whatever was typed.
func TestScheduleThatCannotBeRead(t *testing.T) {
	for _, line := range []string{"", "TZ=UTC", "CRON_TZ=UTC", "0 3 * *"} {
		if spec, err := cronSpec(map[string]any{"mode": "cron", "cron": line}); err == nil {
			t.Errorf("%q was taken for a schedule: %q", line, spec)
		}
		if _, err := NextRuns(map[string]any{"mode": "cron", "cron": line, "timezone": "Asia/Tokyo"}, time.Now(), 2); err == nil {
			t.Errorf("%q has next times", line)
		}
	}
	if next, err := NextRuns(map[string]any{"mode": "cron", "cron": "0 3 * * *", "timezone": "Asia/Tokyo"}, time.Now(), 2); err != nil || len(next) != 2 || next[0].UTC().Hour() != 18 {
		t.Errorf("03:00 in Tokyo: %v %v", next, err)
	}
}
