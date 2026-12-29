package infra

import (
	"capivaraflow/internal/infra/supply"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/orchestrator"
)

// fakeEngine implements what usage and image collection need; any other
// Engine method panics (nil embedded interface).
type fakeEngine struct {
	container.Engine
	prune   container.ImagePrune
	disk    container.DiskStat
	ctrs    []container.Info
	usage   []container.Usage
	noUsage bool
}

func (f *fakeEngine) PruneImages(_ context.Context, p container.ImagePrune) (container.PruneResult, error) {
	f.prune = p
	return container.PruneResult{Removed: []container.RemovedImage{{ID: "sha256:0123456789abcdef", Tags: []string{"old:1"}, SizeMB: 10}}}, nil
}

func (f *fakeEngine) ImageDisk() (container.DiskStat, error) { return f.disk, nil }

func (f *fakeEngine) List(context.Context, map[string]string, bool) ([]container.Info, error) {
	return f.ctrs, nil
}

func (f *fakeEngine) Usage(context.Context, []string) ([]container.Usage, error) {
	if f.noUsage {
		return nil, container.ErrUsageUnavailable
	}
	return f.usage, nil
}

// Everything an application, job or image definition names, in any
// workspace, is kept by the collector.
func TestPruneKeepsReferencedImages(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws1", Name: "web", Image: "nginx:1.27", Replicas: 1, Restart: "always", Network: "private",
		Helpers: []domain.Helper{{Name: "prepare", Image: "local/prepare:latest", Once: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws2", Name: "backup", Image: "alpine:3", Helpers: []domain.Helper{{Name: "key", Image: "local/key:latest", Once: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveImageBuild(ctx, domain.ImageBuild{WorkspaceID: "ws1", Name: "tools", Dockerfile: "FROM python:3.12-slim AS base\nRUN true\nFROM base\n"}); err != nil {
		t.Fatal(err)
	}
	// The images of its versions: 1 and 3 worked, 2 did not, 4 is on its way.
	shop := domain.Service{WorkspaceID: "ws1", Name: "shop", Image: "local/shop:latest", Replicas: 1, Restart: "always", Network: "private"}
	for i, state := range []string{domain.RolloutComplete, domain.RolloutFailed, domain.RolloutComplete, domain.RolloutProgressing} {
		shop.Env = map[string]string{"RELEASE": fmt.Sprint(i + 1)}
		s, _, err := st.SaveService(ctx, shop)
		if err != nil || s.Revision != i+1 {
			t.Fatalf("version %d: %d %v", i+1, s.Revision, err)
		}
		if err := errors.Join(st.SetRevisionState(ctx, s.ID, i+1, state, ""), st.SetRevisionImage(ctx, s.ID, i+1, fmt.Sprintf("sha256:image%d", i+1))); err != nil {
			t.Fatal(err)
		}
	}
	eng := &fakeEngine{disk: container.DiskStat{Used: 90, Avail: 10}}
	m.Engine, m.ImageGC = eng, supply.ImageGC{HighPercent: 85, LowPercent: 80}

	res, err := m.Supply().PruneImages(ctx, false)
	if err != nil || len(res.Removed) != 1 {
		t.Fatalf("prune: %+v %v", res, err)
	}
	for _, want := range []string{"nginx:1.27", "alpine:3", "local/tools:latest", "python:3.12-slim", "local/prepare:latest", "local/key:latest",
		"local/shop:latest", "sha256:image4", "sha256:image3"} {
		if !slices.Contains(eng.prune.Keep, want) {
			t.Errorf("keep %v misses %s", eng.prune.Keep, want)
		}
	}
	for _, old := range []string{"sha256:image1", "sha256:image2"} {
		if slices.Contains(eng.prune.Keep, old) {
			t.Errorf("keep %v has %s, which no update goes back to", eng.prune.Keep, old)
		}
	}
	// A backup takes the image that runs, not the one before.
	inUse, _, err := m.Workloads().ImagesInUse(ctx, "")
	if err != nil || !slices.Contains(inUse, "sha256:image4") || slices.Contains(inUse, "sha256:image3") {
		t.Errorf("in use: %v %v", inUse, err)
	}
	if eng.prune.All || eng.prune.HighPercent != 85 || eng.prune.LowPercent != 80 || eng.prune.MinAge == 0 {
		t.Errorf("automatic prune policy = %+v", eng.prune)
	}
	// The system's removal is in the audit log of each workspace.
	for _, ws := range []string{"ws1", "ws2"} {
		list, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws, ActionPrefix: "image.gc"})
		if len(list) != 1 || list[0].Actor != domain.ActorSystem || list[0].TargetName != "old:1" {
			t.Errorf("audit of %s = %+v", ws, list)
		}
	}

	if _, err := m.Supply().PruneImages(ctx, true); err != nil || !eng.prune.All || eng.prune.MinAge != 0 {
		t.Errorf("manual prune: %+v %v", eng.prune, err)
	}
	m.Engine = nil
	if _, err := m.Supply().PruneImages(ctx, true); !errors.Is(err, supply.ErrNoImageGC) {
		t.Errorf("without the built-in engine: %v", err)
	}
}

func TestUsageSumsApplications(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	svc, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 2, Restart: "always", Network: "private"})
	if err != nil {
		t.Fatal(err)
	}
	lbl := map[string]string{orchestrator.LabelService: svc.ID}
	eng := &fakeEngine{
		ctrs: []container.Info{{ID: "a", Labels: lbl}, {ID: "b", Labels: lbl}, {ID: "c"}},
		usage: []container.Usage{
			{ID: "a", CPUPercent: 10, MemoryBytes: 100, MemoryLimitBytes: 1000},
			{ID: "b", CPUPercent: 5, MemoryBytes: 50, MemoryLimitBytes: 1000},
			{ID: "c", CPUPercent: 1, MemoryBytes: 1},
		},
	}
	m.Engine = eng
	rep, err := m.Workloads().Usage(ctx, "ws")
	if err != nil || !rep.Available || len(rep.Containers) != 3 || len(rep.Applications) != 1 {
		t.Fatalf("usage: %+v %v", rep, err)
	}
	a := rep.Applications[0]
	if a.Name != "web" || a.Replicas != 2 || a.CPUPercent != 15 || a.MemoryBytes != 150 || a.MemoryLimitBytes != 2000 {
		t.Errorf("application usage = %+v", a)
	}
	eng.noUsage = true
	if rep, err := m.Workloads().Usage(ctx, "ws"); err != nil || rep.Available || rep.Note == "" {
		t.Errorf("unavailable usage: %+v %v", rep, err)
	}
}
