package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// A workflow's own room: a nullable rooms.workflow_id, unique, so a
// workflow has at most one. Rooms of the workspace leave it NULL (every
// database allows many NULLs in a unique index). Additive only; a database
// whose rooms table was made with the column already skips adding it.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		has, err := hasColumn(ctx, db, "rooms", "workflow_id")
		if err != nil {
			return err
		}
		if !has {
			if _, err := db.NewAddColumn().Table("rooms").ColumnExpr("? VARCHAR(64)", bun.Ident("workflow_id")).Exec(ctx); err != nil {
				return fmt.Errorf("add rooms.workflow_id: %w", err)
			}
		}
		q := db.NewCreateIndex().Model((*roomRow)(nil)).Index("idx_rooms_workflow").Unique().Column("workflow_id")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		if _, err := q.Exec(ctx); err != nil {
			return fmt.Errorf("create index idx_rooms_workflow: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewDropIndex().Model((*roomRow)(nil)).Index("idx_rooms_workflow").IfExists().Exec(ctx); err != nil {
			return err
		}
		_, err := db.NewDropColumn().Table("rooms").Column("workflow_id").Exec(ctx)
		return err
	})
}
