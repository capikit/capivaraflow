package store

import (
	"path/filepath"
	"testing"
)

// A database is named by where it is, never with its password.
func TestWhere(t *testing.T) {
	for _, c := range []struct{ driver, dsn, want string }{
		{"sqlite", "file:/srv/shop/capivaraflow.db?_pragma=foreign_keys(1)", "/srv/shop/capivaraflow.db"},
		{"sqlite", ":memory:", "the sqlite database"},
		{"postgres", "postgres://ana:made-up@db.example.com:5432/shop?sslmode=disable", "db.example.com:5432/shop"},
		{"postgres", "host=db.example.com password=made-up", "the postgres database"},
		{"mysql", "ana:made-up@tcp(db.example.com:3306)/shop?parseTime=true", "db.example.com:3306/shop"},
		{"mariadb", "made-up", "the mariadb database"},
	} {
		if got := Where(c.driver, c.dsn); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.driver, c.dsn, got, c.want)
		}
	}
}

// Only an SQLite file can be missing before the database is opened.
func TestMissing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "shop.db")
	if !Missing("sqlite", "file:"+file+"?mode=rwc") {
		t.Error("a file that does not exist is not missing")
	}
	if Missing("sqlite", ":memory:") || Missing("postgres", "postgres://db.example.com/shop") {
		t.Error("a database in memory or on another server is missing")
	}
	st, err := Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.DB().Ping(); err != nil {
		t.Fatal(err)
	}
	if Missing("sqlite", "file:"+file) {
		t.Error("the file is there and is said to be missing")
	}
}
