package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

// A resource a workflow declared and then let go (a volume or secret it
// stopped declaring, or every resource of a workflow deleted with "keep")
// remembers which workflow that was, so the Infrastructure page can list
// what has no owner. Empty for everything else.
func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewAddColumn().Table("infra_resources").ColumnExpr("released_from VARCHAR(200) NOT NULL DEFAULT ''").Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropColumn().Table("infra_resources").Column("released_from").Exec(ctx)
		return err
	})
}
