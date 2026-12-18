package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Connections, the model providers, and the workspaces' sealed data keys.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*credentials)(nil), indexes: []index{
			{name: "idx_creds_ws", columns: []string{"workspace_id"}},
		}},
		table{model: (*credentialRefs)(nil), indexes: []index{
			{name: "idx_credential_refs_ws_name", columns: []string{"workspace_id", "credential"}},
		}},
		table{model: (*llmProviders)(nil), indexes: []index{
			{name: "idx_providers_ws", columns: []string{"workspace_id"}},
		}},
		table{model: (*dataKeys)(nil), indexes: []index{
			{name: "idx_data_keys_ws", columns: []string{"workspace_id", "active"}},
		}},
	))
}

type credentials struct {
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

type credentialRefs struct {
	bun.BaseModel `bun:"table:credential_refs"`
	OwnerID       string `bun:",pk,type:varchar(64)"`
	Credential    string `bun:",pk,type:varchar(200)"`
	WorkspaceID   string `bun:",notnull,type:varchar(64)"`
	OwnerKind     string `bun:",notnull,type:varchar(16)"`
	OwnerName     string `bun:",notnull,type:varchar(64)"`
}

type llmProviders struct {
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

type dataKeys struct {
	bun.BaseModel `bun:"table:data_keys"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Wrapped       []byte    `bun:",notnull"`
	Active        bool      `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
}
