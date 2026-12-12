package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun/migrate"
)

// Migrations are written in Go against bun's query builder so one migration
// produces the right DDL for every dialect. Each lives in a file named
// <timestamp>_<comment>.go, which bun uses as the migration name.
var migrations = migrate.NewMigrations()

// Migrate applies pending migrations and returns the names applied.
func (s *Store) Migrate(ctx context.Context) ([]string, error) {
	m := migrate.NewMigrator(s.db, migrations, migrate.WithMarkAppliedOnSuccess(true))
	if err := m.Init(ctx); err != nil {
		return nil, fmt.Errorf("init migrations: %w", err)
	}
	if err := m.Lock(ctx); err != nil {
		return nil, fmt.Errorf("lock migrations: %w", err)
	}
	defer m.Unlock(ctx) //nolint:errcheck
	group, err := m.Migrate(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, mg := range group.Migrations {
		names = append(names, mg.Name)
	}
	return names, nil
}

// MigrationStatus lists applied and pending migrations.
func (s *Store) MigrationStatus(ctx context.Context) (applied, pending []string, err error) {
	m := migrate.NewMigrator(s.db, migrations)
	if err := m.Init(ctx); err != nil {
		return nil, nil, err
	}
	ms, err := m.MigrationsWithStatus(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, mg := range ms {
		if mg.IsApplied() {
			applied = append(applied, mg.Name)
		} else {
			pending = append(pending, mg.Name)
		}
	}
	return applied, pending, nil
}
