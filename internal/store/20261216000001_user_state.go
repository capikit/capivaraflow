package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Accounts can be disabled, and remember when they last signed in. Two
// nullable columns on users; what is stored stays as it is. A database made
// by a newer first migration already has them (it creates tables from the
// models), so each is added only when missing.
func init() {
	cols := []struct{ name, kind string }{{"disabled_at", "TIMESTAMP"}, {"last_login_at", "TIMESTAMP"}}
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		for _, c := range cols {
			if has, err := hasColumn(ctx, db, "users", c.name); err != nil {
				return err
			} else if has {
				continue
			}
			kind := c.kind
			if db.Dialect().Name().String() == "mysql" {
				kind = "DATETIME(6)"
			} else if db.Dialect().Name().String() == "pg" {
				kind = "TIMESTAMPTZ"
			}
			if _, err := db.NewAddColumn().Table("users").ColumnExpr("? "+kind, bun.Ident(c.name)).Exec(ctx); err != nil {
				return fmt.Errorf("add users.%s: %w", c.name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		for _, c := range cols {
			if _, err := db.NewDropColumn().Table("users").Column(c.name).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// hasColumn asks the database's catalogue whether table has column, without
// a failing statement (which would break a transaction on Postgres).
func hasColumn(ctx context.Context, db *bun.DB, table, column string) (bool, error) {
	var n int
	var err error
	switch db.Dialect().Name().String() {
	case "sqlite":
		err = db.NewRaw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", table, column).Scan(ctx, &n)
	case "mysql":
		err = db.NewRaw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?", table, column).Scan(ctx, &n)
	default:
		err = db.NewRaw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?", table, column).Scan(ctx, &n)
	}
	if err != nil {
		return false, fmt.Errorf("look for %s.%s: %w", table, column, err)
	}
	return n > 0, nil
}
