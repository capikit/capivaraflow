package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The workspaces' volumes.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*volumes)(nil), indexes: []index{
			{name: "idx_volumes_ws", columns: []string{"workspace_id"}},
		}},
	))
}

type volumes struct {
	bun.BaseModel `bun:"table:volumes"`
	Name          string    `bun:",pk,type:varchar(128)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",nullzero,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
}
