package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"capivaraflow/internal/api"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

// runFiles applies the YAML files of running workflows through the server's
// own API, the way capi apply does: a step changes what the person it acts
// as may change by hand now, checked, refused and audited in one place.
type runFiles struct {
	store *store.Store
	once  sync.Once
	ready chan struct{} // closed once srv is set
	srv   *api.Server
}

func newRunFiles(st *store.Store) *runFiles { return &runFiles{store: st, ready: make(chan struct{})} }

// serve gives it the API. The engine starts first (runs left waiting go on
// while the server starts), so a step may ask a little before.
func (f *runFiles) serve(srv *api.Server) {
	f.once.Do(func() { f.srv = srv; close(f.ready) })
}

// startWait is how long a step waits for the API while the server starts.
const startWait = time.Minute

func (f *runFiles) Apply(ctx context.Context, as engine.Acting, files []nodes.File, opt nodes.FilesOpts) ([]nodes.Applied, error) {
	select {
	case <-f.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(startWait):
		return nil, domain.ErrUnavailable
	}
	person, err := f.person(ctx, as)
	if err != nil {
		return nil, err
	}
	run := api.Run{WorkflowID: as.WorkflowID, ExecutionID: as.ExecutionID, Step: as.Step, Callers: as.Callers,
		Secrets: opt.Secrets, Assistant: as.Assistant}
	return ctl.ApplyFiles(ctx, ctl.NewInProcess(as.WorkspaceID, f.srv.InProcessRun(person, run)), files, opt.DryRun)
}

// person is who the step acts as, as they are now. The API checks their
// role on every request; here is said why, in the words of a workflow, when
// they may change nothing any more.
func (f *runFiles) person(ctx context.Context, as engine.Acting) (domain.User, error) {
	what, again := "is testing this workflow", ""
	if as.Publisher {
		what, again = "published this workflow", ": someone who may change it publishes the workflow again"
	}
	u, err := f.store.UserByID(ctx, as.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return u, fmt.Errorf("the person who %s has no account here any more%s", what, again)
	}
	if err != nil {
		return u, err
	}
	role, err := f.store.MemberRole(ctx, as.WorkspaceID, u.ID)
	switch {
	case err != nil && !errors.Is(err, domain.ErrNotFound):
		return u, err
	case err != nil || u.Disabled():
		return u, fmt.Errorf("%s, who %s, is not in this workspace any more%s", u.Name, what, again)
	case !role.Can(domain.ActEdit):
		return u, fmt.Errorf("%s, who %s, may not change this workspace%s", u.Name, what, again)
	}
	return u, nil
}
