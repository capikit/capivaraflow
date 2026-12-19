package migrations

import (
	"time"

	"github.com/uptrace/bun"
)

// The access log of routes: one row per request that came in through a
// route. Rows older than the server's retention are deleted.
// The table below is a copy of what this migration created: it never
// changes. A later change to it is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*routeAccess)(nil), indexes: []index{
			{name: "idx_route_access_route", columns: []string{"workspace_id", "route", "at"}},
			{name: "idx_route_access_at", columns: []string{"at"}},
		}},
	))
}

type routeAccess struct {
	bun.BaseModel `bun:"table:route_access"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Route         string    `bun:",notnull,type:varchar(64)"`
	At            time.Time `bun:",notnull"`
	Method        string    `bun:",notnull,type:varchar(16)"`
	Host          string    `bun:",notnull,type:varchar(255)"`
	Path          string    `bun:",notnull,type:varchar(512)"`
	Status        int       `bun:",notnull"`
	DurationMs    int64     `bun:",notnull"`
	Bytes         int64     `bun:",notnull"`
	IP            string    `bun:",notnull,type:varchar(64)"`
	TLS           bool      `bun:",notnull"`
	Agent         string    `bun:",notnull,type:varchar(255),default:''"`
	// Service: the one the request went to (a split has several).
	Service string `bun:",notnull,type:varchar(64),default:''"`
}
