package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Images llmflow builds.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		if _, err := db.NewCreateTable().Model((*imageBuildRow)(nil)).IfNotExists().Exec(ctx); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
		// Names are unique on the server: images are shared by every
		// workspace under local/<name>.
		q := db.NewCreateIndex().Model((*imageBuildRow)(nil)).Index("idx_image_builds_name").Column("name").Unique()
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		_, err := q.Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*imageBuildRow)(nil)).IfExists().Exec(ctx)
		return err
	})
}
