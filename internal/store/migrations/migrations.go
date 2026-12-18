// Package migrations holds capivaraflow's database schema, one migration per
// file: <YYYYMMDDHHMMSS>_<what>.go, applied in that order (bun records each in
// bun_migrations). The first files create one resource each with all of its
// columns; every change after them is a new file (alter_<table>_…,
// create_<table>), never an edit of one already released.
//
// A migration that creates a table declares its own copy of the table as a Go
// struct, so what it creates is fixed: the row types of package store change
// with the code, these never do. bun turns the struct into the DDL of SQLite,
// Postgres or MySQL, so one file serves the three.
package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/migrate"
)

// Migrations is every migration, registered by the files of this package.
var Migrations = migrate.NewMigrations()

// table is a table to create: its frozen model and its indexes.
type table struct {
	model   any
	indexes []index
}

type index struct {
	name    string
	unique  bool
	columns []string
}

// createTables creates the tables and their indexes in one transaction, and
// drops them on the way down. (MySQL commits each CREATE on its own, so there
// a failure can leave the first tables made; the migration is then fixed and
// run again on an empty database.)
func createTables(tables ...table) (up, down migrate.MigrationFunc) {
	up = func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, t := range tables {
				if _, err := tx.NewCreateTable().Model(t.model).Exec(ctx); err != nil {
					return fmt.Errorf("create table %T: %w", t.model, err)
				}
				for _, ix := range t.indexes {
					q := tx.NewCreateIndex().Model(t.model).Index(ix.name).Column(ix.columns...)
					if ix.unique {
						q = q.Unique()
					}
					if _, err := q.Exec(ctx); err != nil {
						return fmt.Errorf("create index %s: %w", ix.name, err)
					}
				}
			}
			return nil
		})
	}
	down = func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for i := len(tables) - 1; i >= 0; i-- {
				if _, err := tx.NewDropTable().Model(tables[i].model).IfExists().Exec(ctx); err != nil {
					return fmt.Errorf("drop table %T: %w", tables[i].model, err)
				}
			}
			return nil
		})
	}
	return up, down
}
