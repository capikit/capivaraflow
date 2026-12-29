package app

import (
	"context"
	"io"

	"capivaraflow/internal/container"
	"capivaraflow/internal/oci"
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

// madeImages gives backups the images made on this server that containers and
// jobs use.
type madeImages struct {
	engine *container.Native
	inUse  func(ctx context.Context, ws string) (images, workspaces []string, err error)
}

func (m madeImages) Made(ctx context.Context) ([]oci.Copy, error) {
	names, _, err := m.inUse(ctx, "")
	if err != nil {
		return nil, err
	}
	return m.engine.ImageStore().MadeHere(names)
}

func (m madeImages) Layer(id string) (oci.Layer, error) { return m.engine.ImageStore().Layer(id) }

func (m madeImages) PackLayer(ctx context.Context, id string, w io.Writer) error {
	return m.engine.PackLayer(ctx, id, w)
}
