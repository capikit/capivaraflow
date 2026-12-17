package jobs

import (
	"context"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// Runs record Started and how they ended: Succeeded, Failed, TimedOut or
// Killed; a job failing the same way again is one event with a count.
func TestRunEvents(t *testing.T) {
	r, st := setup(t)
	rec := events.New(st, nil)
	r.UseEvents(rec)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	save := func(j domain.Job) domain.Job {
		j.WorkspaceID, j.Image = "ws", containertest.Image
		out, err := st.SaveJob(ctx, j)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	byReason := func(j domain.Job) map[string]domain.InfraEvent {
		list, err := rec.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws", Kind: domain.EventKindJob, ObjectID: j.ID})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]domain.InfraEvent{}
		for _, e := range list {
			out[e.Reason] = e
		}
		return out
	}

	ok := save(domain.Job{Name: "ok", Command: []string{"/bin/app", "echo", "hi"}})
	if _, err := r.Run(ctx, ok, "manual", nil); err != nil {
		t.Fatal(err)
	}
	evs := byReason(ok)
	if evs[domain.ReasonStarted].Message != "Started a run (manual)" || evs[domain.ReasonSucceeded].Type != domain.EventNormal {
		t.Fatalf("success: %+v", evs)
	}

	bad := save(domain.Job{Name: "bad", Command: []string{"/bin/app", "exit"}})
	for range 2 {
		if _, err := r.Run(ctx, bad, "schedule", nil); err != nil {
			t.Fatal(err)
		}
	}
	if e := byReason(bad)[domain.ReasonFailed]; e.Type != domain.EventWarning || e.Count != 2 || e.Message != "Run failed: exited with code 7" {
		t.Fatalf("failed: %+v", e)
	}

	slow := save(domain.Job{Name: "slow", TimeoutSec: 1, Command: []string{"/bin/app", "serve", "9000"}})
	if _, err := r.Run(ctx, slow, "manual", nil); err != nil {
		t.Fatal(err)
	}
	if e := byReason(slow)[domain.ReasonTimedOut]; e.Type != domain.EventWarning {
		t.Fatalf("timed out: %+v", byReason(slow))
	}

	long := save(domain.Job{Name: "long", Command: []string{"/bin/app", "serve", "9001"}})
	run, err := r.Launch(ctx, long, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for r.Stop(ctx, long.ID, run.ID) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the run never started")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for time.Now().Before(deadline.Add(10 * time.Second)) {
		if _, ok := byReason(long)[domain.ReasonKilled]; ok {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("stopped by hand: %+v", byReason(long))
}
