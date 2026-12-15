package orchestrator

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/store"
)

// setupEvents is setup with an event recorder.
func setupEvents(t *testing.T) (*Orchestrator, *events.Recorder) {
	t.Helper()
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := events.New(st, log)
	o := New(st, eng, log)
	o.every = 200 * time.Millisecond
	o.UseEvents(rec)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	o.Start(ctx)
	return o, rec
}

func reasons(t *testing.T, rec *events.Recorder, svc domain.Service) map[string]domain.InfraEvent {
	t.Helper()
	list, err := rec.List(context.Background(), domain.InfraEventQuery{WorkspaceID: svc.WorkspaceID, Kind: domain.EventKindApplication, ObjectID: svc.ID})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.InfraEvent{}
	for _, e := range list {
		if _, ok := out[e.Reason]; !ok {
			out[e.Reason] = e
		}
	}
	return out
}

func waitEvent(t *testing.T, rec *events.Recorder, svc domain.Service, reason string) domain.InfraEvent {
	t.Helper()
	var ev domain.InfraEvent
	waitFor(t, "a "+reason+" event", func() bool {
		e, ok := reasons(t, rec, svc)[reason]
		ev = e
		return ok
	})
	return ev
}

// The control loop records a replica's start and readiness, scaling, a
// rolling update from start to end, and stopping.
func TestEventsLifecycle(t *testing.T) {
	MinReady = 300 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, rec := setupEvents(t)
	ctx := context.Background()
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: containertest.Image, Replicas: 1,
		Ports: []domain.ServicePort{{Port: freePort(t), Target: 8080}}}
	applied, _, err := o.Apply(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	if e := waitEvent(t, rec, applied, domain.ReasonStarted); e.Type != domain.EventNormal || !strings.Contains(e.Message, "web-") {
		t.Fatalf("started: %+v", e)
	}
	waitEvent(t, rec, applied, domain.ReasonReady)

	svc.Replicas = 2
	applied, _, _ = o.Apply(ctx, svc)
	if e := waitEvent(t, rec, applied, domain.ReasonScaledUp); e.Message != "Scaled up from 1 to 2 replicas" {
		t.Fatalf("scaled: %+v", e)
	}
	waitFor(t, "two ready replicas", func() bool { return o.Status(applied).Ready == 2 })

	svc.Env = map[string]string{"V": "2"} // a new version: a rolling update
	applied, _, _ = o.Apply(ctx, svc)
	waitEvent(t, rec, applied, domain.ReasonRolloutStarted)
	waitEvent(t, rec, applied, domain.ReasonRolloutDone)

	svc.Stopped = true
	applied, _, _ = o.Apply(ctx, svc)
	if e := waitEvent(t, rec, applied, domain.ReasonStopped); !strings.Contains(e.Message, "from 2") {
		t.Fatalf("stopped: %+v", e)
	}
	for _, e := range reasons(t, rec, applied) {
		if e.Type == domain.EventWarning {
			t.Fatalf("a healthy application got a warning: %+v", e)
		}
	}
}

// A crashing replica records restarts as warnings, merged into one event
// with a count, then back-off; a failing liveness check records Unhealthy.
func TestEventsFailures(t *testing.T) {
	MinReady = 300 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, rec := setupEvents(t)
	ctx := context.Background()
	crash, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "crash", Image: containertest.Image,
		Replicas: 1, Restart: "on-failure", Command: []string{"/bin/app", "exit"}})
	if err != nil {
		t.Fatal(err)
	}
	if e := waitEvent(t, rec, crash, domain.ReasonRestarted); e.Type != domain.EventWarning || !strings.Contains(e.Message, "exit code 7") {
		t.Fatalf("restarted: %+v", e)
	}
	waitEvent(t, rec, crash, domain.ReasonBackOff)

	sick, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "sick", Image: containertest.Image, Replicas: 1,
		Health: &domain.ServiceHealth{Liveness: &domain.Probe{Command: []string{"/bin/app", "exit"}, PeriodSec: 1, FailureThreshold: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if e := waitEvent(t, rec, sick, domain.ReasonUnhealthy); e.Type != domain.EventWarning || !strings.Contains(e.Message, "liveness check failed") {
		t.Fatalf("unhealthy: %+v", e)
	}

	unready, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "unready", Image: containertest.Image, Replicas: 1,
		Health: &domain.ServiceHealth{Readiness: &domain.Probe{Command: []string{"/bin/app", "exists", "/nope"}, PeriodSec: 1, FailureThreshold: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if e := waitEvent(t, rec, unready, domain.ReasonUnhealthy); !strings.Contains(e.Message, "readiness check") {
		t.Fatalf("unready: %+v", e)
	}

	missing, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "missing", Image: "nowhere.invalid/none:1", Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	if e := waitEvent(t, rec, missing, domain.ReasonFailed); e.Type != domain.EventWarning || !strings.Contains(e.Message, "nowhere.invalid") {
		t.Fatalf("failed pull: %+v", e)
	}
}
