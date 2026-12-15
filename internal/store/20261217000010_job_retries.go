package store

import (
	"context"
	"fmt"
	"reflect"

	"github.com/uptrace/bun"
)

// Job runs record their attempt: a failed run tried again is a new run
// linked to the first one (retry_of), with its attempt number out of the
// attempts allowed, and a failed attempt keeps when the next one starts.
func init() {
	migrations.MustRegister(addJobRetryColumns, func(ctx context.Context, db *bun.DB) error {
		return fmt.Errorf("the job retries migration cannot be reverted")
	})
}

func addJobRetryColumns(ctx context.Context, db *bun.DB) error {
	// The time column takes the type bun gives time.Time on this database.
	tsType := db.Table(reflect.TypeOf(jobRunRow{})).LookupField("retry_at").CreateTableSQLType
	cols := []struct{ name, def string }{
		{"attempt", "INTEGER NOT NULL DEFAULT 1"},
		{"attempts", "INTEGER NOT NULL DEFAULT 1"},
		{"retry_of", "VARCHAR(64) NOT NULL DEFAULT ''"},
		{"retry_at", tsType + " NULL"},
	}
	for _, c := range cols {
		if _, err := db.ExecContext(ctx, "SELECT "+c.name+" FROM job_runs WHERE 1 = 0"); err == nil {
			continue // created with the column already
		}
		if _, err := db.NewAddColumn().Model((*jobRunRow)(nil)).ColumnExpr(c.name + " " + c.def).Exec(ctx); err != nil {
			return fmt.Errorf("add job_runs.%s: %w", c.name, err)
		}
	}
	return nil
}
