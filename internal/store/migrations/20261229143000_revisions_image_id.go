package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

// The image a version of a container ran, by its id: a name such as
// app:latest is given to another image at every build, and going back to a
// version is going back to what it ran. Empty for the versions kept before.
func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewAddColumn().Table("service_revisions").ColumnExpr("image_id VARCHAR(80) NOT NULL DEFAULT ''").Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropColumn().Table("service_revisions").Column("image_id").Exec(ctx)
		return err
	})
}
