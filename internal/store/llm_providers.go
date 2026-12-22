package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

func (r *providerRow) toDomain() domain.LLMProvider {
	return domain.LLMProvider{ID: r.ID, WorkspaceID: r.WorkspaceID, Kind: r.Kind, Name: r.Name, BaseURL: r.BaseURL,
		APIKey: r.APIKey, HasAPIKey: len(r.APIKey) > 0, DefaultModel: r.DefaultModel, CreatedAt: r.CreatedAt}
}

// CreateProvider inserts a provider.
func (s *Store) CreateProvider(ctx context.Context, p *domain.LLMProvider) error {
	p.ID = domain.NewID()
	p.CreatedAt = now()
	_, err := s.db.NewInsert().Model(&providerRow{ID: p.ID, WorkspaceID: p.WorkspaceID, Kind: p.Kind, Name: p.Name,
		BaseURL: p.BaseURL, APIKey: p.APIKey, DefaultModel: p.DefaultModel, CreatedAt: p.CreatedAt}).Exec(ctx)
	return err
}

// UpdateProvider saves a provider; a nil APIKey keeps the stored key.
func (s *Store) UpdateProvider(ctx context.Context, p domain.LLMProvider) error {
	q := s.db.NewUpdate().Model((*providerRow)(nil)).Set("name = ?", p.Name).Set("base_url = ?", p.BaseURL).
		Set("default_model = ?", p.DefaultModel).Where("id = ? AND workspace_id = ?", p.ID, p.WorkspaceID)
	if p.APIKey != nil {
		q = q.Set("api_key = ?", p.APIKey)
	}
	_, err := q.Exec(ctx)
	return err
}

// Provider loads a provider.
func (s *Store) Provider(ctx context.Context, workspaceID, id string) (domain.LLMProvider, error) {
	var r providerRow
	err := s.rd.NewSelect().Model(&r).Where("id = ? AND workspace_id = ?", id, workspaceID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// ListProviders lists providers of a workspace.
func (s *Store) ListProviders(ctx context.Context, workspaceID string) ([]domain.LLMProvider, error) {
	var rows []providerRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.LLMProvider, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// DeleteProvider removes a provider.
func (s *Store) DeleteProvider(ctx context.Context, workspaceID, id string) error {
	_, err := s.db.NewDelete().Model((*providerRow)(nil)).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
	return err
}

type providerRow struct {
	bun.BaseModel `bun:"table:llm_providers"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Kind          string    `bun:",notnull,type:varchar(32)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	BaseURL       string    `bun:",notnull,type:varchar(500)"`
	APIKey        []byte    `bun:",nullzero"`
	DefaultModel  string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}
