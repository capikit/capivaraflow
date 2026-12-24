package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// A copy's helpers run with it; a helper image another workspace built is
// refused, as the main image would be.
func TestServiceHelpers(t *testing.T) {
	o, eng, _ := setup(t)
	ctx := context.Background()
	plan, err := build.ParseDockerfile([]byte("FROM test/app:1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Build(ctx, container.BuildRequest{Plan: plan, Tag: "local/mine:1", Scope: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	helper := []domain.Helper{{Name: "side", Image: "local/mine:1", Command: []string{"/bin/app", "serve", "9090"}}}

	theirs, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws-b", ProjectID: "p", Name: "theirs", Image: "test/app:1", Replicas: 1, Helpers: helper})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the helper image to be refused", func() bool {
		return strings.Contains(o.Status(theirs).LastError, "helper side")
	})
	if s := o.Status(theirs); s.Ready != 0 {
		t.Fatalf("ran with another workspace's image: %+v", s)
	}

	mine, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws-a", ProjectID: "p", Name: "mine", Image: "test/app:1", Replicas: 1,
		Command: []string{"/bin/app", "trap", "15", "0"}, Helpers: helper})
	if err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	st, err := o.WaitReady(wctx, mine)
	cancel()
	if err != nil {
		t.Fatalf("%v %+v", err, o.Status(mine))
	}
	waitFor(t, "the helper's output", func() bool {
		lines, _ := eng.Logs(ctx, st.Replicas[0].ID, 0)
		for _, l := range lines {
			if strings.Contains(l.Text, "[side] listening") {
				return true
			}
		}
		return false
	})
}
