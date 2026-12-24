package jobs

import (
	"context"
	"slices"
	"sync"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

type leftEngine struct {
	*fakeEngine
	mu      sync.Mutex
	list    []container.Info
	removed []string
}

func (e *leftEngine) List(context.Context, map[string]string, bool) ([]container.Info, error) {
	return e.list, nil
}

func (e *leftEngine) Remove(_ context.Context, id string, _ bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removed = append(e.removed, id)
	return nil
}

// A start removes the containers of runs that were cut, and only its own.
func TestStartRemovesCutRuns(t *testing.T) {
	g := fakeSetup(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j, err := g.st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "nightly", Image: "test/app:1"})
	if err != nil {
		t.Fatal(err)
	}
	e := &leftEngine{fakeEngine: g.eng, list: []container.Info{
		{ID: "mine", Labels: map[string]string{LabelJob: j.ID}},
		{ID: "other", Labels: map[string]string{LabelJob: "of another server"}},
		{ID: "none"},
	}}
	g.r.eng = e
	g.r.Start(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !slices.Equal(e.removed, []string{"mine"}) {
		t.Errorf("removed %v", e.removed)
	}
}
