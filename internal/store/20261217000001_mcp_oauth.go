package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// MCP sign-in: agent harnesses register themselves and a person allows them
// a key. Additive only: two new tables, and two nullable columns on api_keys
// (the workspace a key is bound to, and when its secret expires), which
// existing keys leave empty and so keep working as before. A database made
// by a newer first migration already has the columns, so each is added only
// when missing.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		dialect := db.Dialect().Name().String()
		ts := "TIMESTAMP"
		switch dialect {
		case "mysql":
			ts = "DATETIME(6)"
		case "pg":
			ts = "TIMESTAMPTZ"
		}
		for _, c := range []struct{ name, kind string }{{"workspace_id", "VARCHAR(64)"}, {"expires_at", ts}} {
			has, err := hasColumn(ctx, db, "api_keys", c.name)
			if err != nil {
				return err
			}
			if has {
				continue
			}
			if _, err := db.NewAddColumn().Table("api_keys").ColumnExpr("? "+c.kind, bun.Ident(c.name)).Exec(ctx); err != nil {
				return fmt.Errorf("add api_keys.%s: %w", c.name, err)
			}
		}
		for _, m := range []any{(*oauthClientRow)(nil), (*oauthGrantRow)(nil)} {
			if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create oauth tables: %w", err)
			}
		}
		q := db.NewCreateIndex().Model((*oauthGrantRow)(nil)).Index("idx_oauth_grants_user").Column("user_id")
		if dialect != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		for _, m := range []any{(*oauthGrantRow)(nil), (*oauthClientRow)(nil)} {
			if _, err := db.NewDropTable().Model(m).IfExists().Exec(ctx); err != nil {
				return err
			}
		}
		for _, c := range []string{"workspace_id", "expires_at"} {
			if _, err := db.NewDropColumn().Table("api_keys").Column(c).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}
