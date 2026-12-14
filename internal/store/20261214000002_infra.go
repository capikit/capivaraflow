package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Routes, jobs, job runs and volume owners.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		for _, m := range []any{(*routeRow)(nil), (*jobRow)(nil), (*jobRunRow)(nil), (*volumeRow)(nil)} {
			if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create table: %w", err)
			}
		}
		for _, ix := range []struct {
			model  any
			name   string
			cols   []string
			unique bool
		}{
			{(*routeRow)(nil), "idx_routes_ws_name", []string{"workspace_id", "name"}, true},
			{(*routeRow)(nil), "idx_routes_host_path", []string{"host", "path"}, true},
			{(*jobRow)(nil), "idx_jobs_ws_name", []string{"workspace_id", "name"}, true},
			{(*jobRunRow)(nil), "idx_job_runs_job", []string{"job_id", "started_at"}, false},
			{(*volumeRow)(nil), "idx_volumes_ws", []string{"workspace_id"}, false},
		} {
			q := db.NewCreateIndex().Model(ix.model).Index(ix.name).Column(ix.cols...)
			if ix.unique {
				q = q.Unique()
			}
			if db.Dialect().Name().String() != "mysql" {
				q = q.IfNotExists()
			}
			if _, err := q.Exec(ctx); err != nil {
				return fmt.Errorf("create index %s: %w", ix.name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		for _, m := range []any{(*volumeRow)(nil), (*jobRunRow)(nil), (*jobRow)(nil), (*routeRow)(nil)} {
			if _, err := db.NewDropTable().Model(m).IfExists().Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}
