package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Workflows, their published versions, and what their triggers remember.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*workflows)(nil), indexes: []index{
			{name: "idx_workflows_ws", columns: []string{"workspace_id", "updated_at"}},
			{name: "idx_workflows_project", columns: []string{"project_id", "folder_id"}},
		}},
		table{model: (*workflowVersions)(nil), indexes: []index{
			{name: "idx_versions_wf", columns: []string{"workflow_id", "number"}},
		}},
		table{model: (*triggerStates)(nil)},
		table{model: (*triggerEvents)(nil), indexes: []index{
			{name: "idx_trigger_events_seen", columns: []string{"seen_at"}},
		}},
	))
}

type workflows struct {
	bun.BaseModel      `bun:"table:workflows"`
	ID                 string         `bun:",pk,type:varchar(64)"`
	WorkspaceID        string         `bun:",notnull,type:varchar(64)"`
	ProjectID          string         `bun:",notnull,default:'',type:varchar(64)"`
	FolderID           string         `bun:",notnull,default:'',type:varchar(64)"`
	Name               string         `bun:",notnull,type:varchar(200)"`
	Description        string         `bun:",notnull,type:text"`
	Graph              map[string]any `bun:",type:json"`
	Revision           int            `bun:",notnull,default:0"`
	Active             bool           `bun:",notnull,default:false"`
	PublishedVersionID *string        `bun:",type:varchar(64)"`
	PublishedRevision  int            `bun:",notnull,default:0"`
	ErrorWorkflowID    string         `bun:",notnull,default:'',type:varchar(64)"`
	CreatedBy          string         `bun:",notnull,type:varchar(64)"`
	CreatedAt          time.Time      `bun:",notnull"`
	UpdatedAt          time.Time      `bun:",notnull"`
}

type workflowVersions struct {
	bun.BaseModel `bun:"table:workflow_versions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkflowID    string         `bun:",notnull,type:varchar(64)"`
	Number        int            `bun:",notnull"`
	Graph         map[string]any `bun:",type:json"`
	Message       string         `bun:",notnull,type:text"`
	CreatedBy     string         `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time      `bun:",notnull"`
}

type triggerStates struct {
	bun.BaseModel `bun:"table:trigger_states"`
	WorkflowID    string         `bun:",pk,type:varchar(64)"`
	NodeID        string         `bun:",pk,type:varchar(64)"`
	State         map[string]any `bun:",type:json"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

type triggerEvents struct {
	bun.BaseModel `bun:"table:trigger_events"`
	WorkflowID    string    `bun:",pk,type:varchar(64)"`
	EventKey      string    `bun:",pk,type:varchar(64)"`
	SeenAt        time.Time `bun:",notnull"`
}
