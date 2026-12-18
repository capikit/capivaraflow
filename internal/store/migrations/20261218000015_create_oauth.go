package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Programs that sign in to the MCP endpoint, and what each was allowed.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*oauthClients)(nil)},
		table{model: (*oauthGrants)(nil), indexes: []index{
			{name: "idx_oauth_grants_user", columns: []string{"user_id"}},
		}},
	))
}

type oauthClients struct {
	bun.BaseModel `bun:"table:oauth_clients"`
	ID            string     `bun:",pk,type:varchar(64)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	RedirectURIs  string     `bun:",notnull,type:text"`
	CreatedAt     time.Time  `bun:",notnull"`
	LastUsedAt    *time.Time `bun:",nullzero"`
}

type oauthGrants struct {
	bun.BaseModel `bun:"table:oauth_grants"`
	ID            string    `bun:",pk,type:varchar(64)"`
	ClientID      string    `bun:",notnull,type:varchar(64)"`
	UserID        string    `bun:",notnull,type:varchar(64)"`
	KeyID         string    `bun:",notnull,unique,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	RefreshHash   string    `bun:",notnull,type:varchar(128)"`
	ReadOnly      bool      `bun:",notnull,default:false"`
	CreatedAt     time.Time `bun:",notnull"`
	RefreshedAt   time.Time `bun:",notnull"`
	ExpiresAt     time.Time `bun:",notnull"`
}
