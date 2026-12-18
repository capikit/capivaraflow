package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Accounts: people, their sessions in the browser, API keys and invite links.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*users)(nil)},
		table{model: (*sessions)(nil), indexes: []index{
			{name: "idx_sessions_user", columns: []string{"user_id"}},
		}},
		table{model: (*apiKeys)(nil)},
		table{model: (*invites)(nil)},
	))
}

type users struct {
	bun.BaseModel `bun:"table:users"`
	ID            string     `bun:",pk,type:varchar(64)"`
	Email         string     `bun:",notnull,unique,type:varchar(320)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	PasswordHash  string     `bun:",notnull,type:varchar(255)"`
	IsAdmin       bool       `bun:",notnull,default:false"`
	Locale        string     `bun:",notnull,type:varchar(16),default:'en'"`
	Welcomed      bool       `bun:",notnull,default:false"`
	CreatedAt     time.Time  `bun:",notnull"`
	DisabledAt    *time.Time `bun:",nullzero"`
	LastLoginAt   *time.Time `bun:",nullzero"`
}

type sessions struct {
	bun.BaseModel `bun:"table:sessions"`
	ID            string    `bun:",pk,type:varchar(128)"`
	UserID        string    `bun:",notnull,type:varchar(64)"`
	UserAgent     string    `bun:",type:varchar(255)"`
	ExpiresAt     time.Time `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
}

type apiKeys struct {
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
	WorkspaceID   string     `bun:",nullzero,type:varchar(64)"`
	ExpiresAt     *time.Time `bun:",nullzero"`
}

type invites struct {
	bun.BaseModel `bun:"table:invites"`
	ID            string     `bun:",pk,type:varchar(64)"`
	TokenHash     string     `bun:",notnull,unique,type:varchar(128)"`
	Label         string     `bun:",notnull,type:varchar(200)"`
	CreatedBy     string     `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time  `bun:",notnull"`
	ExpiresAt     time.Time  `bun:",notnull"`
	UsedAt        *time.Time `bun:",nullzero"`
	UsedBy        string     `bun:",notnull,type:varchar(320)"`
}
