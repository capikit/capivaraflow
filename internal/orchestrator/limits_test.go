package orchestrator

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// New memory and CPU limits reach running copies without replacing them;
// a paused copy is left paused, not restarted.
func TestLiveLimitsAndPause(t *testing.T) {
	o, eng, _ := setup(t)
	ctx := context.Background()
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "lim", Image: "test/app:1", Replicas: 1, MemoryMB: 64}
	applied, _, err := o.Apply(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	st, err := o.WaitReady(wctx, applied)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	id := st.Replicas[0].ID
	if info, _ := eng.Inspect(ctx, id); info.Labels[container.LabelLimits] != "64/0" {
		t.Fatalf("limits label: %v", info.Labels)
	}

	svc.MemoryMB, svc.CPUs = 128, 0.5
	if _, changed, err := o.Apply(ctx, svc); err != nil || !changed {
		t.Fatalf("apply limits: %v %v", changed, err)
	}
	waitFor(t, "the limits to be tried", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.limits[id] == "128/0.5"
	})
	time.Sleep(3 * o.every)
	if s := o.Status(applied); len(s.Replicas) != 1 || s.Replicas[0].ID != id {
		t.Fatalf("a limits change replaced the copy: %+v", s.Replicas)
	}
	if ctrl, ok := o.Controller(); !ok || ctrl == nil {
		t.Fatal("the built-in engine is a controller")
	}

	if err := eng.Pause(ctx, id); err != nil {
		if strings.Contains(os.Getenv("CAPIVARAFLOW_TEST_REQUIRE"), "limits") {
			t.Fatal(err)
		}
		t.Logf("no cgroups here, pause not tried: %v", err)
		return
	}
	time.Sleep(3 * o.every)
	if info, _ := eng.Inspect(ctx, id); info.State != container.StatePaused {
		t.Fatalf("a paused copy was touched: %s", info.State)
	}
	if err := eng.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
}
