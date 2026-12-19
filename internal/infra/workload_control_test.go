package infra

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// Pods are signalled, paused and resumed through the catalog's actions.
func TestWorkloadControls(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "10", "21"}, "restart": "never"}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "ctl", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "pod", "ctl", resource.StateReady)

	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "needs signal"},
		{map[string]any{"signal": "NOPE"}, "signal"},
		{map[string]any{"signal": "HUP", "pod": "other"}, "no pod"},
	} {
		if _, err := m.Act(ctx, ws, "pod", "ctl", "signal", c.args, Opts{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("signal %v: %v", c.args, err)
		}
	}
	if out, err := m.Act(ctx, ws, "pod", "ctl", "signal", map[string]any{"signal": "usr1"}, Opts{DryRun: true}); err != nil || out == nil {
		t.Fatalf("dry run: %v %v", out, err)
	}

	// Pause needs the server's cgroups; without them it says why.
	if _, err := m.Act(ctx, ws, "pod", "ctl", "pause", nil, Opts{}); err == nil {
		o := waitState(t, m, ws, "pod", "ctl", resource.StateProgressing)
		if o.Status.Reason != "Paused" {
			t.Fatalf("paused status: %+v", o.Status)
		}
		if out, err := m.Act(ctx, ws, "pod", "ctl", "pause", nil, Opts{}); err != nil || !strings.Contains(out.(map[string]any)["message"].(string), "already") {
			t.Fatalf("second pause: %v %v", out, err)
		}
		if _, err := m.Act(ctx, ws, "pod", "ctl", "resume", nil, Opts{}); err != nil {
			t.Fatal(err)
		}
		waitState(t, m, ws, "pod", "ctl", resource.StateReady)
	} else if !strings.Contains(err.Error(), "cgroup") || !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("pause: %v", err)
	}

	out, err := m.Act(ctx, ws, "pod", "ctl", "signal", map[string]any{"signal": "SIGUSR1"}, Opts{})
	if err != nil || !strings.Contains(out.(map[string]any)["message"].(string), "got SIGUSR1") {
		t.Fatalf("signal: %v %v", out, err)
	}
	waitFor(t, "the pod to end", 30*time.Second, func() bool {
		_, err := m.Act(ctx, ws, "pod", "ctl", "resume", nil, Opts{})
		return err != nil && strings.Contains(err.Error(), "no running pod")
	})
}

// A pod that is not restarted says how it ended: well (exit 0) or with an
// error; a deployment with 0 replicas is changed with edit, not started.
func TestWorkloadEnds(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	for _, c := range []struct {
		name  string
		cmd   []any
		state string
		why   string
	}{
		{"fine", []any{"/bin/app", "echo", "hi"}, resource.StateStopped, "Completed"},
		{"bad", []any{"/bin/app", "exit"}, resource.StateFailed, "Ended"},
		{"awful", []any{"/bin/app", "exit"}, resource.StateFailed, "Ended"},
	} {
		spec := map[string]any{"image": containertest.Image, "command": c.cmd, "restart": "never"}
		if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: c.name, Spec: spec}, Opts{}); err != nil {
			t.Fatal(err)
		}
		o := waitState(t, m, ws, "pod", c.name, c.state)
		if o.Status.Reason != c.why {
			t.Fatalf("%s: %+v", c.name, o.Status)
		}
	}
	// A pod that ended has nothing to pause or signal.
	for _, c := range []struct {
		action string
		args   map[string]any
		want   string
	}{
		{"signal", map[string]any{"signal": "HUP"}, "no running pod that is not paused"},
		{"pause", nil, "no running pod"},
		{"signal", map[string]any{"signal": "HUP", "pod": "ghost"}, "no pod"},
	} {
		if _, err := m.Act(ctx, ws, "pod", "fine", c.action, c.args, Opts{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s an ended pod: %v", c.action, err)
		}
	}
	if st := m.Orch.Status(mustService(t, m, ws, "fine")); len(st.Replicas) > 0 {
		pod := st.Replicas[0].Name
		if _, err := m.Act(ctx, ws, "pod", "fine", "signal", map[string]any{"signal": "HUP", "pod": pod}, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "is not running") {
			t.Fatalf("signal an ended replica: %v", err)
		}
	}
	// The overview lists both, by name.
	sum, err := m.Summary(ctx, ws)
	if err != nil || len(sum.Failed) != 2 || sum.Failed[0].Name != "awful" || sum.Failed[1].Name != "bad" || sum.Kinds["pod"].Bad != 2 || sum.Containers.Off == 0 {
		t.Fatalf("summary: %+v %v", sum, err)
	}
	bad, _ := m.Get(ctx, ws, "pod", "bad")
	if !strings.Contains(bad.Status.Message+bad.Status.Summary, "7") {
		t.Fatalf("the exit code is said: %+v", bad.Status)
	}

	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "replicas": 0}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "none", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"start", "restart"} {
		if _, err := m.Act(ctx, ws, "deployment", "none", a, nil, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "0 replicas") {
			t.Fatalf("%s with 0 replicas: %v", a, err)
		}
	}
}

func mustService(t *testing.T, m *Manager, ws, name string) domain.Service {
	t.Helper()
	s, err := m.Orch.Get(context.Background(), ws, name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
