package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Workflows name an error workflow (called when one of their runs fails),
// and polling triggers keep what they already saw (the entries of a feed)
// in trigger_states, so a check only starts runs for new things.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.ExecContext(ctx, "SELECT error_workflow_id FROM workflows WHERE 1 = 0"); err != nil {
			if _, err := db.NewAddColumn().Model((*workflowRow)(nil)).
				ColumnExpr("error_workflow_id VARCHAR(64) NOT NULL DEFAULT ''").Exec(ctx); err != nil {
				return fmt.Errorf("add workflows.error_workflow_id: %w", err)
			}
		}
		if _, err := db.NewCreateTable().Model((*triggerStateRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create trigger_states: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*triggerStateRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
