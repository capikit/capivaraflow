package orchestrator

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// fullEngine starts nothing again while its volume is full.
type fullEngine struct {
	container.Engine
	full atomic.Bool
}

func (e *fullEngine) Start(ctx context.Context, id string) error {
	if e.full.Load() {
		return fmt.Errorf("%w: photos holds 4 MB of 2 MB", container.ErrVolumeFull)
	}
	return e.Engine.Start(ctx, id)
}

// A replica stopped for a full volume is shown as down with the reason, is
// not counted as crashing, and comes back when the volume fits.
func TestReplicaWaitsForItsVolume(t *testing.T) {
	oldReady, oldWait := MinReady, volumeFullWait
	MinReady, volumeFullWait = 300*time.Millisecond, 100*time.Millisecond
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	eng := &fullEngine{Engine: containertest.Engine(t)}
	o := New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	o.every = 100 * time.Millisecond
	t.Cleanup(func() { cancel(); <-o.Stopped(); st.Close(); MinReady, volumeFullWait = oldReady, oldWait })
	o.Start(ctx)
	svc, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: containertest.Image, Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the replica", func() bool { return o.Status(svc).Ready == 1 })
	eng.full.Store(true)
	if err := eng.Stop(ctx, o.Status(svc).Replicas[0].ID, 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reason", func() bool {
		s := o.Status(svc)
		return s.Ready == 0 && strings.Contains(s.LastError, "photos holds 4 MB of 2 MB")
	})
	time.Sleep(500 * time.Millisecond) // a few tries
	eng.full.Store(false)
	waitFor(t, "the replica again", func() bool { s := o.Status(svc); return s.Ready == 1 && s.LastError == "" })
	if s := o.Status(svc); s.Restarts != 1 {
		t.Errorf("%d restarts, want 1", s.Restarts)
	}
}
