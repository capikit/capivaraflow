package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Infrastructure events (what the system did to applications, jobs and
// routes), read per object and per workspace, most recent first.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*infraEventRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
		indexes := []struct {
			name string
			cols []string
		}{
			{"idx_infra_events_object", []string{"workspace_id", "kind", "object_id", "last_seen"}},
			{"idx_infra_events_workspace", []string{"workspace_id", "last_seen"}},
			{"idx_infra_events_last_seen", []string{"last_seen"}},
		}
		for _, ix := range indexes {
			q := db.NewCreateIndex().Model((*infraEventRow)(nil)).Index(ix.name).Column(ix.cols...)
			if db.Dialect().Name().String() != "mysql" {
				q = q.IfNotExists()
			}
			if _, err := q.Exec(ctx); err != nil {
				return fmt.Errorf("index %s: %w", ix.name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*infraEventRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
