package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

func (r *credentialRow) toDomain() domain.Credential {
	return domain.Credential{ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Type: r.Type, Data: r.Data,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// CreateCredential inserts an (already encrypted) credential.
func (s *Store) CreateCredential(ctx context.Context, c *domain.Credential) error {
	c.ID = domain.NewID()
	c.CreatedAt, c.UpdatedAt = now(), now()
	_, err := s.db.NewInsert().Model(&credentialRow{ID: c.ID, WorkspaceID: c.WorkspaceID, Name: c.Name, Type: c.Type,
		Data: c.Data, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}).Exec(ctx)
	return err
}

// UpdateCredential replaces name and data.
func (s *Store) UpdateCredential(ctx context.Context, c domain.Credential) error {
	q := s.db.NewUpdate().Model((*credentialRow)(nil)).Set("name = ?", c.Name).Set("updated_at = ?", now()).
		Where("id = ? AND workspace_id = ?", c.ID, c.WorkspaceID)
	if c.Data != nil {
		q = q.Set("data = ?", c.Data)
	}
	_, err := q.Exec(ctx)
	return err
}

// Credential loads a credential (with encrypted data).
func (s *Store) Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error) {
	var r credentialRow
	err := s.db.NewSelect().Model(&r).Where("id = ? AND workspace_id = ?", id, workspaceID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// ListCredentials lists credentials of a workspace without their data.
func (s *Store) ListCredentials(ctx context.Context, workspaceID string) ([]domain.Credential, error) {
	var rows []credentialRow
	if err := s.db.NewSelect().Model(&rows).ExcludeColumn("data").Where("workspace_id = ?", workspaceID).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Credential, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
		out[i].Data = nil
	}
	return out, nil
}

// DeleteCredential removes a credential.
func (s *Store) DeleteCredential(ctx context.Context, workspaceID, id string) error {
	_, err := s.db.NewDelete().Model((*credentialRow)(nil)).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
	return err
}

type credentialRow struct {
	bun.BaseModel `bun:"table:credentials"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Type          string    `bun:",notnull,type:varchar(64)"`
	Data          []byte    `bun:",notnull"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}
