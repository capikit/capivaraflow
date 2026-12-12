package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"llmflow/internal/crypto"
)

// dataKeyRow is a workspace data key, wrapped by the master key.
type dataKeyRow struct {
	bun.BaseModel `bun:"table:data_keys"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Wrapped       []byte    `bun:",notnull"`
	Active        bool      `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
}

func (r *dataKeyRow) toCrypto() *crypto.DataKey {
	return &crypto.DataKey{ID: r.ID, WorkspaceID: r.WorkspaceID, Wrapped: r.Wrapped, Active: r.Active, CreatedAt: r.CreatedAt}
}

// ActiveDataKey returns the workspace's active data key, or nil when it has none.
func (s *Store) ActiveDataKey(ctx context.Context, workspaceID string) (*crypto.DataKey, error) {
	var r dataKeyRow
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ? AND active = ?", workspaceID, true).
		Order("created_at DESC").Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.toCrypto(), nil
}

// DataKey loads a data key by id.
func (s *Store) DataKey(ctx context.Context, id string) (*crypto.DataKey, error) {
	var r dataKeyRow
	if err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
		return nil, notFound(err)
	}
	return r.toCrypto(), nil
}

// CreateDataKey stores a new data key.
func (s *Store) CreateDataKey(ctx context.Context, k *crypto.DataKey) error {
	_, err := s.db.NewInsert().Model(&dataKeyRow{ID: k.ID, WorkspaceID: k.WorkspaceID, Wrapped: k.Wrapped,
		Active: k.Active, CreatedAt: k.CreatedAt}).Exec(ctx)
	return err
}

// AnyDataKey returns one data key, used to check the master key at startup.
func (s *Store) AnyDataKey(ctx context.Context) (*crypto.DataKey, error) {
	var r dataKeyRow
	err := s.db.NewSelect().Model(&r).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.toCrypto(), nil
}

// RewrapDataKeys replaces every data key's wrapping in one transaction:
// fn receives a key and returns its new wrapped form.
func (s *Store) RewrapDataKeys(ctx context.Context, fn func(*crypto.DataKey) ([]byte, error)) (int, error) {
	n := 0
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var rows []dataKeyRow
		if err := tx.NewSelect().Model(&rows).Scan(ctx); err != nil {
			return err
		}
		for i := range rows {
			w, err := fn(rows[i].toCrypto())
			if err != nil {
				return err
			}
			if _, err := tx.NewUpdate().Model((*dataKeyRow)(nil)).Set("wrapped = ?", w).Where("id = ?", rows[i].ID).Exec(ctx); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// Secret is one encrypted value held by a credential or AI provider.
type Secret struct {
	Table       string // "credentials" or "llm_providers"
	ID          string
	WorkspaceID string
	Data        []byte
}

// Secrets lists every encrypted value, for re-encryption.
func (s *Store) Secrets(ctx context.Context) ([]Secret, error) {
	var creds []credentialRow
	if err := s.db.NewSelect().Model(&creds).Column("id", "workspace_id", "data").Scan(ctx); err != nil {
		return nil, err
	}
	var provs []providerRow
	if err := s.db.NewSelect().Model(&provs).Column("id", "workspace_id", "api_key").Where("api_key IS NOT NULL").Scan(ctx); err != nil {
		return nil, err
	}
	var out []Secret
	for _, c := range creds {
		out = append(out, Secret{"credentials", c.ID, c.WorkspaceID, c.Data})
	}
	for _, p := range provs {
		if len(p.APIKey) > 0 {
			out = append(out, Secret{"llm_providers", p.ID, p.WorkspaceID, p.APIKey})
		}
	}
	return out, nil
}

// SaveSecrets writes re-encrypted values in one transaction.
func (s *Store) SaveSecrets(ctx context.Context, secrets []Secret) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, sec := range secrets {
			var err error
			if sec.Table == "credentials" {
				_, err = tx.NewUpdate().Model((*credentialRow)(nil)).Set("data = ?", sec.Data).Where("id = ?", sec.ID).Exec(ctx)
			} else {
				_, err = tx.NewUpdate().Model((*providerRow)(nil)).Set("api_key = ?", sec.Data).Where("id = ?", sec.ID).Exec(ctx)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
