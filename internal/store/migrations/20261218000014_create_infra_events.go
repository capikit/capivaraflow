package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The event history of applications, jobs and routes.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*infraEvents)(nil), indexes: []index{
			{name: "idx_infra_events_object", columns: []string{"workspace_id", "kind", "object_id", "last_seen"}},
			{name: "idx_infra_events_workspace", columns: []string{"workspace_id", "last_seen"}},
			{name: "idx_infra_events_last_seen", columns: []string{"last_seen"}},
		}},
	))
}

type infraEvents struct {
	bun.BaseModel `bun:"table:infra_events"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",notnull,type:varchar(64),default:''"`
	Kind          string    `bun:",notnull,type:varchar(16)"`
	ObjectID      string    `bun:",notnull,type:varchar(64)"`
	ObjectName    string    `bun:",notnull,type:varchar(255),default:''"`
	Type          string    `bun:",notnull,type:varchar(16)"`
	Reason        string    `bun:",notnull,type:varchar(64)"`
	Message       string    `bun:",notnull,type:text"`
	Count         int       `bun:",notnull,default:1"`
	FirstSeen     time.Time `bun:",notnull"`
	LastSeen      time.Time `bun:",notnull"`
}
