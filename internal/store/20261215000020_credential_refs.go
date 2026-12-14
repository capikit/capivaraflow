package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Which applications and jobs read which connections (by name), so a
// connection in use is not deleted or renamed from under them.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*credentialRefRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
		q := db.NewCreateIndex().Model((*credentialRefRow)(nil)).Index("idx_credential_refs_ws_name").Column("workspace_id", "credential")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*credentialRefRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
