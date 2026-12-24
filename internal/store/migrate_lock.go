package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

// migrationLock names the lock in databases with locks by name.
const migrationLock = 7731_2026

// migrationWait is how long a server waits for another one's migrations.
var migrationWait = time.Minute

// lockMigrations keeps a second server on the same database from migrating
// at the same time. The lock belongs to the process (the data folder on
// SQLite) or to its connection (Postgres, MySQL), so it ends with either: a
// server stopped in the middle never keeps the next one from starting.
func (s *Store) lockMigrations(ctx context.Context) (func(), error) {
	try, unlock := func() (bool, error) { return true, nil }, func() {}
	switch s.driver {
	case "sqlite":
		var path string
		if err := s.db.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path); err != nil {
			return nil, err
		}
		if path == "" { // in memory
			return unlock, nil
		}
		try, unlock = folderLock(path)
	default:
		conn, err := s.db.DB.Conn(ctx)
		if err != nil {
			return nil, err
		}
		take, drop := "SELECT pg_try_advisory_lock($1)", "SELECT pg_advisory_unlock($1)"
		var name any = migrationLock
		if s.driver == "mysql" {
			name = strconv.Itoa(migrationLock) // MariaDB takes only text
			take, drop = "SELECT GET_LOCK(?, 0)", "SELECT RELEASE_LOCK(?)"
		}
		try = func() (bool, error) {
			var got sql.NullBool
			err := conn.QueryRowContext(ctx, take, name).Scan(&got)
			return got.Bool, err
		}
		unlock = func() {
			var ok sql.NullBool
			_ = conn.QueryRowContext(context.WithoutCancel(ctx), drop, name).Scan(&ok)
			conn.Close()
		}
	}
	for end := time.Now().Add(migrationWait); ; {
		ok, err := try()
		if ok && err == nil {
			return unlock, nil
		}
		if err == nil && time.Now().After(end) {
			err = errors.New("another server is migrating this database")
		}
		if err == nil {
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		unlock()
		return nil, err
	}
}
