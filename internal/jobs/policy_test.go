package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/store"
)

// fakeEngine plays containers that exit with scripted codes, in the order
// they start; a negative code keeps the container running until stopped.
type fakeEngine struct {
	container.Engine
	mu    sync.Mutex
	exits []int
	n     int
	ctrs  map[string]chan int
}

func (f *fakeEngine) EnsureImage(context.Context, string, container.Auth, bool, container.Progress) error {
	return nil
}

func (f *fakeEngine) Run(_ context.Context, _ container.Spec) (container.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := -1
	if f.n < len(f.exits) {
		code = f.exits[f.n]
	}
	f.n++
	id := fmt.Sprintf("c%d", f.n)
	ch := make(chan int, 1)
	if code >= 0 {
		ch <- code
	}
	f.ctrs[id] = ch
	return container.Info{ID: id}, nil
}

func (f *fakeEngine) ctr(id string) chan int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctrs[id]
}

func (f *fakeEngine) Wait(ctx context.Context, id string) (int, error) {
	select {
	case code := <-f.ctr(id):
		return code, nil
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}

func (f *fakeEngine) Stop(_ context.Context, id string, _ time.Duration) error {
	select {
	case f.ctr(id) <- 137:
	default:
	}
	return nil
}

func (f *fakeEngine) Remove(context.Context, string, bool) error { return nil }

func (f *fakeEngine) Logs(context.Context, string, int) ([]container.LogLine, error) { return nil, nil }

func (f *fakeEngine) started() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

// fakeSetup builds a runner on the fake engine whose waits between
// attempts are recorded and pass at once (or never, when hold is set).
type fakeRig struct {
	r     *Runner
	st    *store.Store
	eng   *fakeEngine
	rec   *events.Recorder
	mu    sync.Mutex
	waits []time.Duration
}

func fakeSetup(t *testing.T, hold bool, exits ...int) *fakeRig {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	rig := &fakeRig{st: st, eng: &fakeEngine{exits: exits, ctrs: map[string]chan int{}}}
	rig.r = New(st, rig.eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rig.rec = events.New(st, nil)
	rig.r.UseEvents(rig.rec)
	rig.r.after = func(d time.Duration) <-chan time.Time {
		rig.mu.Lock()
		rig.waits = append(rig.waits, d)
		rig.mu.Unlock()
		c := make(chan time.Time, 1)
		if !hold {
			c <- time.Now()
		}
		return c
	}
	return rig
}

func (g *fakeRig) job(t *testing.T, j domain.Job) domain.Job {
	j.WorkspaceID, j.Image = "ws", "test/app:1"
	out, err := g.st.SaveJob(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (g *fakeRig) runs(t *testing.T, j domain.Job) []domain.JobRun {
	runs, err := g.st.JobRuns(context.Background(), j.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func (g *fakeRig) reasons(t *testing.T, j domain.Job) map[string]domain.InfraEvent {
	list, err := g.rec.List(context.Background(), domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindJob, ObjectID: j.ID})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.InfraEvent{}
	for _, e := range list { // newest first: keep each reason's latest
		if _, ok := out[e.Reason]; !ok {
			out[e.Reason] = e
		}
	}
	return out
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The wait between attempts doubles from 10 seconds and stops at 5 minutes.
func TestJobBackoff(t *testing.T) {
	want := []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		if got := domain.JobBackoff(i + 1); got != w {
			t.Fatalf("after attempt %d: %s, want %s", i+1, got, w)
		}
	}
	j := domain.Job{TimeoutSec: 60, Retries: 2}
	if got := j.MaxDuration(); got != 3*time.Minute+30*time.Second {
		t.Fatalf("max duration: %s", got)
	}
}

func TestJobPolicyValidation(t *testing.T) {
	base := domain.Job{Name: "x", Image: "a"}
	j := base
	if err := j.Normalize(); err != nil || j.Retries != 0 || j.Concurrency != domain.ConcurrencySkip || j.HistoryLimit != domain.DefaultJobHistory {
		t.Fatalf("defaults: %+v %v", j, err)
	}
	for _, bad := range []domain.Job{{Retries: -1}, {Retries: domain.MaxJobRetries + 1}, {Concurrency: "parallel"}, {HistoryLimit: -2}, {HistoryLimit: domain.MaxJobHistory + 1}} {
		bad.Name, bad.Image = base.Name, base.Image
		if err := bad.Normalize(); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	j = base
	j.Concurrency = " Queue "
	if err := j.Normalize(); err != nil || j.Concurrency != domain.ConcurrencyQueue {
		t.Fatalf("queue: %+v %v", j, err)
	}
}

// A failing run is tried again with the back-off, each attempt its own run
// linked to the first, and Run waits for the final outcome.
func TestRetriesUntilSuccess(t *testing.T) {
	g := fakeSetup(t, false, 1, 2, 0)
	j := g.job(t, domain.Job{Name: "flaky", Retries: 3})
	out, err := g.r.Run(context.Background(), j, "workflow", nil)
	if err != nil || out.Status != "success" || out.Attempt != 3 || out.Attempts != 4 {
		t.Fatalf("final: %+v %v", out, err)
	}
	if fmt.Sprint(g.waits) != fmt.Sprint([]time.Duration{10 * time.Second, 20 * time.Second}) {
		t.Fatalf("waits: %v", g.waits)
	}
	runs := g.runs(t, j)
	if len(runs) != 3 {
		t.Fatalf("runs: %+v", runs)
	}
	first := runs[2]
	if first.Attempt != 1 || first.RetryOf != "" || first.RetryAt == nil || first.ExitCode != 1 {
		t.Fatalf("first attempt: %+v", first)
	}
	if runs[1].RetryOf != first.ID || runs[0].RetryOf != first.ID || runs[1].Attempt != 2 {
		t.Fatalf("attempts are not linked: %+v", runs)
	}
	if e := g.reasons(t, j)[domain.ReasonBackoffRetry]; !strings.Contains(e.Message, "trying again") {
		t.Fatalf("no retry event: %+v", g.reasons(t, j))
	}
	if g.r.Running(j.ID) != 0 {
		t.Fatal("still counted as running")
	}
}

// Retries stop once they are used up; no retries (the default) means one try.
func TestRetriesRunOut(t *testing.T) {
	g := fakeSetup(t, false, 3, 4, 5)
	j := g.job(t, domain.Job{Name: "broken", Retries: 1})
	out, _ := g.r.Run(context.Background(), j, "manual", nil)
	if out.Status != "error" || out.Attempt != 2 || out.ExitCode != 4 || out.RetryAt != nil {
		t.Fatalf("final: %+v", out)
	}
	if e := g.reasons(t, j)[domain.ReasonFailed]; e.Message != "Run failed after 2 attempts; no retries left" {
		t.Fatalf("give-up event: %+v", g.reasons(t, j))
	}
	once := g.job(t, domain.Job{Name: "once"})
	out, _ = g.r.Run(context.Background(), once, "manual", nil)
	if out.Status != "error" || out.Attempts != 1 || len(g.runs(t, once)) != 1 {
		t.Fatalf("no retries: %+v", out)
	}
}

// A run is stopped only through its own job: another job's id finds nothing.
func TestStopChecksTheJob(t *testing.T) {
	g := fakeSetup(t, true, -1)
	j := g.job(t, domain.Job{Name: "long"})
	other := g.job(t, domain.Job{Name: "other"})
	ctx := context.Background()
	run, err := g.r.Launch(ctx, j, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the container starts", func() bool { return g.eng.started() == 1 })
	if err := g.r.Stop(ctx, other.ID, run.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("stop through another job: %v, want ErrNotFound", err)
	}
	if g.r.Running(j.ID) != 1 {
		t.Fatal("the run stopped through another job")
	}
	if err := g.r.Stop(ctx, j.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the run ends", func() bool { return g.r.Running(j.ID) == 0 })
}

// Without a run id, every run of the job in progress stops; with none in
// progress there is nothing to stop.
func TestStopEveryRun(t *testing.T) {
	g := fakeSetup(t, true, -1)
	j := g.job(t, domain.Job{Name: "long"})
	ctx := context.Background()
	if err := g.r.Stop(ctx, j.ID, ""); err == nil {
		t.Fatal("stopped nothing without saying so")
	}
	for range 2 {
		if _, err := g.r.Launch(ctx, j, "manual", nil); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "both start", func() bool { return g.eng.started() == 2 })
	if err := g.r.Stop(ctx, j.ID, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both end", func() bool { return g.r.Running(j.ID) == 0 })
}

// A run stopped by hand is not tried again, nor is one stopped while it
// waits for its next attempt.
func TestRetriesStopByHand(t *testing.T) {
	g := fakeSetup(t, true, -1, 1)
	j := g.job(t, domain.Job{Name: "long", Retries: 3})
	ctx := context.Background()
	run, err := g.r.Launch(ctx, j, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the container starts", func() bool { return g.eng.started() == 1 && g.r.Stop(ctx, j.ID, run.ID) == nil })
	eventually(t, "the run ends", func() bool { return g.r.Running(j.ID) == 0 })
	if runs := g.runs(t, j); len(runs) != 1 || runs[0].Status != "error" || runs[0].RetryAt != nil {
		t.Fatalf("stopped run was retried: %+v", runs)
	}

	run, _ = g.r.Launch(ctx, j, "manual", nil) // exits 1, then waits (held) for its retry
	eventually(t, "the retry is pending", func() bool {
		for _, r := range g.runs(t, j) {
			if r.ID == run.ID && r.RetryAt != nil {
				return true
			}
		}
		return false
	})
	if err := g.r.Stop(ctx, j.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the run ends", func() bool { return g.r.Running(j.ID) == 0 })
	for _, r := range g.runs(t, j) {
		if r.ID == run.ID && (r.RetryAt != nil || !strings.Contains(r.Error, "not tried again")) {
			t.Fatalf("pending retry not cancelled: %+v", r)
		}
	}
	if g.eng.started() != 2 {
		t.Fatalf("containers started: %d", g.eng.started())
	}
}

// skip: a scheduled run while one runs is dropped.
func TestConcurrencySkip(t *testing.T) {
	g := fakeSetup(t, false)
	j := g.job(t, domain.Job{Name: "tick", Schedule: "* * * * *"})
	g.r.scheduledRun("ws", j.ID)
	eventually(t, "the first run starts", func() bool { return g.eng.started() == 1 })
	g.r.scheduledRun("ws", j.ID)
	if n := len(g.runs(t, j)); n != 1 || g.r.Running(j.ID) != 1 {
		t.Fatalf("runs: %d", n)
	}
	if _, ok := g.reasons(t, j)[domain.ReasonSkipped]; !ok {
		t.Fatal("no Skipped event")
	}
	// Manual runs are not subject to the policy.
	if _, err := g.r.Launch(context.Background(), j, "manual", nil); err != nil || g.r.Running(j.ID) != 2 {
		t.Fatalf("manual run beside a scheduled one: %v", err)
	}
}

// queue: one scheduled run waits and starts when the job is free; more
// are dropped while one already waits.
func TestConcurrencyQueue(t *testing.T) {
	g := fakeSetup(t, false)
	j := g.job(t, domain.Job{Name: "tick", Schedule: "* * * * *", Concurrency: domain.ConcurrencyQueue})
	ctx := context.Background()
	g.r.scheduledRun("ws", j.ID)
	eventually(t, "the first run starts", func() bool { return g.eng.started() == 1 })
	g.r.scheduledRun("ws", j.ID)
	g.r.scheduledRun("ws", j.ID)
	if n := len(g.runs(t, j)); n != 1 {
		t.Fatalf("runs while busy: %d", n)
	}
	first := g.runs(t, j)[0]
	if err := g.r.Stop(ctx, j.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the queued run starts", func() bool { return g.eng.started() == 2 })
	if g.r.Running(j.ID) != 1 {
		t.Fatalf("running: %d", g.r.Running(j.ID))
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(g.runs(t, j)); n != 2 {
		t.Fatalf("only one run may wait; runs: %d", n)
	}
	evs := g.reasons(t, j)
	if _, ok := evs[domain.ReasonQueued]; !ok {
		t.Fatalf("events: %+v", evs)
	}
	if _, ok := evs[domain.ReasonSkipped]; !ok {
		t.Fatalf("events: %+v", evs)
	}
}

// Stopping the job by hand (no run named) also drops the scheduled run
// queued behind it.
func TestStopJobDropsQueued(t *testing.T) {
	g := fakeSetup(t, false)
	j := g.job(t, domain.Job{Name: "tick", Schedule: "* * * * *", Concurrency: domain.ConcurrencyQueue})
	g.r.scheduledRun("ws", j.ID)
	eventually(t, "the first run starts", func() bool { return g.eng.started() == 1 })
	g.r.scheduledRun("ws", j.ID)
	if err := g.r.Stop(context.Background(), j.ID, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the run ends", func() bool { return g.r.Running(j.ID) == 0 })
	time.Sleep(80 * time.Millisecond)
	if n := g.eng.started(); n != 1 {
		t.Fatalf("a queued run started after the stop: %d started", n)
	}
}

// replace: the run in progress is stopped and the scheduled one starts.
func TestConcurrencyReplace(t *testing.T) {
	g := fakeSetup(t, false)
	j := g.job(t, domain.Job{Name: "tick", Schedule: "* * * * *", Concurrency: domain.ConcurrencyReplace, Retries: 2})
	g.r.scheduledRun("ws", j.ID)
	eventually(t, "the first run starts", func() bool { return g.eng.started() == 1 })
	g.r.scheduledRun("ws", j.ID)
	eventually(t, "the new run starts", func() bool { return g.eng.started() == 2 })
	runs := g.runs(t, j)
	if len(runs) != 2 || g.r.Running(j.ID) != 1 {
		t.Fatalf("runs: %+v", runs)
	}
	old := runs[1]
	if old.Status != "error" || old.RetryAt != nil {
		t.Fatalf("replaced run: %+v", old)
	}
	if e := g.reasons(t, j)[domain.ReasonKilled]; !strings.Contains(e.Message, "newer scheduled run") {
		t.Fatalf("events: %+v", g.reasons(t, j))
	}
}

// historyLimit bounds the runs kept.
func TestHistoryLimit(t *testing.T) {
	g := fakeSetup(t, false, 0, 0, 0, 0)
	j := g.job(t, domain.Job{Name: "short", HistoryLimit: 2})
	for range 4 {
		if _, err := g.r.Run(context.Background(), j, "manual", nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(g.runs(t, j)); n != 2 {
		t.Fatalf("kept %d runs", n)
	}
}

// Jobs with a schedule are started by it; one nobody can read is refused.
func TestSyncSchedules(t *testing.T) {
	rig := fakeSetup(t, false)
	ctx := context.Background()
	rig.job(t, domain.Job{Name: "nightly", Schedule: "0 3 * * *"})
	rig.job(t, domain.Job{Name: "tokyo", Schedule: "CRON_TZ=Asia/Tokyo 0 3 * * *"})
	rig.job(t, domain.Job{Name: "by-hand"})
	if _, err := rig.st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "odd", Image: "test/app:1", Schedule: "TZ=UTC"}); err == nil {
		t.Fatal("a schedule with only a time zone was saved")
	}
	for range 2 { // the second time adds nothing
		rig.r.Sync(ctx)
		if n := len(rig.r.cron.Entries()); n != 2 {
			t.Fatalf("%d jobs have a schedule, want 2", n)
		}
	}
}
