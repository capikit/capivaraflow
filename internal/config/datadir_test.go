package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultDataDir(t *testing.T) {
	home := func() (string, error) { return "/home/user", nil }
	none := func(string) bool { return false }
	if d, legacy := defaultDataDir(0, home, none); d != "/opt/capivaraflow/data" || legacy {
		t.Fatalf("root: %s %v", d, legacy)
	}
	if d, legacy := defaultDataDir(1000, home, none); d != filepath.Join("/home/user", ".capivaraflow", "data") || legacy {
		t.Fatalf("user: %s %v", d, legacy)
	}
	// An older release's ./data with a database is kept while the new place is empty.
	old := func(p string) bool { return p == filepath.Join("data", "capivaraflow.db") }
	if d, legacy := defaultDataDir(1000, home, old); d != "data" || !legacy {
		t.Fatalf("legacy: %s %v", d, legacy)
	}
	// Once the new place has a database, it wins.
	both := func(p string) bool { return true }
	if d, legacy := defaultDataDir(1000, home, both); d != filepath.Join("/home/user", ".capivaraflow", "data") || legacy {
		t.Fatalf("both: %s %v", d, legacy)
	}
	noHome := func() (string, error) { return "", errors.New("no home") }
	if d, _ := defaultDataDir(1000, noHome, none); d != "data" {
		t.Fatalf("no home: %s", d)
	}
}

func TestDataDirSetWins(t *testing.T) {
	t.Setenv("CAPIVARAFLOW_DATA_DIR", "/srv/flows")
	if c := Load(New()); c.DataDir != "/srv/flows" || c.DataDirLegacy {
		t.Fatalf("env: %+v", c.DataDir)
	}
}
