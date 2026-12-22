package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type serviceRow struct {
	bun.BaseModel `bun:"table:services"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	WorkflowID    string         `bun:",notnull,type:varchar(64),default:''"`
	Name          string         `bun:",notnull,type:varchar(64)"`
	Spec          domain.Service `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

func (r *serviceRow) toDomain() domain.Service {
	s := r.Spec
	s.ID, s.WorkspaceID, s.ProjectID, s.WorkflowID, s.Name = r.ID, r.WorkspaceID, r.ProjectID, r.WorkflowID, r.Name
	s.CreatedAt, s.UpdatedAt = r.CreatedAt, r.UpdatedAt
	return s
}

// SaveService creates or replaces a service (by workspace and name). It
// returns the stored service and whether the desired state changed.
func (s *Store) SaveService(ctx context.Context, svc domain.Service) (domain.Service, bool, error) {
	if err := svc.Normalize(); err != nil {
		return domain.Service{}, false, err
	}
	var out domain.Service
	changed := true
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var cur serviceRow
		var prevSpec *domain.Service
		isNew := false
		err := tx.NewSelect().Model(&cur).Where("workspace_id = ? AND name = ?", svc.WorkspaceID, svc.Name).Scan(ctx)
		t := now()
		switch {
		case errors.Is(err, sql.ErrNoRows):
			svc.ID, svc.CreatedAt, isNew = domain.NewID(), t, true
		case err != nil:
			return err
		default:
			prev := cur.toDomain()
			svc.ID, svc.CreatedAt, svc.CreatedBy = prev.ID, prev.CreatedAt, prev.CreatedBy
			if svc.ProjectID == "" {
				svc.ProjectID = prev.ProjectID
			}
			if svc.RestartedAt == nil && !domain.IsRollback(ctx) {
				svc.RestartedAt = prev.RestartedAt
			}
			if prev.SameDesired(svc) && svc.ProjectID == prev.ProjectID {
				out, changed = prev, false
				return nil
			}
			prevSpec = &prev
		}
		// A change to what the replicas run is a new revision.
		newRevision := prevSpec == nil || prevSpec.TemplateHash() != svc.TemplateHash() || prevSpec.Revision == 0
		if newRevision {
			cur := 0
			if prevSpec != nil {
				cur = prevSpec.Revision
			}
			n, err := nextRevision(ctx, tx, svc.ID, cur)
			if err != nil {
				return err
			}
			svc.Revision = n
		} else {
			svc.Revision = prevSpec.Revision
		}
		if err := claimVolumes(ctx, tx, svc.WorkspaceID, svc.ProjectID, svc.Volumes); err != nil {
			return err
		}
		svc.UpdatedAt = t
		row := serviceRow{ID: svc.ID, WorkspaceID: svc.WorkspaceID, ProjectID: svc.ProjectID, WorkflowID: svc.WorkflowID,
			Name: svc.Name, Spec: svc, CreatedAt: svc.CreatedAt, UpdatedAt: t}
		var err2 error
		if isNew {
			_, err2 = tx.NewInsert().Model(&row).Exec(ctx)
		} else {
			_, err2 = tx.NewUpdate().Model(&row).WherePK().Exec(ctx)
		}
		if err2 != nil {
			return err2
		}
		if err := setCredentialRefs(ctx, tx, svc.WorkspaceID, "application", svc.ID, svc.Name, svc.Connections()); err != nil {
			return err
		}
		if newRevision {
			info, _ := domain.RevisionInfoFrom(ctx)
			if err := recordRevision(ctx, tx, prevSpec, svc, info, t); err != nil {
				return err
			}
		}
		out = row.toDomain()
		return nil
	})
	return out, changed, err
}

// Services lists services: one workspace (or all when empty), optionally one project.
func (s *Store) Services(ctx context.Context, workspaceID, projectID string) ([]domain.Service, error) {
	var rows []serviceRow
	q := s.rd.NewSelect().Model(&rows).Order("name ASC")
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Service, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// Service finds one by id or name.
func (s *Store) Service(ctx context.Context, workspaceID, idOrName string) (domain.Service, error) {
	var r serviceRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Service{}, domain.ErrNotFound
	}
	return r.toDomain(), err
}

// DeleteService removes a service definition; the orchestrator removes its containers.
func (s *Store) DeleteService(ctx context.Context, workspaceID, id string) error {
	res, err := s.db.NewDelete().Model((*serviceRow)(nil)).Where("workspace_id = ? AND id = ?", workspaceID, id).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	if _, err := s.db.NewDelete().Model((*serviceRevisionRow)(nil)).Where("service_id = ?", id).Exec(ctx); err != nil {
		return err
	}
	return clearCredentialRefs(ctx, s.db, id)
}
