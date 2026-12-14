package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"

	"llmflow/internal/domain"
)

// Applications keep their last revisions (service_revisions), so a change
// can be undone by hand or by the orchestrator after a failed rollout. Each
// existing application gets its current definition as revision 1.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*serviceRevisionRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
		q := db.NewCreateIndex().Model((*serviceRevisionRow)(nil)).Index("idx_service_revisions_number").Unique().Column("service_id", "number")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		if _, err := q.Exec(ctx); err != nil {
			return fmt.Errorf("create index: %w", err)
		}
		return seedRevisions(ctx, db)
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*serviceRevisionRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}

// seedRevisions records the definition of every application that has no
// revision yet as its revision 1.
func seedRevisions(ctx context.Context, db *bun.DB) error {
	var rows []serviceRow
	if err := db.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return fmt.Errorf("read services: %w", err)
	}
	for _, r := range rows {
		svc := r.toDomain()
		if svc.Revision > 0 {
			continue
		}
		if n := svc; n.Normalize() == nil {
			svc = n // fill defaults, so the next change lists only what it changed
		}
		err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			svc.Revision = 1
			r.Spec = svc
			if _, err := tx.NewUpdate().Model(&r).Column("spec").WherePK().Exec(ctx); err != nil {
				return err
			}
			return recordRevision(ctx, tx, nil, svc, domain.RevisionInfo{Source: domain.RevisionExisting, Actor: svc.CreatedBy}, now())
		})
		if err != nil {
			return fmt.Errorf("revision of %s: %w", svc.Name, err)
		}
	}
	return nil
}
