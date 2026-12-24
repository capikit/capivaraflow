package events

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

func newRecorder(t *testing.T) (*Recorder, *store.Store) {
	t.Helper()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(st, nil), st
}

var web = Object{WorkspaceID: "ws", ProjectID: "p", Kind: domain.EventKindApplication, ID: "svc1", Name: "web"}

// Identical events are merged: in memory before a flush, and with the
// stored one after it. A different message is its own event.
func TestDedup(t *testing.T) {
	r, _ := newRecorder(t)
	ctx := context.Background()
	for range 3 {
		r.Warning(web, domain.ReasonBackOff, "Back-off restarting failed replica %s", "web-1")
	}
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	r.Warning(web, domain.ReasonBackOff, "Back-off restarting failed replica %s", "web-1")
	r.Normal(web, domain.ReasonReady, "Replica web-1 is ready")
	list, err := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws", ObjectID: "svc1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d events: %+v", len(list), list)
	}
	var backoff domain.InfraEvent
	for _, e := range list {
		if e.Reason == domain.ReasonBackOff {
			backoff = e
		}
	}
	if backoff.Count != 4 || backoff.Type != domain.EventWarning || backoff.ObjectName != "web" || backoff.LastSeen.Before(backoff.FirstSeen) {
		t.Fatalf("merged event: %+v", backoff)
	}
	warn, _ := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws", Type: domain.EventWarning})
	if len(warn) != 1 {
		t.Fatalf("warnings: %+v", warn)
	}
	other, _ := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "other"})
	if len(other) != 0 {
		t.Fatalf("another workspace sees %+v", other)
	}
}

// An event last seen longer ago than MergeWithin starts a new one.
func TestNoMergeAfterWindow(t *testing.T) {
	r, _ := newRecorder(t)
	ctx := context.Background()
	base := time.Now()
	r.now = func() time.Time { return base.Add(-2 * MergeWithin) }
	r.Warning(web, domain.ReasonFailed, "boom")
	_ = r.Flush(ctx)
	r.now = func() time.Time { return base }
	r.Warning(web, domain.ReasonFailed, "boom")
	list, _ := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws"})
	if len(list) != 2 || list[0].Count != 1 || list[1].Count != 1 {
		t.Fatalf("got %+v", list)
	}
}

// Each object keeps its KeepPerObject most recent events; other objects
// are untouched.
func TestBoundPerObject(t *testing.T) {
	keep := KeepPerObject
	KeepPerObject = 5
	t.Cleanup(func() { KeepPerObject = keep })
	r, _ := newRecorder(t)
	ctx := context.Background()
	base := time.Now()
	job := Object{WorkspaceID: "ws", Kind: domain.EventKindJob, ID: "job1", Name: "backup"}
	r.Normal(job, domain.ReasonSucceeded, "Run completed (manual)")
	for i := range 12 {
		r.now = func() time.Time { return base.Add(time.Duration(i) * time.Second) }
		r.Normal(web, domain.ReasonScaledUp, "Scaled up from %d to %d replicas", i, i+1)
	}
	list, err := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindApplication, ObjectID: "svc1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 5 || list[0].Message != "Scaled up from 11 to 12 replicas" || list[4].Message != "Scaled up from 7 to 8 replicas" {
		t.Fatalf("kept %d: %+v", len(list), list)
	}
	if jobs, _ := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindJob}); len(jobs) != 1 {
		t.Fatalf("job events: %+v", jobs)
	}
}

// Events not seen for TTL are deleted.
func TestExpiry(t *testing.T) {
	r, st := newRecorder(t)
	ctx := context.Background()
	base := time.Now()
	r.now = func() time.Time { return base.Add(-TTL - time.Hour) }
	r.Normal(web, domain.ReasonStarted, "old")
	r.now = func() time.Time { return base }
	r.Normal(web, domain.ReasonStarted, "new")
	if err := r.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	n, err := st.ExpireInfraEvents(ctx, base.Add(-TTL))
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	list, _ := r.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws"})
	if len(list) != 1 || list[0].Message != "new" {
		t.Fatalf("left: %+v", list)
	}
}

// Recording is bounded in memory, long messages are cut, and a nil
// recorder is a no-op.
func TestLimits(t *testing.T) {
	maxP := MaxPending
	MaxPending = 10
	t.Cleanup(func() { MaxPending = maxP })
	r, _ := newRecorder(t)
	for i := range 25 {
		r.Normal(web, domain.ReasonStarted, "event %d", i)
	}
	if len(r.pending) != 10 || r.dropped != 15 {
		t.Fatalf("pending %d, dropped %d", len(r.pending), r.dropped)
	}
	long := fmt.Sprintf("%2000s", "x")
	r.Warning(Object{WorkspaceID: "ws", Kind: domain.EventKindDomain, ID: "r1"}, domain.ReasonCertFailed, "%s", long)
	if err := r.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, _ := r.List(context.Background(), domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindDomain})
	if len(list) != 0 {
		t.Fatalf("an event past the limit was kept: %+v", list)
	}
	r.Warning(Object{WorkspaceID: "ws", Kind: domain.EventKindDomain, ID: "r1"}, domain.ReasonCertFailed, "%s", long)
	list, _ = r.List(context.Background(), domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindDomain})
	if len(list) != 1 || len(list[0].Message) > maxMessage+4 {
		t.Fatalf("long message: %d", len(list[0].Message))
	}

	var none *Recorder
	none.Normal(web, domain.ReasonStarted, "x")
	if err := none.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l, err := none.List(context.Background(), domain.InfraEventQuery{}); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
}
