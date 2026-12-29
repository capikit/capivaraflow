package infra

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
)

// Whoever restarts a container waits until its new version works, or hears
// why it was refused and what the program wrote.
func TestSettle(t *testing.T) {
	m := workloadManager(t)
	orchestrator.CrashLoopRestarts = 1
	t.Cleanup(func() { orchestrator.CrashLoopRestarts = 3 })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	act := func(action string) {
		t.Helper()
		if _, err := m.Act(ctx, "ws", "container", "api", action, nil, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	change := func(spec map[string]any) {
		t.Helper()
		if _, err := m.Edit(ctx, "ws", "container", "api", objOf("container", "api", spec), Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	works := func(what string) {
		t.Helper()
		o, err := m.Settle(ctx, "ws", "api")
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if st := o.Status.Details.(domain.ServiceStatus); o.Status.State != resource.StateReady || st.Ready != 1 || len(st.Replicas) == 0 || !st.Replicas[0].Current {
			t.Fatalf("%s: settled too soon: %+v", what, o.Status)
		}
	}
	refused := func(what string, says ...string) {
		t.Helper()
		_, err := m.Settle(ctx, "ws", "api")
		for _, s := range says {
			if err == nil || !strings.Contains(err.Error(), s) {
				t.Fatalf("%s: %v, want %q", what, err, s)
			}
		}
	}
	api := objOf("container", "api", serveSpec(nil))
	api.Labels = map[string]string{"app": "api"}
	if _, err := m.Create(ctx, "ws", api, Opts{}); err != nil {
		t.Fatal(err)
	}
	works("a new one")
	act("restart")
	works("restarted")

	broken := map[string]any{"command": []any{"/bin/app", "serve", "nowhere"}}
	change(broken)
	refused("a broken version", `container "api": version 3 was refused: the program ended (exit code 2): `, "(version 2 is back in its place)", "\n", "nowhere")

	// The version before works, and is told apart from the one refused.
	works("the version before") // what was refused is old news
	var w Why
	waitFor(t, "the version before to answer", 20*time.Second, func() bool {
		w, _ = m.Why(ctx, "ws", "container", "api")
		return w.Works
	})
	if r := w.Refused; walk(w) != "domain=note copies=ok" || w.Reason != nil || r == nil || r.Version != 3 || r.Back != 2 || r.Now != 4 ||
		r.Reason.Code != "reason.ended" || !strings.Contains(strings.Join(r.Lines, "\n"), "nowhere") {
		t.Errorf("after an update that was undone: %s %+v %+v", walk(w), w.Reason, r)
	}

	// With nothing to go back to by itself, it stays refused; turned off and
	// on again, it is still broken, and that is said again.
	broken["autoRollback"] = false
	change(broken)
	refused("one that stays", "version 5 was refused: the program ended (exit code 2)")
	// The version before still answers visitors, and what is wrong with this
	// one is told apart from that.
	if w, err := m.Why(ctx, "ws", "container", "api"); err != nil || !w.Works || walk(w) != "domain=note copies=ok" || w.Path[1].Code != "copies.before" ||
		w.Refused != nil || w.Reason == nil || w.Reason.Code != "reason.ended" || !strings.Contains(strings.Join(w.Lines, "\n"), "nowhere") {
		t.Errorf("one that stays refused: %+v %v", w, err)
	}
	// However they come in: by its own name, or by a service of one's own.
	if _, err := m.Create(ctx, "ws", objOf("service", "front", map[string]any{"match": map[string]any{"app": "api"}, "ports": []any{map[string]any{"port": 80, "targetPort": 8080}}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api", "front"} {
		if o, err := m.Get(ctx, "ws", "service", name); err != nil || o.Status.State != resource.StateReady || !strings.Contains(o.Status.Summary, "1 ready") {
			t.Errorf("service %s: %+v %v", name, o.Status, err)
		}
		if n, ok := m.Workloads().Answering(ctx, "ws", name); !ok || n != 1 {
			t.Errorf("%s: %d answer", name, n)
		}
	}
	if c, err := m.Workloads().DialService(ctx, "ws", "front", 80); err != nil {
		t.Errorf("through a service: %v", err)
	} else {
		c.Close()
	}
	act("stop")
	if o, err := m.Settle(ctx, "ws", "api"); err != nil || o.Status.State != resource.StateStopped {
		t.Fatalf("turned off: %+v %v", o.Status, err)
	}
	act("start")
	refused("turned on again", `container "api" does not work: the program ended (exit code 2)`)

	short, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	change(map[string]any{"command": []any{"/bin/app", "serve", "8080"}, "health": map[string]any{"readiness": map[string]any{"command": []any{"/bin/app", "exists", "/never"}}}})
	if _, err := m.Settle(short, "ws", "api"); err == nil || !strings.Contains(err.Error(), "did not get ready in the time there was") {
		t.Errorf("out of time: %v", err)
	}
	if _, err := m.Settle(ctx, "ws", "nobody"); err == nil {
		t.Error("one that does not exist settled")
	}
}

// Why a version was refused is read from what the orchestrator recorded,
// also by servers before this one.
func TestRefusedIn(t *testing.T) {
	lines := []string{"starting", "no such table"}
	for reason, want := range map[string]string{
		"version 5: its copies kept crashing (3 restarts): copies keep stopping (last exit code 1, 3 restarts in a row)":                "the program ended (exit code 1): no such table",
		"version 5: its copies kept crashing (3 restarts) (copies keep stopping (last exit code 1, 3 restarts in a row); see the logs)": "the program ended (exit code 1): no such table",
		"version 5: no copy became ready within 10m0s: image example.com/api:9 not found":                                               "image example.com/api:9 not found",
		"version 5: no copy became ready within 10m0s":                                                                                  "no copy was ready within 10m0s",
		"version 5: its copies kept crashing (3 restarts)":                                                                              "its copies kept crashing (3 restarts)",
		"something this version does not know how to take apart":                                                                        "something this version does not know how to take apart",
	} {
		r := refusedIn(&domain.RolloutStatus{Revision: 6, State: domain.RolloutRolledBack, RestoredFrom: 4, Refused: 5, Reason: reason, Lines: lines})
		if r == nil || r.Reason.Text != want || r.Version != 5 || r.Back != 4 || r.Now != 6 || len(r.Lines) != 2 {
			t.Errorf("%s:\n%+v", reason, r)
		}
	}
	for _, ro := range []*domain.RolloutStatus{nil, {State: domain.RolloutComplete}, {State: domain.RolloutProgressing}} {
		if r := refusedIn(ro); r != nil {
			t.Errorf("%+v: %+v", ro, r)
		}
	}
	// The server was started again since: what it wrote is not known.
	if r := refusedIn(&domain.RolloutStatus{State: domain.RolloutRolledBack, Reason: "version 5: its copies kept crashing (3 restarts): copies keep stopping (last exit code 1, 3 restarts in a row)"}); r.Reason.Text != "the program ended (exit code 1)" {
		t.Errorf("with its lines gone: %q", r.Reason.Text)
	}
	if r := refusedIn(&domain.RolloutStatus{Revision: 5, State: domain.RolloutFailed, Refused: 5}); r == nil || r.Back != 0 || r.Now != 0 {
		t.Errorf("none brought back: %+v", r)
	}
}
