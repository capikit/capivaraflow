package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/crypto"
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
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ? AND active = ?", workspaceID, true).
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
	if err := s.rd.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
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
	err := s.rd.NewSelect().Model(&r).Limit(1).Scan(ctx)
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
