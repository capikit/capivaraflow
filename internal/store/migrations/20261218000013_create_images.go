package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Image definitions built on the server.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*imageBuilds)(nil), indexes: []index{
			{name: "idx_image_builds_name", unique: true, columns: []string{"name"}},
		}},
	))
}

type imageBuilds struct {
	bun.BaseModel `bun:"table:image_builds"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	Name          string         `bun:",notnull,type:varchar(64)"`
	Spec          map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}
