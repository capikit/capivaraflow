package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*appRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table apps: %w", err)
		}
		for name, cols := range map[string][]string{"idx_apps_slug": {"slug"}, "idx_apps_ws": {"workspace_id"}} {
			q := db.NewCreateIndex().Model((*appRow)(nil)).Index(name).Column(cols...)
			if name == "idx_apps_slug" {
				q = q.Unique()
			}
			if db.Dialect().Name().String() != "mysql" {
				q = q.IfNotExists()
			}
			if _, err := q.Exec(ctx); err != nil {
				return fmt.Errorf("create index %s: %w", name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*appRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
