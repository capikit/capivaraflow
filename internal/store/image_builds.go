package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type imageBuildRow struct {
	bun.BaseModel `bun:"table:image_builds"`
	ID            string            `bun:",pk,type:varchar(64)"`
	WorkspaceID   string            `bun:",notnull,type:varchar(64)"`
	ProjectID     string            `bun:",notnull,type:varchar(64),default:''"`
	Name          string            `bun:",notnull,type:varchar(64)"`
	Spec          domain.ImageBuild `bun:",type:json"`
	CreatedAt     time.Time         `bun:",notnull"`
	UpdatedAt     time.Time         `bun:",notnull"`
}

func (r *imageBuildRow) toDomain() domain.ImageBuild {
	b := r.Spec
	b.ID, b.WorkspaceID, b.ProjectID, b.Name = r.ID, r.WorkspaceID, r.ProjectID, r.Name
	b.CreatedAt, b.UpdatedAt = r.CreatedAt, r.UpdatedAt
	return b
}

// SaveImageBuild creates or replaces an image definition (by name). The
// build outcome is kept unless the caller sets it.
func (s *Store) SaveImageBuild(ctx context.Context, b domain.ImageBuild) (domain.ImageBuild, error) {
	if err := b.Normalize(); err != nil {
		return domain.ImageBuild{}, err
	}
	var out domain.ImageBuild
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var cur imageBuildRow
		err := tx.NewSelect().Model(&cur).Where("name = ?", b.Name).Scan(ctx)
		t := now()
		isNew := errors.Is(err, sql.ErrNoRows)
		switch {
		case isNew:
			b.ID, b.CreatedAt = domain.NewID(), t
		case err != nil:
			return err
		case cur.WorkspaceID != b.WorkspaceID:
			return domain.Invalid("name", fmt.Sprintf("another workspace already builds an image named %s", b.Name))
		default:
			b.ID, b.CreatedAt, b.CreatedBy = cur.ID, cur.CreatedAt, cur.Spec.CreatedBy
			if b.ProjectID == "" {
				b.ProjectID = cur.ProjectID
			}
		}
		b.UpdatedAt = t
		row := imageBuildRow{ID: b.ID, WorkspaceID: b.WorkspaceID, ProjectID: b.ProjectID, Name: b.Name, Spec: b, CreatedAt: b.CreatedAt, UpdatedAt: t}
		if isNew {
			_, err = tx.NewInsert().Model(&row).Exec(ctx)
		} else {
			_, err = tx.NewUpdate().Model(&row).WherePK().Exec(ctx)
		}
		out = row.toDomain()
		return err
	})
	return out, err
}

// ImageBuilds lists the image definitions of a workspace (all when empty).
func (s *Store) ImageBuilds(ctx context.Context, workspaceID string) ([]domain.ImageBuild, error) {
	var rows []imageBuildRow
	q := s.rd.NewSelect().Model(&rows).Order("name ASC")
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.ImageBuild, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// ImageBuild finds one by id or name.
func (s *Store) ImageBuild(ctx context.Context, workspaceID, idOrName string) (domain.ImageBuild, error) {
	var r imageBuildRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ImageBuild{}, domain.ErrNotFound
	}
	return r.toDomain(), err
}

// DeleteImageBuild removes a definition and returns it as it was then.
func (s *Store) DeleteImageBuild(ctx context.Context, workspaceID, id string) (domain.ImageBuild, error) {
	var r imageBuildRow
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(&r).Where("workspace_id = ? AND id = ?", workspaceID, id).Scan(ctx); err != nil {
			return err
		}
		return deleteOne(ctx, tx.NewDelete().Model(&r).WherePK())
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return r.toDomain(), err
}

// FailBuildingImages marks builds cut short by a restart.
func (s *Store) FailBuildingImages(ctx context.Context) error {
	list, err := s.ImageBuilds(ctx, "")
	if err != nil {
		return err
	}
	for _, b := range list {
		if b.Status == "building" {
			b.Status, b.Error = "failed", "capivaraflow restarted during the build"
			if _, err := s.SaveImageBuild(ctx, b); err != nil {
				return err
			}
		}
	}
	return nil
}

// ImageBuildOwner is the workspace that builds an image name.
func (s *Store) ImageBuildOwner(ctx context.Context, name string) (string, error) {
	var r imageBuildRow
	err := s.rd.NewSelect().Model(&r).Column("workspace_id").Where("name = ?", name).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return r.WorkspaceID, err
}
