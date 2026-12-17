package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Volumes belong to a project, like the applications, routes, jobs and
// image definitions (which have had a project_id from the start). Additive
// only: one nullable column on volumes, which existing volumes leave empty,
// so they show under "No project" and keep their names and files. A
// database made by a newer first migration already has it, so it is added
// only when missing.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		has, err := hasColumn(ctx, db, "volumes", "project_id")
		if err != nil || has {
			return err
		}
		if _, err := db.NewAddColumn().Table("volumes").ColumnExpr("? VARCHAR(64)", bun.Ident("project_id")).Exec(ctx); err != nil {
			return fmt.Errorf("add volumes.project_id: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropColumn().Table("volumes").Column("project_id").Exec(ctx)
		return err
	})
}
