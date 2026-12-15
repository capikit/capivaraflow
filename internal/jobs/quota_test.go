package jobs

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func TestRunsShareTheWorkspaceQuota(t *testing.T) {
	g := fakeSetup(t, false)
	ctx := context.Background()
	if _, _, err := g.st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 1, MemoryMB: 512, Restart: "always", Network: "private"}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.st.SaveQuota(ctx, "ws", domain.Quota{MemoryMB: 1024}); err != nil {
		t.Fatal(err)
	}
	j := domain.Job{WorkspaceID: "ws", Name: "batch", MemoryMB: 512}
	release, err := g.r.admit(ctx, j, "run1")
	if err != nil {
		t.Fatalf("first run fits: %v", err)
	}
	if _, err := g.r.admit(ctx, j, "run2"); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("second run should not fit: %v", err)
	}
	release()
	if _, err := g.r.admit(ctx, j, "run3"); err != nil {
		t.Fatalf("fits again once the first ended: %v", err)
	}
	// Another workspace has no quota.
	if _, err := g.r.admit(ctx, domain.Job{WorkspaceID: "other", MemoryMB: 4096}, "run4"); err != nil {
		t.Fatal(err)
	}
}
