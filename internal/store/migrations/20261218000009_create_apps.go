package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// Apps, their share links, and the pictures they show.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*apps)(nil), indexes: []index{
			{name: "idx_apps_ws_slug", unique: true, columns: []string{"workspace_id", "slug"}},
		}},
		table{model: (*appLinks)(nil), indexes: []index{
			{name: "idx_app_links_app", columns: []string{"app_id"}},
		}},
		table{model: (*media)(nil), indexes: []index{
			{name: "idx_media_ws", columns: []string{"workspace_id", "created_at"}},
		}},
	))
}

type apps struct {
	bun.BaseModel `bun:"table:apps"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	Slug          string         `bun:",notnull,type:varchar(64)"`
	Name          string         `bun:",notnull,type:varchar(200)"`
	Access        string         `bun:",notnull,type:varchar(16)"`
	Spec          map[string]any `bun:",type:json"`
	CreatedBy     string         `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

type appLinks struct {
	bun.BaseModel `bun:"table:app_links"`
	ID            string     `bun:",pk,type:varchar(64)"`
	AppID         string     `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string     `bun:",notnull,type:varchar(64)"`
	TokenHash     string     `bun:",notnull,unique,type:varchar(128)"`
	Label         string     `bun:",notnull,type:varchar(200)"`
	CreatedBy     string     `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time  `bun:",notnull"`
	LastUsedAt    *time.Time `bun:",nullzero"`
}

type media struct {
	bun.BaseModel `bun:"table:media"`
	ID            string    `bun:",pk,type:varchar(32)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Type          string    `bun:",notnull,type:varchar(32)"`
	Size          int64     `bun:",notnull,default:0"`
	CreatedBy     string    `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time `bun:",notnull"`
}
