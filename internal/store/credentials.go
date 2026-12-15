package store

import (
	"context"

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

// --- LLM providers --------------------------------------------------------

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
	err := s.db.NewSelect().Model(&r).Where("id = ? AND workspace_id = ?", id, workspaceID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// ListProviders lists providers of a workspace.
func (s *Store) ListProviders(ctx context.Context, workspaceID string) ([]domain.LLMProvider, error) {
	var rows []providerRow
	if err := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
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
