package migrations

import (
	"encoding/json"
	"time"

	"github.com/uptrace/bun"
)

// What a run that waits did so far, one row per step, so that it goes on
// after the server restarts (engine/kept.go).
// The table below is a copy of what this migration created: it never
// changes. A later change to it is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*pausedSteps)(nil), indexes: []index{
			{name: "idx_paused_steps_execution", columns: []string{"execution_id"}},
		}},
	))
}

type pausedSteps struct {
	bun.BaseModel `bun:"table:paused_steps"`
	ID            string          `bun:",pk,type:varchar(64)"`
	ExecutionID   string          `bun:",notnull,type:varchar(64)"`
	Path          string          `bun:",notnull,type:text"`
	Data          json.RawMessage `bun:",notnull,type:json"`
	CreatedAt     time.Time       `bun:",notnull"`
}
