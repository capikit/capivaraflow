package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The assistant's conversations and their messages.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*conversations)(nil), indexes: []index{
			{name: "idx_conv_wf", columns: []string{"workflow_id"}},
		}},
		table{model: (*messages)(nil), indexes: []index{
			{name: "idx_msg_conv", columns: []string{"conversation_id", "created_at"}},
		}},
	))
}

type conversations struct {
	bun.BaseModel `bun:"table:conversations"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	WorkflowID    string    `bun:",notnull,type:varchar(64)"`
	Title         string    `bun:",notnull,type:varchar(300)"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
	RoomID        string    `bun:",nullzero,type:varchar(64)"`
}

type messages struct {
	bun.BaseModel  `bun:"table:messages"`
	ID             string         `bun:",pk,type:varchar(64)"`
	ConversationID string         `bun:",notnull,type:varchar(64)"`
	Role           string         `bun:",notnull,type:varchar(16)"`
	Parts          map[string]any `bun:",type:json"`
	Provider       string         `bun:",notnull,type:varchar(64),default:''"`
	Model          string         `bun:",notnull,type:varchar(200),default:''"`
	InputTokens    int            `bun:",notnull,default:0"`
	OutputTokens   int            `bun:",notnull,default:0"`
	CreatedAt      time.Time      `bun:",notnull"`
}
