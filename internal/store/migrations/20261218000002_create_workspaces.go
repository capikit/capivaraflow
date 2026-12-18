package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Workspaces, who is a member of each, and their quotas.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*workspaces)(nil)},
		table{model: (*workspaceMembers)(nil), indexes: []index{
			{name: "idx_members_user", columns: []string{"user_id"}},
		}},
		table{model: (*workspaceQuotas)(nil)},
	))
}

type workspaces struct {
	bun.BaseModel `bun:"table:workspaces"`
	ID            string    `bun:",pk,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type workspaceMembers struct {
	bun.BaseModel `bun:"table:workspace_members"`
	WorkspaceID   string    `bun:",pk,type:varchar(64)"`
	UserID        string    `bun:",pk,type:varchar(64)"`
	Role          string    `bun:",notnull,type:varchar(16)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type workspaceQuotas struct {
	bun.BaseModel `bun:"table:workspace_quotas"`
	WorkspaceID   string    `bun:",pk,type:varchar(64)"`
	CPUs          float64   `bun:"cpus,notnull,default:0"`
	MemoryMB      int64     `bun:"memory_mb,notnull,default:0"`
	Replicas      int       `bun:",notnull,default:0"`
	UpdatedAt     time.Time `bun:",notnull"`
}
