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
		{map[string]any{"signal": "HUP", "pod": "other"}, "no running pod"},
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
