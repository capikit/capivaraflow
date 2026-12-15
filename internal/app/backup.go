package app

import (
	"context"

	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// snapshots gives the backup manager consistent copies of the live SQLite
// files (VACUUM INTO), without stopping the server.
type snapshots struct {
	st *store.Store
	ud *userdata.Store
}

func (s snapshots) Database(ctx context.Context, dst string) error {
	_, err := s.st.DB().ExecContext(ctx, "VACUUM INTO ?", dst)
	return err
}

func (s snapshots) Workspaces() ([]string, error) { return s.ud.Workspaces() }

func (s snapshots) Workspace(ctx context.Context, ws, dst string) error {
	return s.ud.Snapshot(ctx, ws, dst)
}
