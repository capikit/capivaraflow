package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Module triggers remember the events they started runs for, so a delivery
// the service sends again starts nothing. Additive only: one new table.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*triggerEventRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create trigger_events: %w", err)
		}
		q := db.NewCreateIndex().Model((*triggerEventRow)(nil)).Index("idx_trigger_events_seen").Column("seen_at")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*triggerEventRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
