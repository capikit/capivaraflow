package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*serviceRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table services: %w", err)
		}
		q := db.NewCreateIndex().Model((*serviceRow)(nil)).Index("idx_services_ws_name").Unique().Column("workspace_id", "name")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		if _, err := q.Exec(ctx); err != nil {
			return fmt.Errorf("create index idx_services_ws_name: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*serviceRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
