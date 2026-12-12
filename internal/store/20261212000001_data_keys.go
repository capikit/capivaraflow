package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*dataKeyRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table data_keys: %w", err)
		}
		q := db.NewCreateIndex().Model((*dataKeyRow)(nil)).Index("idx_data_keys_ws").Column("workspace_id", "active")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*dataKeyRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
