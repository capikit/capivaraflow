package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Apps are served by id (/apps/<id>), so the slug stops being unique in the
// instance, which let one workspace learn another's app names: it is now
// unique inside its workspace only.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		drop := "DROP INDEX IF EXISTS idx_apps_slug"
		if db.Dialect().Name().String() == "mysql" {
			drop = "DROP INDEX idx_apps_slug ON apps"
		}
		// A database that never had the old index (or already lost it) is fine.
		_, _ = db.ExecContext(ctx, drop)
		q := db.NewCreateIndex().Model((*appRow)(nil)).Index("idx_apps_ws_slug").Column("workspace_id", "slug").Unique()
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		if _, err := q.Exec(ctx); err != nil {
			return fmt.Errorf("create index idx_apps_ws_slug: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error { return nil })
}
