package app

import (
	"path/filepath"
	"testing"

	"capivaraflow/internal/store"
)

func TestModuleChoicesAreKept(t *testing.T) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := moduleChoices{st}
	if m, err := c.Load(); err != nil || len(m) != 0 {
		t.Fatalf("a new server: %v %v", m, err)
	}
	if err := c.Save(map[string]bool{"notion": true, "trello": false}); err != nil {
		t.Fatal(err)
	}
	m, err := c.Load()
	if _, known := m["trello"]; err != nil || !m["notion"] || !known || m["trello"] {
		t.Fatalf("%v %v", m, err)
	}
	if used, err := c.Used(); err != nil || len(used) != 0 {
		t.Fatalf("%v %v", used, err)
	}
}
