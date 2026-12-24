package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
	"github.com/uptrace/bun/dialect/mysqldialect"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/driver/sqliteshim"
	"github.com/uptrace/bun/migrate"
)

// Every file of the package is a migration named <YYYYMMDDHHMMSS>_<what>.go,
// with a date that can be read as one and a name in lower snake case, and no
// two migrations share a timestamp.
func TestMigrationFileNames(t *testing.T) {
	name := regexp.MustCompile(`^(20\d{2})(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])([01]\d|2[0-3])[0-5]\d[0-5]\d_[a-z][a-z0-9]*(_[a-z0-9]+)*\.go$`)
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	count := 0
	for _, f := range files {
		n := f.Name()
		if n == "migrations.go" || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if !name.MatchString(n) {
			t.Errorf("%s: name a migration <YYYYMMDDHHMMSS>_<what>.go, e.g. 20270102150405_alter_users_add_phone.go", n)
			continue
		}
		stamp := n[:14]
		if other, ok := seen[stamp]; ok {
			t.Errorf("%s and %s share the timestamp %s", other, n, stamp)
		}
		seen[stamp] = n
		count++
	}
	if got := len(Migrations.Sorted()); got != count {
		t.Errorf("%d migration files but %d registered: each file registers exactly one", count, got)
	}
}

// open is an empty database: SQLite, or one of the server for tests that
// CAPIVARAFLOW_TEST_POSTGRES or CAPIVARAFLOW_TEST_MYSQL names, where each test
// makes a schema or a database of its own.
func open(t *testing.T) *bun.DB {
	t.Helper()
	if dsn := os.Getenv("CAPIVARAFLOW_TEST_POSTGRES"); dsn != "" {
		return openPostgres(t, dsn)
	}
	if dsn := os.Getenv("CAPIVARAFLOW_TEST_MYSQL"); dsn != "" {
		return openMySQL(t, dsn)
	}
	sqldb, err := sql.Open(sqliteshim.ShimName, "file:"+filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	db := bun.NewDB(sqldb, sqlitedialect.New())
	t.Cleanup(func() { db.Close() })
	return db
}

func openPostgres(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	schema := fmt.Sprintf("t%d", time.Now().UnixNano())
	sqldb := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(dsn)))
	sqldb.SetMaxOpenConns(1) // the schema is the connection's
	if _, err := sqldb.Exec("CREATE SCHEMA " + schema + "; SET search_path TO " + schema); err != nil {
		t.Fatal(err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { db.Close() })
	return db
}

func openMySQL(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("mysql", dsn+"?parseTime=true&loc=UTC")
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1) // the database is the connection's
	name := fmt.Sprintf("t%d", time.Now().UnixNano())
	for _, q := range []string{"CREATE DATABASE " + name, "USE " + name} {
		if _, err := sqldb.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db := bun.NewDB(sqldb, mysqldialect.New())
	t.Cleanup(func() { db.Close() })
	return db
}

func tables(t *testing.T, db *bun.DB) []string {
	t.Helper()
	var names []string
	q := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'bun_%' AND name NOT LIKE 'sqlite_%' ORDER BY name"
	switch db.Dialect().Name() {
	case dialect.PG:
		q = "SELECT tablename FROM pg_tables WHERE schemaname = current_schema() AND tablename NOT LIKE 'bun_%' ORDER BY 1"
	case dialect.MySQL:
		q = "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name NOT LIKE 'bun_%' ORDER BY 1"
	}
	if err := db.NewRaw(q).Scan(context.Background(), &names); err != nil {
		t.Fatal(err)
	}
	return names
}

// The migrations apply to an empty database, and going down removes every
// table they made.
func TestUpAndDown(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	m := migrate.NewMigrator(db, Migrations)
	if err := m.Init(ctx); err != nil {
		t.Fatal(err)
	}
	group, err := m.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(group.Migrations) != len(Migrations.Sorted()) {
		t.Fatalf("applied %d of %d", len(group.Migrations), len(Migrations.Sorted()))
	}
	if got := tables(t, db); len(got) < 40 {
		t.Fatalf("only %d tables: %v", len(got), got)
	}
	if _, err := m.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got := tables(t, db); len(got) != 0 {
		t.Fatalf("tables left after going down: %v", got)
	}
}

// A migration that fails leaves nothing of itself behind (it runs in a
// transaction), so it can be fixed and applied again.
func TestCreateTablesIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if db.Dialect().Name() == dialect.MySQL {
		t.Skip("MySQL commits each table on its own")
	}
	type first struct {
		bun.BaseModel `bun:"table:first"`
		ID            string `bun:",pk"`
	}
	up, _ := createTables(
		table{model: (*first)(nil)},
		table{model: (*first)(nil)}, // the same table again: fails
	)
	if err := up(ctx, db); err == nil {
		t.Fatal("creating a table twice should fail")
	}
	if got := tables(t, db); len(got) != 0 {
		t.Fatalf("a failed migration left %v", got)
	}
	// An index that cannot be made fails the migration too.
	up, down := createTables(table{model: (*first)(nil), indexes: []index{{name: "idx_first", columns: []string{"id"}}, {name: "idx_first", columns: []string{"id"}}}})
	if err := up(ctx, db); err == nil {
		t.Fatal("two indexes with one name should fail")
	}
	if got := tables(t, db); len(got) != 0 {
		t.Fatalf("a failed migration left %v", got)
	}
	db.Close()
	if err := down(ctx, db); err == nil {
		t.Fatal("going down on a closed database should fail")
	}
}
