package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Projects and their folders, which group what a workspace holds.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*projects)(nil), indexes: []index{
			{name: "idx_projects_ws", columns: []string{"workspace_id"}},
		}},
		table{model: (*folders)(nil), indexes: []index{
			{name: "idx_folders_project", columns: []string{"project_id", "parent_id"}},
		}},
	))
}

type projects struct {
	bun.BaseModel `bun:"table:projects"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Description   string    `bun:",notnull,type:text"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}

type folders struct {
	bun.BaseModel `bun:"table:folders"`
	ID            string    `bun:",pk,type:varchar(64)"`
	ProjectID     string    `bun:",notnull,type:varchar(64)"`
	ParentID      string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}
