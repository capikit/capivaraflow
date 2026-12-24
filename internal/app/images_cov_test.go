package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A build from a volume needs the workspace's volume, and its folder.
func TestImageBuilderContextVolumeCov(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: "w1", Kind: "volume", Name: "data", Ref: "ws-w1_data"}); err != nil {
		t.Fatal(err)
	}
	// An engine with no volumes on disk.
	b := imageBuilder{engine: &container.Native{}, store: st}
	def := domain.ImageBuild{WorkspaceID: "w1", Name: "api", Context: &domain.BuildContext{Volume: "missing", Dockerfile: "Dockerfile"}}
	if _, err := b.BuildImage(ctx, def, false, nil); err == nil || !strings.Contains(err.Error(), "not one of this workspace's volumes") {
		t.Fatalf("unknown volume: %v", err)
	}
	// Another workspace's volume is not this one's.
	def.WorkspaceID, def.Context.Volume = "w2", "data"
	if _, err := b.BuildImage(ctx, def, false, nil); err == nil || !strings.Contains(err.Error(), "not one of this workspace's volumes") {
		t.Fatalf("another workspace's volume: %v", err)
	}
	// One nothing used yet is made, empty: what is missing is the Dockerfile.
	t.Chdir(t.TempDir())
	def.WorkspaceID = "w1"
	if _, err := b.BuildImage(ctx, def, false, nil); err == nil || !strings.Contains(err.Error(), "Dockerfile is not among the files of volume data yet") {
		t.Fatalf("volume with no folder: %v", err)
	}
}
