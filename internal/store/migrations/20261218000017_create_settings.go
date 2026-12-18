package migrations

import "github.com/uptrace/bun"

// The server's settings.
// The tables below are a copy of what this migration created: they never
// change. A later change to these tables is a migration of its own.
func init() {
	Migrations.MustRegister(createTables(
		table{model: (*settings)(nil)},
	))
}

type settings struct {
	bun.BaseModel `bun:"table:settings"`
	Key           string `bun:",pk,type:varchar(128)"`
	Value         string `bun:",notnull,type:text"`
}
