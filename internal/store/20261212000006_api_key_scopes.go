package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// API keys get scopes (where they may be used: the REST API, the MCP
// endpoint) and a read-only flag. Existing keys keep working on the REST API
// only, with full access: MCP access has to be granted to a key on purpose.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		for _, c := range []struct{ name, def string }{
			{"scopes", "VARCHAR(64) NOT NULL DEFAULT 'api'"},
			{"read_only", "BOOLEAN NOT NULL DEFAULT FALSE"},
		} {
			if _, err := db.ExecContext(ctx, "SELECT "+c.name+" FROM api_keys WHERE 1 = 0"); err == nil {
				continue // created with the column already
			}
			if _, err := db.NewAddColumn().Model((*apiKeyRow)(nil)).ColumnExpr(c.name + " " + c.def).Exec(ctx); err != nil {
				return fmt.Errorf("add api_keys.%s: %w", c.name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		return nil
	})
}
