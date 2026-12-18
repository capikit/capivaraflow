package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The audit log.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*auditLog)(nil), indexes: []index{
			{name: "idx_audit_ws", columns: []string{"workspace_id", "created_at"}},
			{name: "idx_audit_project", columns: []string{"workspace_id", "project_id", "created_at"}},
		}},
	))
}

type auditLog struct {
	bun.BaseModel `bun:"table:audit_log"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64),default:''"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	WorkflowID    string         `bun:",notnull,type:varchar(64),default:''"`
	ExecutionID   string         `bun:",notnull,type:varchar(64),default:''"`
	UserID        string         `bun:",notnull,type:varchar(64),default:''"`
	Actor         string         `bun:",notnull,type:varchar(16)"`
	TargetName    string         `bun:",notnull,type:varchar(200),default:''"`
	IP            string         `bun:",notnull,type:varchar(64),default:''"`
	Via           string         `bun:",notnull,type:varchar(16),default:''"`
	Action        string         `bun:",notnull,type:varchar(64)"`
	Target        string         `bun:",notnull,type:varchar(200),default:''"`
	Details       map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
}
