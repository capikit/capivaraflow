package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Personal links to restricted apps. The first migration after servers were
// in use: it only adds a table, and what is stored stays as it is.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*appLinkRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table app_links: %w", err)
		}
		q := db.NewCreateIndex().Model((*appLinkRow)(nil)).Index("idx_app_links_app").Column("app_id")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*appLinkRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
