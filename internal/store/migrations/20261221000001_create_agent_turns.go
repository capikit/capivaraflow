package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The assistant's turns: one row per message the assistant worked on, with
// how it ended and why. Before this the reason lived only in memory, so a
// restart or the next message erased it.
// The table below is a copy of what this migration created: it never
// changes. A later change to it is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*agentTurn)(nil), indexes: []index{
			{name: "idx_agent_turns_conversation", columns: []string{"conversation_id", "started_at"}},
			{name: "idx_agent_turns_status", columns: []string{"status"}},
		}},
	))
}

type agentTurn struct {
	bun.BaseModel  `bun:"table:agent_turns"`
	ID             string     `bun:",pk,type:varchar(64)"`
	WorkspaceID    string     `bun:",notnull,type:varchar(64)"`
	ConversationID string     `bun:",notnull,type:varchar(64)"`
	UserID         string     `bun:",notnull,type:varchar(64),default:''"`
	Status         string     `bun:",notnull,type:varchar(16)"`
	Error          string     `bun:",notnull,type:text,default:('')"`
	Reason         string     `bun:",notnull,type:varchar(32),default:''"`
	StartedAt      time.Time  `bun:",notnull"`
	EndedAt        *time.Time `bun:",nullzero"`
}
