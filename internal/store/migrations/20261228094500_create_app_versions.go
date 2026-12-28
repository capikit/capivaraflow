package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The versions of an app: what it was after each change, to look at and to go
// back to. An app keeps the last ones only (domain.AppVersionsKept).
// The table below is a copy of what this migration created: it never
// changes. A later change to it is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*appVersions)(nil), indexes: []index{
			{name: "idx_app_versions_number", unique: true, columns: []string{"app_id", "number"}},
		}},
	))
}

type appVersions struct {
	bun.BaseModel `bun:"table:app_versions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	AppID         string         `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	Number        int            `bun:",notnull"`
	Spec          map[string]any `bun:",type:json"`
	Size          int            `bun:",notnull"`
	Changes       map[string]any `bun:",type:json"`
	Source        string         `bun:",notnull,type:varchar(32)"`
	Actor         string         `bun:",notnull,type:varchar(64)"`
	RestoredFrom  int            `bun:",notnull"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}
