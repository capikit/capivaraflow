package jobs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

func setup(t *testing.T) (*Runner, *store.Store) {
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil))), st
}

func TestRunJob(t *testing.T) {
	r, st := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ok, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "hello", Image: containertest.Image, Command: []string{"/bin/app", "echo", "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.Run(ctx, ok, "manual", nil)
	if err != nil || run.Status != "success" || !strings.Contains(run.Output, "out: hi") {
		t.Fatalf("run: %+v %v", run, err)
	}

	bad, _ := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "bad", Image: containertest.Image, Command: []string{"/bin/app", "exit"}})
	run, err = r.Run(ctx, bad, "workflow", nil)
	if err != nil || run.Status != "error" || run.ExitCode != 7 {
		t.Fatalf("failing run: %+v %v", run, err)
	}

	slow, _ := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "slow", Image: containertest.Image, TimeoutSec: 1, Command: []string{"/bin/app", "serve", "9000"}})
	run, err = r.Run(ctx, slow, "manual", nil)
	if err != nil || run.Status != "error" || !strings.Contains(run.Error, "time limit") {
		t.Fatalf("timed out run: %+v %v", run, err)
	}

	runs, _ := st.JobRuns(ctx, ok.ID, 10)
	if len(runs) != 1 || runs[0].FinishedAt == nil {
		t.Fatalf("history: %+v", runs)
	}
}

// A job's stop signal and grace period are used when it hits its time
// limit: a workload that ignores the signal is killed after the job's own
// grace period, not the engine's default.
func TestJobStopSettings(t *testing.T) {
	r, st := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	j, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "stubborn", Image: containertest.Image, TimeoutSec: 1,
		Command:   []string{"/bin/app", "trap", "1", "-1"}, // ignores SIGHUP
		Lifecycle: domain.Lifecycle{StopSignal: "hup", StopTimeoutSec: 1, LogMaxSizeMB: 1, LogMaxFiles: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if j.StopSignal != "SIGHUP" {
		t.Fatalf("signal not normalized: %q", j.StopSignal)
	}
	if s := r.spec(j, domain.JobRun{}, nil); s.StopSignal != "SIGHUP" || s.StopTimeout != 1 || s.LogMaxSizeMB != 1 || s.LogMaxFiles != 2 {
		t.Fatalf("spec: %+v", s)
	}
	start := time.Now()
	run, err := r.Run(ctx, j, "manual", nil)
	if err != nil || run.Status != "error" || !strings.Contains(run.Error, "time limit") {
		t.Fatalf("run: %+v %v", run, err)
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("the stop took %s; the job's grace period is 1s", d)
	}
}
