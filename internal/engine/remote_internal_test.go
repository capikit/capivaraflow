package engine

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/rolelink"
)

// A result the link cannot carry becomes that step's error, with its logs,
// in a frame the server can read.
func TestDoneBodyOfWhatCannotBeSent(t *testing.T) {
	read := func(b json.RawMessage) wireStepDone {
		t.Helper()
		var d wireStepDone
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	ok := read(doneBody(wireStepDone{Out: nodes.Result{"main": {{"a": 1}}}}))
	if ok.Error != "" || len(ok.Out["main"]) != 1 {
		t.Fatalf("a plain result: %+v", ok)
	}
	nan := read(doneBody(wireStepDone{Out: nodes.Result{"main": {{"x": math.NaN()}}}, Logs: []domain.LogLine{{Message: "kept"}}}))
	if !strings.Contains(nan.Error, "cannot be passed on") || len(nan.Logs) != 1 || nan.Out != nil {
		t.Fatalf("a value JSON has no form for: %+v", nan)
	}
	big := doneBody(wireStepDone{Out: nodes.Result{"main": {{"x": strings.Repeat("a", rolelink.MaxFrame)}}}})
	if d := read(big); len(big) > 4096 || !strings.Contains(d.Error, "too large") {
		t.Fatalf("an oversized result: %d bytes, %q", len(big), d.Error)
	}
}

// back waits for a worker to be connected, and gives up with the time or
// the context.
func TestWorkersBack(t *testing.T) {
	s := NewWorkers(slog.New(slog.NewTextHandler(io.Discard, nil)))
	start := time.Now()
	if s.back(context.Background(), 120*time.Millisecond) || time.Since(start) < 100*time.Millisecond {
		t.Fatal("nobody connected, yet back")
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if s.back(gone, time.Minute) {
		t.Fatal("a stopped wait reported a worker")
	}
	go func() {
		time.Sleep(60 * time.Millisecond)
		s.mu.Lock()
		s.link = rolelink.NewWire(nopConn{})
		s.mu.Unlock()
	}()
	if !s.back(context.Background(), 5*time.Second) {
		t.Fatal("a worker that came back was not seen")
	}
}

type nopConn struct{}

func (nopConn) Read([]byte) (int, error)    { return 0, io.EOF }
func (nopConn) Write(b []byte) (int, error) { return len(b), nil }
func (nopConn) Close() error                { return nil }
