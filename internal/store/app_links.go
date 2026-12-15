package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type appLinkRow struct {
	bun.BaseModel `bun:"table:app_links"`
	ID            string     `bun:",pk,type:varchar(64)"`
	AppID         string     `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string     `bun:",notnull,type:varchar(64)"`
	TokenHash     string     `bun:",notnull,unique,type:varchar(128)"`
	Label         string     `bun:",notnull,type:varchar(200)"`
	CreatedBy     string     `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time  `bun:",notnull"`
	LastUsedAt    *time.Time `bun:",nullzero"`
}

func (r appLinkRow) toDomain() domain.AppLink {
	return domain.AppLink{ID: r.ID, AppID: r.AppID, Label: r.Label, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

// CreateAppLink stores a personal link to an app, found by the hash of its key.
func (s *Store) CreateAppLink(ctx context.Context, ws, app, tokenHash, label, createdBy string) (domain.AppLink, error) {
	r := appLinkRow{ID: domain.NewID(), AppID: app, WorkspaceID: ws, TokenHash: tokenHash, Label: label, CreatedBy: createdBy, CreatedAt: now()}
	_, err := s.db.NewInsert().Model(&r).Exec(ctx)
	return r.toDomain(), err
}

// AppLinks lists an app's personal links, newest first.
func (s *Store) AppLinks(ctx context.Context, ws, app string) ([]domain.AppLink, error) {
	var rows []appLinkRow
	if err := s.db.NewSelect().Model(&rows).Where("workspace_id = ? AND app_id = ?", ws, app).Order("created_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.AppLink, len(rows))
	for i, r := range rows {
		out[i] = r.toDomain()
	}
	return out, nil
}

// AppLinkByToken finds the link of an app by the hash of its key, and notes
// that it was used (at most once an hour, so reading a page writes little).
func (s *Store) AppLinkByToken(ctx context.Context, app, tokenHash string) (domain.AppLink, error) {
	var r appLinkRow
	if err := s.db.NewSelect().Model(&r).Where("app_id = ? AND token_hash = ?", app, tokenHash).Scan(ctx); err != nil {
		return domain.AppLink{}, notFound(err)
	}
	if t := now(); r.LastUsedAt == nil || t.Sub(*r.LastUsedAt) > time.Hour {
		_, _ = s.db.NewUpdate().Model((*appLinkRow)(nil)).Set("last_used_at = ?", t).Where("id = ?", r.ID).Exec(ctx)
	}
	return r.toDomain(), nil
}

// DeleteAppLink takes a personal link back.
func (s *Store) DeleteAppLink(ctx context.Context, ws, app, id string) error {
	res, err := s.db.NewDelete().Model((*appLinkRow)(nil)).Where("workspace_id = ? AND app_id = ? AND id = ?", ws, app, id).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
