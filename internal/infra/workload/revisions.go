package workload

import (
	"capivaraflow/internal/infra/desk"
	"context"
	"fmt"

	"capivaraflow/internal/domain"
)

// Revisions lists an application's kept revisions, newest first.
func (m *Desk) Revisions(ctx context.Context, ws, name string) ([]domain.ServiceRevision, error) {
	svc, err := m.store.Service(ctx, ws, name)
	if err != nil {
		return nil, err
	}
	return m.store.ServiceRevisions(ctx, svc.ID)
}

// Rollback brings back the definition of an older revision of an
// application (to 0: the one before the current), the way `kubectl rollout
// undo` does: it becomes a new revision, replicas and the stopped state stay
// as they are, and the change rolls out like any other. The caller's
// revision info (who) is kept; the source becomes rollback.
func (m *Desk) Rollback(ctx context.Context, ws, name string, to int) (domain.Service, domain.ServiceRevision, error) {
	if m.orch == nil {
		return domain.Service{}, domain.ServiceRevision{}, desk.ErrUnavailable
	}
	svc, err := m.store.Service(ctx, ws, name)
	if err != nil {
		return svc, domain.ServiceRevision{}, err
	}
	list, err := m.store.ServiceRevisions(ctx, svc.ID)
	if err != nil {
		return svc, domain.ServiceRevision{}, err
	}
	var target *domain.ServiceRevision
	for i := range list { // newest first
		r := &list[i]
		if (to == 0 && r.Number < svc.Revision) || (to != 0 && r.Number == to) {
			target = r
			break
		}
	}
	switch {
	case target == nil && to == 0:
		return svc, domain.ServiceRevision{}, domain.Invalid("revision", "there is no earlier revision to go back to")
	case target == nil:
		return svc, domain.ServiceRevision{}, domain.Invalid("revision", fmt.Sprintf("the container %s has no version %d (only the last %d are kept)", svc.Name, to, domain.RevisionsKept))
	case target.Number == svc.Revision:
		return svc, domain.ServiceRevision{}, domain.Invalid("revision", fmt.Sprintf("version %d is the current one", to))
	}
	info, _ := domain.RevisionInfoFrom(ctx)
	info.Source, info.RestoredFrom, info.Reason, info.ImageID = domain.RevisionRollback, target.Number, "", target.ImageID
	out, _, err := m.SaveService(domain.WithRevisionInfo(ctx, info), svc.FromRevision(target.Spec))
	return out, *target, err
}

// withSource marks the changes made with ctx as coming from source, unless
// the caller already said where they come from.
func withSource(ctx context.Context, source, actor string) context.Context {
	if _, ok := domain.RevisionInfoFrom(ctx); ok {
		return ctx
	}
	return domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: source, Actor: actor})
}
