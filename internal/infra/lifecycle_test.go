package infra

import (
	"context"
	"testing"

	"capivaraflow/internal/domain"
)

// Stop and log settings and health checks survive the database: a job
// applied from a file exports as the same file, and an application's
// checks read back as saved.
func TestLifecycleIsStored(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	job := "job: render\nimage: alpine\nnetwork: private\ntimeout_seconds: 600\nstop_signal: SIGINT\nstop_timeout_seconds: 60\nlog_max_size_mb: 5\nlog_max_files: 2\n"
	if res, err := m.Apply(ctx, "ws", "u", []byte(job), false); err != nil || res.Action != "created" {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if out, err := m.Export(ctx, "ws", "job", "render"); err != nil || string(out) != job {
		t.Fatalf("export:\n%s %v", out, err)
	}
	svc := domain.Service{WorkspaceID: "ws", Name: "api", Image: "x", Replicas: 1, Ports: []domain.ServicePort{{Port: 9090, Target: 8080}},
		Health: &domain.ServiceHealth{
			Startup:  &domain.Probe{Command: []string{"cat", "/tmp/ok"}, FailureThreshold: 30},
			Liveness: &domain.Probe{Path: "/live", PeriodSec: 10},
		},
		Lifecycle: domain.Lifecycle{StopTimeoutSec: 45, LogMaxFiles: 4}}
	if _, _, err := st.SaveService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	got, err := st.Service(ctx, "ws", "api")
	if err != nil {
		t.Fatal(err)
	}
	if h := got.Health; h == nil || h.Startup.Type != "exec" || h.Liveness.Type != "http" || h.Liveness.Port != 8080 ||
		got.StopTimeoutSec != 45 || got.LogMaxFiles != 4 {
		t.Fatalf("stored: %+v %+v", got, got.Health)
	}
	if _, changed, _ := st.SaveService(ctx, svc); changed {
		t.Fatal("saving the same checks again should change nothing")
	}
}
