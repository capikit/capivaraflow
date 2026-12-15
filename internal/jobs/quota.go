package jobs

import (
	"context"

	"capivaraflow/internal/domain"
)

// quotaStore is implemented by stores that keep workspace quotas.
type quotaStore interface {
	Quota(ctx context.Context, ws string) (domain.Quota, error)
	Services(ctx context.Context, workspaceID, projectID string) ([]domain.Service, error)
}

type jobUse struct {
	ws  string
	use domain.Usage
}

// admit reserves a run's share of its workspace's quota: the applications
// plus the runs in progress plus this one must fit (each run counts as one
// replica). A run that does not fit fails at once with the reason; with
// retries it is tried again after the back-off. release gives it back.
func (r *Runner) admit(ctx context.Context, j domain.Job, runID string) (release func(), err error) {
	release = func() {}
	qs, ok := r.store.(quotaStore)
	if !ok {
		return release, nil
	}
	q, err := qs.Quota(ctx, j.WorkspaceID)
	if err != nil || q.Empty() {
		return release, err
	}
	svcs, err := qs.Services(ctx, j.WorkspaceID, "")
	if err != nil {
		return release, err
	}
	var apps domain.Usage
	for _, s := range svcs {
		apps = apps.Add(domain.ServiceUsage(s))
	}
	mine := domain.Usage{CPUs: j.CPUs, MemoryMB: j.MemoryMB, Replicas: 1}
	r.mu.Lock()
	defer r.mu.Unlock()
	before := apps
	for _, u := range r.inUse {
		if u.ws == j.WorkspaceID {
			before = before.Add(u.use)
		}
	}
	if err := q.Allow(before, before.Add(mine)); err != nil {
		return release, err
	}
	if r.inUse == nil {
		r.inUse = map[string]jobUse{}
	}
	r.inUse[runID] = jobUse{ws: j.WorkspaceID, use: mine}
	return func() {
		r.mu.Lock()
		delete(r.inUse, runID)
		r.mu.Unlock()
	}, nil
}
