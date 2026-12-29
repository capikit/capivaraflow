// Package store persists domain entities using bun, which lets the same code
// run on SQLite (default), PostgreSQL and MySQL/MariaDB.
//
// One file per resource, named after its table (users.go: users,
// api_keys.go: api_keys…), holds the resource's row type and its queries.
// Row types are the persistence shape of domain entities: keeping them apart
// from the domain structs keeps bun's tags out of the domain layer. The
// schema itself lives in package migrations; schema_test.go fails when a row
// type and the migrated database disagree.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/mysqldialect"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/driver/sqliteshim"

	"capivaraflow/internal/domain"
)

func deleteOne(ctx context.Context, q *bun.DeleteQuery) error {
	res, err := q.Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Store is the database gateway.
type Store struct {
	db *bun.DB
	// rd answers reads. On SQLite in WAL mode it is a pool of read-only
	// connections of its own, so a page being read never waits behind a
	// write (a large execution being saved); elsewhere it is db itself.
	rd     *bun.DB
	driver string
}

// sqliteReaders is how many reads SQLite answers at once.
const sqliteReaders = 4

// Open connects to the configured database.
func Open(driver, dsn string) (*Store, error) {
	var (
		sqldb *sql.DB
		db    *bun.DB
		err   error
	)
	switch driver {
	case "sqlite":
		if p := sqlitePath(dsn); p != "" {
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return nil, fmt.Errorf("create data dir: %w", err)
			}
		}
		sqldb, err = sql.Open(sqliteshim.ShimName, dsn)
		if err != nil {
			return nil, err
		}
		// SQLite allows one writer: a single connection avoids SQLITE_BUSY
		// storms; WAL keeps reads fast.
		sqldb.SetMaxOpenConns(1)
		db = bun.NewDB(sqldb, sqlitedialect.New())
	case "postgres", "postgresql":
		sqldb = sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(dsn)))
		db = bun.NewDB(sqldb, pgdialect.New())
		driver = "postgres"
	case "mysql", "mariadb":
		if !strings.Contains(dsn, "parseTime") {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn += sep + "parseTime=true&loc=UTC"
		}
		sqldb, err = sql.Open("mysql", dsn)
		if err != nil {
			return nil, err
		}
		db = bun.NewDB(sqldb, mysqldialect.New(mysqldialect.WithTimeLocation("UTC"))) // else a local time is kept as if it were UTC
		driver = "mysql"
	default:
		return nil, fmt.Errorf("unsupported database driver %q (use sqlite, postgres or mysql)", driver)
	}
	if driver != "sqlite" {
		sqldb.SetMaxOpenConns(25)
		sqldb.SetConnMaxIdleTime(5 * time.Minute)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("connect to %s: %w", driver, err)
	}
	st := &Store{db: db, rd: db, driver: driver}
	if driver == "sqlite" {
		if rd, err := openSQLiteReaders(ctx, db, dsn); err != nil {
			db.Close()
			return nil, err
		} else if rd != nil {
			st.rd = rd
		}
	}
	return st, nil
}

// openSQLiteReaders opens the read-only pool of a database kept in a file
// in WAL mode, where readers and the writer do not block each other. It
// returns nil when reads must stay on the writer's connection: a database
// in memory (each connection would see its own) or one WAL cannot be set on.
func openSQLiteReaders(ctx context.Context, w *bun.DB, dsn string) (*bun.DB, error) {
	if sqlitePath(dsn) == "" || strings.Contains(dsn, "mode=memory") {
		return nil, nil
	}
	var mode string
	if err := w.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil || !strings.EqualFold(mode, "wal") {
		return nil, nil
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	rdsn := dsn + sep + "_pragma=query_only(1)"
	if !strings.Contains(dsn, "busy_timeout") {
		rdsn += "&_pragma=busy_timeout(10000)"
	}
	sqldb, err := sql.Open(sqliteshim.ShimName, rdsn)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(sqliteReaders)
	sqldb.SetMaxIdleConns(sqliteReaders)
	rd := bun.NewDB(sqldb, sqlitedialect.New())
	if err := rd.PingContext(ctx); err != nil {
		rd.Close()
		return nil, fmt.Errorf("open sqlite readers: %w", err)
	}
	return rd, nil
}

// Close closes the connection pools.
func (s *Store) Close() error {
	if s.rd != s.db {
		s.rd.Close()
	}
	return s.db.Close()
}

// Driver returns the normalized driver name.
func (s *Store) Driver() string { return s.driver }

// DB exposes the bun handle for migrations and tests.
func (s *Store) DB() *bun.DB { return s.db }

// Tx runs fn inside a transaction.
func (s *Store) Tx(ctx context.Context, fn func(ctx context.Context, tx bun.Tx) error) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error { return fn(ctx, tx) })
}

// Missing reports whether the database is an SQLite file that does not exist
// yet: Open would make an empty one.
func Missing(driver, dsn string) bool {
	if driver != "sqlite" {
		return false
	}
	p := sqlitePath(dsn)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return errors.Is(err, fs.ErrNotExist)
}

// Where says which database a connection string means, without the password:
// the file of SQLite, or the server and the name of the database.
func Where(driver, dsn string) string {
	switch driver {
	case "sqlite":
		if p := sqlitePath(dsn); p != "" {
			return p
		}
	case "mysql", "mariadb":
		if c, err := mysql.ParseDSN(dsn); err == nil {
			return c.Addr + "/" + c.DBName
		}
	default:
		if u, err := url.Parse(dsn); err == nil && u.Host != "" {
			return u.Host + u.Path
		}
	}
	return "the " + driver + " database"
}

func sqlitePath(dsn string) string {
	p := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	if p == "" || p == ":memory:" {
		return ""
	}
	return p
}

// notFound maps sql.ErrNoRows to domain.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// isUnique detects unique-constraint violations on every supported driver.
func isUnique(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "unique") || strings.Contains(m, "duplicate")
}

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
