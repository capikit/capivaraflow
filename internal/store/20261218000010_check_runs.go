package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Check runs: an execution that changes nothing and says what it would
// change (executions.check_run), and how each step took part
// (node_runs.check_part: planned or skipped).
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.ExecContext(ctx, "SELECT check_run FROM executions WHERE 1 = 0"); err != nil {
			if _, err := db.NewAddColumn().Model((*executionRow)(nil)).
				ColumnExpr("check_run BOOLEAN NOT NULL DEFAULT FALSE").Exec(ctx); err != nil {
				return fmt.Errorf("add executions.check_run: %w", err)
			}
		}
		if _, err := db.ExecContext(ctx, "SELECT check_part FROM node_runs WHERE 1 = 0"); err != nil {
			if _, err := db.NewAddColumn().Model((*nodeRunRow)(nil)).
				ColumnExpr("check_part VARCHAR(16) NOT NULL DEFAULT ''").Exec(ctx); err != nil {
				return fmt.Errorf("add node_runs.check_part: %w", err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error { return nil })
}
