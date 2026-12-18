package app

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"capivaraflow/internal/engine"
)

// Before it stops, the server waits for running work: until it is done, a
// second signal, an administrator's "restart now", or the limit.
func TestWaitForWork(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	idle := func() (int, int) { return 0, 0 }
	working := func() (int, int) { return 1, 1 }
	never := make(chan os.Signal)

	run := func(limit time.Duration, busy func() (int, int), eng *engine.Engine, again <-chan os.Signal) string {
		t.Helper()
		var out bytes.Buffer
		done := make(chan struct{})
		go func() {
			waitForWork(slog.New(slog.NewTextHandler(&out, nil)), limit, busy, eng, again)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the wait did not end")
		}
		return out.String()
	}

	// Nothing running, or no wait asked for: no wait at all.
	waitForWork(quiet, time.Hour, idle, &engine.Engine{}, never)
	waitForWork(quiet, 0, working, &engine.Engine{}, never)

	// The work ends on its own.
	var left atomic.Int32
	left.Store(2)
	ending := func() (int, int) {
		if left.Add(-1) > 0 {
			return 1, 0
		}
		return 0, 0
	}
	if out := run(time.Hour, ending, &engine.Engine{}, never); !strings.Contains(out, "nothing is running any more") {
		t.Errorf("work that ends: %s", out)
	}

	// An administrator asks not to wait; the time it would wait is known.
	eng := &engine.Engine{}
	eng.Drain()
	go func() {
		for eng.WaitingUntil().IsZero() {
			time.Sleep(5 * time.Millisecond)
		}
		eng.StopWaiting()
	}()
	if out := run(time.Hour, working, eng, never); !strings.Contains(out, "an administrator asked not to wait") {
		t.Errorf("restart now: %s", out)
	}

	// A second signal; the limit.
	again := make(chan os.Signal, 1)
	again <- syscall.SIGTERM
	if out := run(time.Hour, working, &engine.Engine{}, again); !strings.Contains(out, "asked again") {
		t.Errorf("second signal: %s", out)
	}
	if out := run(50*time.Millisecond, working, &engine.Engine{}, never); !strings.Contains(out, "reached its limit") {
		t.Errorf("limit: %s", out)
	}
}
