package store

import (
	"context"

	"github.com/uptrace/bun"
)

// Routes without a domain are gone: they answered on llmflow's own address,
// sharing the panel's origin. The ones saved before are deleted; a route now
// always has a domain.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDelete().Model((*routeRow)(nil)).Where("host = ? OR host IS NULL", "").Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		return nil // deleted routes are not brought back
	})
}
