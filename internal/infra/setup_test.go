package infra

import (
	"context"
	"path/filepath"
	"testing"

	"capivaraflow/internal/store"
)

func setup(t *testing.T) (*Manager, *store.Store) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: st}, st
}
