package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Invites: single-use links that let a person create their own account.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*inviteRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table invites: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*inviteRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
