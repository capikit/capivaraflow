package store

import (
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Row types are the persistence shape of domain entities. Keeping them apart
// from domain structs lets the schema evolve without leaking tags into the
// domain layer.

type userRow struct {
	bun.BaseModel `bun:"table:users"`
	ID            string    `bun:",pk,type:varchar(64)"`
	Email         string    `bun:",notnull,unique,type:varchar(320)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	PasswordHash  string    `bun:",notnull,type:varchar(255)"`
	IsAdmin       bool      `bun:",notnull,default:false"`
	Locale        string    `bun:",notnull,type:varchar(16),default:'en'"`
	Welcomed      bool      `bun:",notnull,default:false"`
	CreatedAt     time.Time `bun:",notnull"`
	// Added by 20261216000001_user_state.
	DisabledAt  *time.Time `bun:",nullzero"`
	LastLoginAt *time.Time `bun:",nullzero"`
}

type sessionRow struct {
	bun.BaseModel `bun:"table:sessions"`
	ID            string    `bun:",pk,type:varchar(128)"` // sha256 of the token
	UserID        string    `bun:",notnull,type:varchar(64)"`
	UserAgent     string    `bun:",type:varchar(255)"`
	ExpiresAt     time.Time `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
}

type apiKeyRow struct {
	bun.BaseModel `bun:"table:api_keys"`
	ID            string     `bun:",pk,type:varchar(64)"`
	UserID        string     `bun:",notnull,type:varchar(64)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	Prefix        string     `bun:",notnull,type:varchar(32)"`
	KeyHash       string     `bun:",notnull,unique,type:varchar(128)"`
	Scopes        string     `bun:",notnull,default:'api',type:varchar(64)"`
	ReadOnly      bool       `bun:",notnull,default:false"`
	LastUsedAt    *time.Time `bun:",nullzero"`
	CreatedAt     time.Time  `bun:",notnull"`
	// Added by 20261217000001_mcp_oauth: a key bound to one workspace (empty:
	// every workspace of its user), and when its secret stops working (nil:
	// never). Keys minted by MCP sign-in have both.
	WorkspaceID string     `bun:",nullzero,type:varchar(64)"`
	ExpiresAt   *time.Time `bun:",nullzero"`
}

type workspaceRow struct {
	bun.BaseModel `bun:"table:workspaces"`
	ID            string    `bun:",pk,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type memberRow struct {
	bun.BaseModel `bun:"table:workspace_members"`
	WorkspaceID   string    `bun:",pk,type:varchar(64)"`
	UserID        string    `bun:",pk,type:varchar(64)"`
	Role          string    `bun:",notnull,type:varchar(16)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type workflowRow struct {
	bun.BaseModel      `bun:"table:workflows"`
	ID                 string       `bun:",pk,type:varchar(64)"`
	WorkspaceID        string       `bun:",notnull,type:varchar(64)"`
	ProjectID          string       `bun:",notnull,default:'',type:varchar(64)"`
	FolderID           string       `bun:",notnull,default:'',type:varchar(64)"`
	Name               string       `bun:",notnull,type:varchar(200)"`
	Description        string       `bun:",notnull,type:text"`
	Graph              domain.Graph `bun:",type:json"`
	Revision           int          `bun:",notnull,default:0"`
	Active             bool         `bun:",notnull,default:false"`
	PublishedVersionID *string      `bun:",type:varchar(64)"`
	PublishedRevision  int          `bun:",notnull,default:0"`
	ErrorWorkflowID    string       `bun:",notnull,default:'',type:varchar(64)"`
	CreatedBy          string       `bun:",notnull,type:varchar(64)"`
	CreatedAt          time.Time    `bun:",notnull"`
	UpdatedAt          time.Time    `bun:",notnull"`
}

type versionRow struct {
	bun.BaseModel `bun:"table:workflow_versions"`
	ID            string       `bun:",pk,type:varchar(64)"`
	WorkflowID    string       `bun:",notnull,type:varchar(64)"`
	Number        int          `bun:",notnull"`
	Graph         domain.Graph `bun:",type:json"`
	Message       string       `bun:",notnull,type:text"`
	CreatedBy     string       `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time    `bun:",notnull"`
}

type executionRow struct {
	bun.BaseModel `bun:"table:executions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	WorkflowID    string         `bun:",notnull,type:varchar(64)"`
	VersionID     *string        `bun:",type:varchar(64)"`
	Status        string         `bun:",notnull,type:varchar(16)"`
	Mode          string         `bun:",notnull,type:varchar(16)"`
	Graph         domain.Graph   `bun:",type:json"`
	TriggerData   map[string]any `bun:",type:json"`
	StartNode     string         `bun:",notnull,type:varchar(64),default:''"`
	CheckRun      bool           `bun:"check_run,notnull"`
	Error         string         `bun:",notnull,type:text"`
	CreatedBy     string         `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time      `bun:",notnull"`
	StartedAt     *time.Time     `bun:",nullzero"`
	FinishedAt    *time.Time     `bun:",nullzero"`
}

type nodeRunRow struct {
	bun.BaseModel `bun:"table:node_runs"`
	ID            string                   `bun:",pk,type:varchar(64)"`
	ExecutionID   string                   `bun:",notnull,type:varchar(64)"`
	NodeID        string                   `bun:",notnull,type:varchar(64)"`
	NodeName      string                   `bun:",notnull,type:varchar(200)"`
	Status        string                   `bun:",notnull,type:varchar(16)"`
	Input         []domain.Item            `bun:",type:json"`
	Output        map[string][]domain.Item `bun:",type:json"`
	Error         string                   `bun:",notnull,type:text"`
	StartedAt     time.Time                `bun:",notnull"`
	FinishedAt    *time.Time               `bun:",nullzero"`
	DurationMs    int64                    `bun:",notnull,default:0"`
	Logs          []domain.LogLine         `bun:",type:json"`
	CheckPart     string                   `bun:"check_part,notnull,type:varchar(16)"`
}

type credentialRow struct {
	bun.BaseModel `bun:"table:credentials"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Type          string    `bun:",notnull,type:varchar(64)"`
	Data          []byte    `bun:",notnull"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}

type providerRow struct {
	bun.BaseModel `bun:"table:llm_providers"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Kind          string    `bun:",notnull,type:varchar(32)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	BaseURL       string    `bun:",notnull,type:varchar(500)"`
	APIKey        []byte    `bun:",nullzero"`
	DefaultModel  string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type conversationRow struct {
	bun.BaseModel `bun:"table:conversations"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	WorkflowID    string    `bun:",notnull,type:varchar(64)"`
	Title         string    `bun:",notnull,type:varchar(300)"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
	// RoomID is set on the conversation a room task runs in; empty on a
	// workflow's own conversation.
	RoomID string `bun:",nullzero,type:varchar(64)"`
}

type messageRow struct {
	bun.BaseModel  `bun:"table:messages"`
	ID             string    `bun:",pk,type:varchar(64)"`
	ConversationID string    `bun:",notnull,type:varchar(64)"`
	Role           string    `bun:",notnull,type:varchar(16)"`
	Parts          []any     `bun:",type:json"`
	Provider       string    `bun:",notnull,type:varchar(64),default:''"`
	Model          string    `bun:",notnull,type:varchar(200),default:''"`
	InputTokens    int       `bun:",notnull,default:0"`
	OutputTokens   int       `bun:",notnull,default:0"`
	CreatedAt      time.Time `bun:",notnull"`
}

type auditRow struct {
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

type settingRow struct {
	bun.BaseModel `bun:"table:settings"`
	Key           string `bun:",pk,type:varchar(128)"`
	Value         string `bun:",notnull,type:text"`
}
