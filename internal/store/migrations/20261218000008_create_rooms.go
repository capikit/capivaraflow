package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Rooms: discussions of several agents and people, and the tasks they approve.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*rooms)(nil), indexes: []index{
			{name: "idx_rooms_ws", columns: []string{"workspace_id"}},
			{name: "idx_rooms_workflow", unique: true, columns: []string{"workflow_id"}},
		}},
		table{model: (*roomParticipants)(nil), indexes: []index{
			{name: "idx_room_participants_room", columns: []string{"room_id"}},
		}},
		table{model: (*roomMessages)(nil), indexes: []index{
			{name: "idx_room_messages_room", columns: []string{"room_id", "seq"}},
		}},
		table{model: (*roomTasks)(nil), indexes: []index{
			{name: "idx_room_tasks_room", columns: []string{"room_id"}},
		}},
	))
}

type rooms struct {
	bun.BaseModel `bun:"table:rooms"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	WorkflowID    string         `bun:",nullzero,type:varchar(64)"`
	Name          string         `bun:",notnull,type:varchar(200)"`
	CreatedBy     string         `bun:",notnull,type:varchar(64)"`
	PlainCalls    string         `bun:",notnull,type:varchar(16),default:'everyone'"`
	Acknowledged  map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

type roomParticipants struct {
	bun.BaseModel `bun:"table:room_participants"`
	ID            string    `bun:",pk,type:varchar(64)"`
	RoomID        string    `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(64)"`
	ProviderID    string    `bun:",notnull,type:varchar(64)"`
	Model         string    `bun:",notnull,type:varchar(200),default:''"`
	Instruction   string    `bun:",notnull,type:text"`
	Position      int       `bun:",notnull,default:0"`
	CreatedAt     time.Time `bun:",notnull"`
}

type roomMessages struct {
	bun.BaseModel `bun:"table:room_messages"`
	ID            string         `bun:",pk,type:varchar(64)"`
	RoomID        string         `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	Seq           int64          `bun:",notnull"`
	AuthorKind    string         `bun:",notnull,type:varchar(16)"`
	AuthorID      string         `bun:",notnull,type:varchar(64)"`
	AuthorName    string         `bun:",notnull,type:varchar(200)"`
	Provider      string         `bun:",notnull,type:varchar(64),default:''"`
	Model         string         `bun:",notnull,type:varchar(200),default:''"`
	Text          string         `bun:",notnull,type:text"`
	ReplyTo       string         `bun:",notnull,type:varchar(64),default:''"`
	RoundID       string         `bun:",notnull,type:varchar(64),default:''"`
	Kind          string         `bun:",notnull,type:varchar(16),default:'message'"`
	State         string         `bun:",notnull,type:varchar(16),default:''"`
	Error         string         `bun:",notnull,type:text"`
	Decision      bool           `bun:",notnull,default:false"`
	Mentions      map[string]any `bun:",type:json"`
	TaskID        string         `bun:",notnull,type:varchar(64),default:''"`
	InputTokens   int            `bun:",notnull,default:0"`
	OutputTokens  int            `bun:",notnull,default:0"`
	CreatedAt     time.Time      `bun:",notnull"`
}

type roomTasks struct {
	bun.BaseModel   `bun:"table:room_tasks"`
	ID              string    `bun:",pk,type:varchar(64)"`
	RoomID          string    `bun:",notnull,type:varchar(64)"`
	WorkspaceID     string    `bun:",notnull,type:varchar(64)"`
	MessageID       string    `bun:",notnull,type:varchar(64),default:''"`
	AssigneeID      string    `bun:",notnull,type:varchar(64)"`
	Scope           string    `bun:",notnull,type:text"`
	WorkflowID      string    `bun:",notnull,type:varchar(64),default:''"`
	State           string    `bun:",notnull,type:varchar(16)"`
	CreatedBy       string    `bun:",notnull,type:varchar(64)"`
	ApprovedBy      string    `bun:",notnull,type:varchar(64),default:''"`
	ConversationID  string    `bun:",notnull,type:varchar(64),default:''"`
	ResultMessageID string    `bun:",notnull,type:varchar(64),default:''"`
	Error           string    `bun:",notnull,type:text"`
	CreatedAt       time.Time `bun:",notnull"`
	UpdatedAt       time.Time `bun:",notnull"`
}
