package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
)

func imageBuilds(t *testing.T) (*Store, domain.ImageBuild) {
	t.Helper()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b, err := st.SaveImageBuild(ctx, domain.ImageBuild{WorkspaceID: "ws", Name: "shop", Dockerfile: "FROM alpine:3", ImageID: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	return st, b
}

// Who deletes a definition learns what it had made, whatever they had read
// of it before.
func TestDeleteImageBuildReturnsIt(t *testing.T) {
	st, b := imageBuilds(t)
	ctx := context.Background()
	if _, err := st.DeleteImageBuild(ctx, "other", b.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another workspace's: %v", err)
	}
	if got, err := st.DeleteImageBuild(ctx, "ws", b.ID); err != nil || got.Name != "shop" || got.ImageID != "abc" || got.WorkspaceID != "ws" {
		t.Fatalf("deleted: %+v %v", got, err)
	}
	if _, err := st.DeleteImageBuild(ctx, "ws", b.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
}
