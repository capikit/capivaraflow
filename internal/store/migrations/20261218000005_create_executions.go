package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Runs of workflows and the result of each step.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*executions)(nil), indexes: []index{
			{name: "idx_exec_wf", columns: []string{"workflow_id", "created_at"}},
			{name: "idx_exec_ws", columns: []string{"workspace_id", "created_at"}},
			{name: "idx_exec_status", columns: []string{"status"}},
		}},
		table{model: (*nodeRuns)(nil), indexes: []index{
			{name: "idx_noderuns_exec", columns: []string{"execution_id"}},
		}},
	))
}

type executions struct {
	bun.BaseModel `bun:"table:executions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	WorkflowID    string         `bun:",notnull,type:varchar(64)"`
	VersionID     *string        `bun:",type:varchar(64)"`
	Status        string         `bun:",notnull,type:varchar(16)"`
	Mode          string         `bun:",notnull,type:varchar(16)"`
	Graph         map[string]any `bun:",type:json"`
	TriggerData   map[string]any `bun:",type:json"`
	StartNode     string         `bun:",notnull,type:varchar(64),default:''"`
	CheckRun      bool           `bun:"check_run,notnull"`
	Error         string         `bun:",notnull,type:text"`
	CreatedBy     string         `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time      `bun:",notnull"`
	StartedAt     *time.Time     `bun:",nullzero"`
	FinishedAt    *time.Time     `bun:",nullzero"`
}

type nodeRuns struct {
	bun.BaseModel `bun:"table:node_runs"`
	ID            string         `bun:",pk,type:varchar(64)"`
	ExecutionID   string         `bun:",notnull,type:varchar(64)"`
	NodeID        string         `bun:",notnull,type:varchar(64)"`
	NodeName      string         `bun:",notnull,type:varchar(200)"`
	Status        string         `bun:",notnull,type:varchar(16)"`
	Input         map[string]any `bun:",type:json"`
	Output        map[string]any `bun:",type:json"`
	Error         string         `bun:",notnull,type:text"`
	StartedAt     time.Time      `bun:",notnull"`
	FinishedAt    *time.Time     `bun:",nullzero"`
	DurationMs    int64          `bun:",notnull,default:0"`
	Logs          map[string]any `bun:",type:json"`
	CheckPart     string         `bun:"check_part,notnull,type:varchar(16)"`
}
