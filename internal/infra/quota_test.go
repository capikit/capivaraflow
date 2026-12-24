package infra

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/orchestrator"
)

func TestWorkspaceQuota(t *testing.T) {
	m, st := setup(t)
	m.Orch = orchestrator.New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	app := func(name string, replicas int, mem int64) domain.Service {
		return domain.Service{WorkspaceID: "ws", Name: name, Image: "nginx", Replicas: replicas, MemoryMB: mem, Restart: "always", Network: "private"}
	}
	// Made before the quota: it has no memory limit.
	if _, _, err := m.Workloads().SaveService(ctx, app("old", 1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Workloads().SetQuota(ctx, "ws", domain.Quota{MemoryMB: 1024, Replicas: 4}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Workloads().SaveService(ctx, app("web", 2, 0)); err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("no limit under a memory quota: %v", err)
	}
	if _, _, err := m.Workloads().SaveService(ctx, app("web", 2, 512)); err != nil {
		t.Fatalf("within the quota: %v", err)
	}
	if _, _, err := m.Workloads().SaveService(ctx, app("web", 3, 512)); err == nil || !strings.Contains(err.Error(), "over the workspace's quota") {
		t.Fatalf("over the quota: %v", err)
	}
	// Another workspace is not affected.
	other := app("web", 9, 0)
	other.WorkspaceID = "other"
	if _, _, err := m.Workloads().SaveService(ctx, other); err != nil {
		t.Fatalf("other workspace: %v", err)
	}
	v, err := m.Workloads().Quota(ctx, "ws")
	if err != nil || v.Used.MemoryMB != 1024 || v.Used.Replicas != 3 || len(v.Unlimited) != 1 || v.Unlimited[0] != "old" {
		t.Fatalf("view %+v %v", v, err)
	}
	// Lowered below use: shrinking still works, growing does not.
	if _, err := m.Workloads().SetQuota(ctx, "ws", domain.Quota{MemoryMB: 256}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Workloads().SaveService(ctx, app("web", 1, 512)); err != nil {
		t.Fatalf("shrinking over a lowered quota: %v", err)
	}
	job := domain.Job{WorkspaceID: "ws", Name: "big", Image: "alpine", MemoryMB: 512}
	if _, err := m.Workloads().SaveJob(ctx, job); err == nil {
		t.Fatal("a job bigger than the quota was saved")
	}
	// All zero removes it.
	if v, err := m.Workloads().SetQuota(ctx, "ws", domain.Quota{}); err != nil || !v.Quota.Empty() {
		t.Fatalf("remove: %+v %v", v, err)
	}
	if _, _, err := m.Workloads().SaveService(ctx, app("web", 5, 0)); err != nil {
		t.Fatalf("no quota: %v", err)
	}
}
