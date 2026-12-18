package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Jobs and their runs.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*jobs)(nil), indexes: []index{
			{name: "idx_jobs_ws_name", unique: true, columns: []string{"workspace_id", "name"}},
		}},
		table{model: (*jobRuns)(nil), indexes: []index{
			{name: "idx_job_runs_job", columns: []string{"job_id", "started_at"}},
		}},
	))
}

type jobs struct {
	bun.BaseModel `bun:"table:jobs"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	Name          string         `bun:",notnull,type:varchar(64)"`
	Spec          map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

type jobRuns struct {
	bun.BaseModel `bun:"table:job_runs"`
	ID            string     `bun:",pk,type:varchar(64)"`
	JobID         string     `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string     `bun:",notnull,type:varchar(64)"`
	Trigger       string     `bun:",notnull,type:varchar(16)"`
	Status        string     `bun:",notnull,type:varchar(16)"`
	ExitCode      int        `bun:",notnull,default:0"`
	Error         string     `bun:",notnull,type:text"`
	Output        string     `bun:",notnull,type:text"`
	StartedAt     time.Time  `bun:",notnull"`
	FinishedAt    *time.Time `bun:",nullzero"`
	Attempt       int        `bun:",notnull,default:1"`
	Attempts      int        `bun:",notnull,default:1"`
	RetryOf       string     `bun:",notnull,type:varchar(64),default:''"`
	RetryAt       *time.Time `bun:",nullzero"`
}
