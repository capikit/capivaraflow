package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// rolloutOf reads the application again (its revision changes) and returns
// its rollout status.
func rolloutOf(t *testing.T, o *Orchestrator, name string) (domain.Service, *domain.RolloutStatus) {
	t.Helper()
	svc, err := o.Get(context.Background(), "ws", name)
	if err != nil {
		t.Fatal(err)
	}
	return svc, o.Status(svc).Rollout
}

// startGood applies a first revision that becomes ready and waits until its
// rollout completes.
func startGood(t *testing.T, o *Orchestrator, name string) domain.Service {
	t.Helper()
	ctx := domain.WithRevisionInfo(context.Background(), domain.RevisionInfo{Source: domain.RevisionYAML, Actor: "u1"})
	v1, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: name, Image: "test/app:1", Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v1.Revision != 1 {
		t.Fatalf("first revision: %d", v1.Revision)
	}
	waitFor(t, "revision 1 to complete", func() bool {
		_, ro := rolloutOf(t, o, name)
		return ro != nil && ro.State == domain.RolloutComplete
	})
	return v1
}

// waitLong is waitFor with a longer deadline, for crash backoffs.
func waitLong(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// hearsay asks how a version is doing while it is being given up on.
type hearsay struct {
	*store.Store
	o     *Orchestrator
	heard chan string
}

func (h hearsay) SetRevisionState(ctx context.Context, service string, number int, state, reason string) error {
	if state == domain.RolloutFailed {
		if svc, err := h.o.Get(ctx, "ws", "web"); err == nil {
			h.heard <- h.o.Status(svc).Rollout.State
		}
	}
	return h.Store.SetRevisionState(ctx, service, number, state, reason)
}

// An update whose new replica never becomes ready fails at its progress
// deadline and goes back to the last revision that completed: the old
// replica is kept (it matches again), the new one retired, and the rollback
// is a new revision that says why, audited.
func TestRolloutDeadlineRollsBack(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	heard := make(chan string, 4)
	o, eng, st := setup(t, func(o *Orchestrator) { o.store = hearsay{o.store.(*store.Store), o, heard} })
	ctx := context.Background()
	v1 := startGood(t, o, "web")
	old := o.Status(v1).Replicas[0].ID

	v2 := v1
	v2.Command = []string{"/bin/app", "serve", "8081"}
	v2.Health = &domain.ServiceHealth{Readiness: &domain.Probe{Command: []string{"/bin/app", "exists", "/never"}, PeriodSec: 1}}
	v2.ProgressDeadlineSec = 2
	v2, _, err := o.Apply(domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionForm, Actor: "u1"}), v2)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Revision != 2 {
		t.Fatalf("second revision: %d", v2.Revision)
	}
	waitLong(t, "the automatic rollback", func() bool {
		_, ro := rolloutOf(t, o, "web")
		return ro != nil && ro.State == domain.RolloutRolledBack
	})
	// Nobody heard that it failed before the version before was on its way
	// back: whoever waits for the update hears both at once.
	if state := <-heard; state != domain.RolloutProgressing {
		t.Errorf("told too soon: %s", state)
	}
	cur, ro := rolloutOf(t, o, "web")
	if cur.Revision != 3 || ro.RestoredFrom != 1 || ro.Refused != 2 || !strings.Contains(ro.Reason, "version 2") || cur.Health != nil ||
		len(cur.Command) != 0 || cur.ProgressDeadlineSec != 2 {
		t.Fatalf("after rollback: rev %d %+v %+v", cur.Revision, ro, cur)
	}
	waitFor(t, "the failed replica to go", func() bool {
		s := o.Status(cur)
		return len(s.Replicas) == 1 && s.Replicas[0].Current && s.Ready == 1
	})
	if id := o.Status(cur).Replicas[0].ID; id != old {
		t.Fatalf("the old replica was replaced: %s, was %s", id, old)
	}
	list, _ := eng.List(ctx, map[string]string{LabelService: cur.ID}, true)
	if len(list) != 1 {
		t.Fatalf("containers: %+v", list)
	}

	revs, err := st.ServiceRevisions(ctx, cur.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Revision 1 became 3 (one entry per definition, like a ReplicaSet).
	if len(revs) != 2 || revs[0].Number != 3 || revs[0].Source != domain.RevisionAutoRollback || revs[0].RestoredFrom != 1 ||
		revs[1].Number != 2 || revs[1].State != domain.RolloutFailed || revs[1].Source != domain.RevisionForm ||
		strings.Join(revs[1].Changes, ",") != "command,health" {
		t.Fatalf("revisions: %+v", revs)
	}
	waitFor(t, "revision 3 to complete", func() bool {
		r, _ := st.ServiceRevision(ctx, cur.ID, 3)
		return r.State == domain.RolloutComplete
	})
	evs, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ActionPrefix: "infra.service.rollout.rolled-back"})
	if len(evs) != 1 {
		t.Fatalf("audit: %+v", evs)
	}
}

