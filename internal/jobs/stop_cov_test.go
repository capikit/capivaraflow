package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"capivaraflow/internal/container"
)

// stopFails is an engine whose containers cannot be stopped.
type stopFails struct {
	container.Engine
	stopped []string
}

func (s *stopFails) Stop(_ context.Context, id string, _ time.Duration) error {
	s.stopped = append(s.stopped, id)
	return errors.New("the engine is not answering")
}

// Stopping every run of a job reports an engine that cannot stop one.
func TestStopAllRunsEngineFailsCov(t *testing.T) {
	eng := &stopFails{}
	r := New(nil, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ch := newChain("job1", "run1")
	r.chains["job1"] = map[*chain]bool{ch: true}
	r.byRun["run1"] = ch
	r.running["run1"] = "ctr1"
	err := r.Stop(context.Background(), "job1", "")
	if err == nil || err.Error() != "the engine is not answering" {
		t.Fatalf("stop: %v", err)
	}
	if len(eng.stopped) != 1 || eng.stopped[0] != "ctr1" || ch.stopped() != stopByHand {
		t.Fatalf("stopped %v, reason %q", eng.stopped, ch.stopped())
	}
}
