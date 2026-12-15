package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"llmflow/internal/domain"
)

// quotaRow caps a workspace's applications (see domain.Quota).
type quotaRow struct {
	bun.BaseModel `bun:"table:workspace_quotas"`
	WorkspaceID   string    `bun:",pk,type:varchar(64)"`
	CPUs          float64   `bun:"cpus,notnull,default:0"`
	MemoryMB      int64     `bun:"memory_mb,notnull,default:0"`
	Replicas      int       `bun:",notnull,default:0"`
	UpdatedAt     time.Time `bun:",notnull"`
}

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*quotaRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create workspace_quotas: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*quotaRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}

// Quota returns a workspace's quota (empty when it has none).
func (s *Store) Quota(ctx context.Context, ws string) (domain.Quota, error) {
	var r quotaRow
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ?", ws).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Quota{}, nil
		}
		return domain.Quota{}, err
	}
	at := r.UpdatedAt
	return domain.Quota{CPUs: r.CPUs, MemoryMB: r.MemoryMB, Replicas: r.Replicas, UpdatedAt: &at}, nil
}

// SaveQuota sets a workspace's quota; an empty one removes it.
func (s *Store) SaveQuota(ctx context.Context, ws string, q domain.Quota) (domain.Quota, error) {
	if _, err := s.db.NewDelete().Model((*quotaRow)(nil)).Where("workspace_id = ?", ws).Exec(ctx); err != nil {
		return q, err
	}
	if q.Empty() {
		q.UpdatedAt = nil
		return q, nil
	}
	r := quotaRow{WorkspaceID: ws, CPUs: q.CPUs, MemoryMB: q.MemoryMB, Replicas: q.Replicas, UpdatedAt: now()}
	if _, err := s.db.NewInsert().Model(&r).Exec(ctx); err != nil {
		return q, err
	}
	q.UpdatedAt = &r.UpdatedAt
	return q, nil
}
