package orchestrator

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// A replica that fails its liveness check is stopped with its grace period
// and started again, counted, audited and shown in the status. The stop
// settings reach the containers.
func TestLivenessRestartsReplica(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, st := setup(t)
	ctx := context.Background()
	applied, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "sick", Image: "test/app:1", Replicas: 1,
		Health:    &domain.ServiceHealth{Liveness: &domain.Probe{Command: []string{"/bin/app", "exit"}, PeriodSec: 1, FailureThreshold: 2}},
		Lifecycle: domain.Lifecycle{StopSignal: "quit", StopTimeoutSec: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if applied.StopSignal != "SIGQUIT" || applied.Health.Liveness.Type != "exec" {
		t.Fatalf("not normalized: %+v", applied)
	}
	waitFor(t, "a liveness restart", func() bool { return o.Status(applied).HealthRestarts >= 1 })
	s := o.Status(applied)
	if s.Restarts < s.HealthRestarts || !strings.Contains(s.LastError, "liveness check failed") {
		t.Fatalf("status: %+v", s)
	}
	list, _ := eng.List(ctx, map[string]string{LabelService: applied.ID}, true)
	if len(list) != 1 || list[0].StopSignal != "SIGQUIT" {
		t.Fatalf("replicas: %+v", list)
	}
	evs, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ActionPrefix: "infra.service.replica.unhealthy"})
	if len(evs) == 0 {
		t.Fatal("the unhealthy replica was not audited")
	}
}

// The startup check holds the readiness and liveness checks back until it
// passes; exec checks run in the container.
func TestStartupGatesOtherChecks(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, _ := setup(t)
	ctx := context.Background()
	exists := func(f string) []string { return []string{"/bin/app", "exists", f} }
	applied, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "slow", Image: "test/app:1", Replicas: 1,
		Ports: []domain.ServicePort{{Port: freePort(t), Target: 8080}},
		Health: &domain.ServiceHealth{
			Startup:   &domain.Probe{Command: exists("/started"), PeriodSec: 1, FailureThreshold: 100},
			Readiness: &domain.Probe{Command: exists("/ready"), PeriodSec: 1},
			// Would restart the replica at once if it ran before startup passed.
			Liveness: &domain.Probe{Command: exists("/started"), PeriodSec: 1, FailureThreshold: 1},
		}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the replica to run", func() bool {
		s := o.Status(applied)
		return len(s.Replicas) == 1 && s.Replicas[0].State == "running" && s.Replicas[0].Check == "starting"
	})
	time.Sleep(3 * time.Second)
	s := o.Status(applied)
	if s.Ready != 0 || s.HealthRestarts != 0 || s.Replicas[0].Check != "starting" {
		t.Fatalf("before startup passed: %+v", s)
	}
	id := s.Replicas[0].ID
	touch := func(f string) {
		if code, err := eng.Exec(ctx, id, container.ExecSpec{Cmd: []string{"/bin/app", "write", f, "x"}}); err != nil || code != 0 {
			t.Fatalf("write %s: %d %v", f, code, err)
		}
	}
	touch("/started")
	waitFor(t, "the readiness check to run", func() bool { return o.Status(applied).Replicas[0].Check == "unready" })
	touch("/ready")
	waitFor(t, "the replica to be ready", func() bool { return o.Status(applied).Ready == 1 })
	if s := o.Status(applied); s.HealthRestarts != 0 {
		t.Fatalf("liveness ran before startup passed: %+v", s)
	}
}

// The older one-check form stays a readiness check.
func TestLegacyHealthIsReadiness(t *testing.T) {
	s := domain.Service{Name: "web", Image: "x", Ports: []domain.ServicePort{{Port: 8080, Target: 80}},
		Health: &domain.ServiceHealth{Path: "/health"}}
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	h := s.Health
	if r := h.Readiness; h.Path != "" || r == nil || r.Type != "http" || r.Path != "/health" || r.Port != 80 {
		t.Fatalf("got %+v", h)
	}
	for _, bad := range []domain.ServiceHealth{
		{Liveness: &domain.Probe{Type: "exec"}},
		{Readiness: &domain.Probe{Type: "http", Path: "health"}},
		{Startup: &domain.Probe{Type: "grpc"}},
		{Liveness: &domain.Probe{Command: []string{"true"}, PeriodSec: -1}},
	} {
		s := domain.Service{Name: "web", Image: "x", Health: &bad}
		if err := s.Normalize(); err == nil {
			t.Errorf("%+v should be invalid", bad)
		}
	}
}

// heldEngine has a container that never answers, which a backup holds for the
// first checks.
type heldEngine struct {
	container.Engine
	held atomic.Int32
}

func (e *heldEngine) Dial(context.Context, string, int) (net.Conn, error) {
	return nil, errors.New("no answer")
}

func (e *heldEngine) HeldSince(string, time.Time) bool { return e.held.Add(-1) >= 0 }

// A check that failed because the container stood still for a backup is made
// again and does not count: only what comes after it does.
func TestCheckOfAHeldContainer(t *testing.T) {
	eng := &heldEngine{}
	eng.held.Store(2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reports := 0
	(&Orchestrator{eng: eng}).probe(ctx, domain.Service{Name: "db"}, "id", time.Now(), &domain.Probe{Type: "tcp", Port: 5432}, nil,
		func(ok bool, fails int, msg string) bool {
			reports++
			if ok || fails != 1 || msg == "" || eng.held.Load() != -1 {
				t.Errorf("reported %v, %d in a row, %q, after %d", ok, fails, msg, eng.held.Load())
			}
			return true
		})
	if reports != 1 {
		t.Errorf("%d reports", reports)
	}
}
