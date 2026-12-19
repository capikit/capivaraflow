package orchestrator

import (
	"context"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// With the recreate strategy the old copy goes before the new one starts.
func TestRecreateStrategy(t *testing.T) {
	o, eng, _ := setup(t)
	ctx := context.Background()
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "one", Image: "test/app:1", Replicas: 1,
		Command: []string{"/bin/app", "trap", "15", "0"}, Strategy: domain.StrategyRecreate}
	saved, _, err := o.Apply(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	st, err := o.WaitReady(wctx, saved)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	first := st.Replicas[0].ID
	saved.Env = map[string]string{"V": "2"}
	saved, _, err = o.Apply(ctx, saved)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the copy to be replaced", func() bool {
		s := o.Status(saved)
		return s.Ready == 1 && len(s.Replicas) == 1 && s.Replicas[0].ID != first
	})
	if _, err := eng.Inspect(ctx, first); err == nil {
		if info, _ := eng.Inspect(ctx, first); info.State == "running" {
			t.Fatal("the old copy still runs")
		}
	}
}