// An update whose new replicas keep crashing fails before its deadline;
// with auto_rollback off it stays failed and is not undone.
func TestRolloutCrashLoop(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, _, st := setup(t)
	ctx := context.Background()
	v1 := startGood(t, o, "api")
	off := false
	v2 := v1
	v2.Command = []string{"/bin/app", "serve", "nowhere"}
	v2.AutoRollback = &off
	v2, _, err := o.Apply(ctx, v2)
	if err != nil {
		t.Fatal(err)
	}
	waitLong(t, "the rollout to fail", func() bool {
		_, ro := rolloutOf(t, o, "api")
		return ro != nil && ro.State == domain.RolloutFailed
	})
	cur, ro := rolloutOf(t, o, "api")
	if cur.Revision != 2 || ro.Refused != 2 || !strings.Contains(ro.Reason, "kept crashing") {
		t.Fatalf("after the crash loop: rev %d %+v", cur.Revision, ro)
	}
	// What the copy that crashed wrote is kept, not the good one's lines.
	waitFor(t, "its last lines", func() bool { _, ro = rolloutOf(t, o, "api"); return len(ro.Lines) > 0 })
	if all := strings.Join(ro.Lines, "\n"); !strings.Contains(all, "nowhere") {
		t.Fatalf("lines: %q", ro.Lines)
	}
	// The old replica still serves: the update never got a ready replica.
	if s := o.Status(cur); s.Ready != 0 || len(s.Replicas) != 2 {
		t.Fatalf("status: %+v", s)
	}
	// The row is written right after the state is known: wait for it.
	waitLong(t, "revision 2 to be recorded as failed", func() bool {
		r, _ := st.ServiceRevision(ctx, cur.ID, 2)
		return r.State == domain.RolloutFailed
	})
	r, _ := st.ServiceRevision(ctx, cur.ID, 2)
	if r.Source != domain.RevisionAPI {
		t.Fatalf("revision 2: %+v", r)
	}
	time.Sleep(time.Second)
	if again, _ := rolloutOf(t, o, "api"); again.Revision != 2 {
		t.Fatalf("rolled back with auto_rollback off: %d", again.Revision)
	}
}

// A revision still rolling out when a newer one comes says it was
// replaced, instead of staying "progressing" forever.
func TestRolloutReplacedRevision(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, _, st := setup(t)
	ctx := context.Background()
	v1 := startGood(t, o, "web")

	v2 := v1
	v2.Command = []string{"/bin/app", "serve", "8081"}
	v2.Health = &domain.ServiceHealth{Readiness: &domain.Probe{Command: []string{"/bin/app", "exists", "/never"}, PeriodSec: 1}}
	v2, _, err := o.Apply(ctx, v2)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "revision 2 to be seen", func() bool {
		_, ro := rolloutOf(t, o, "web")
		return ro != nil && ro.Revision == 2 && ro.State == domain.RolloutProgressing
	})
	time.Sleep(300 * time.Millisecond) // a pass has tracked it
	v3 := v2
	v3.Health = nil
	v3.Command = []string{"/bin/app", "serve", "8082"}
	if _, _, err := o.Apply(ctx, v3); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "revision 2 to be marked replaced", func() bool {
		r, _ := st.ServiceRevision(ctx, v1.ID, 2)
		return r.State == domain.RolloutReplaced
	})
}

// A program that keeps ending writes the same each time: once is enough.
func TestLinesOfOneTime(t *testing.T) {
	for in, want := range map[string]string{
		"":                "",
		"a":               "a",
		"a a a":           "a",
		"b c a b c a b c": "a b c",
		"c a b c":         "a b c",
		"a b c":           "a b c",
		"a b a c":         "a b a c",
	} {
		if got := strings.Join(once(strings.Fields(in)), " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
