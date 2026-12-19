package infra

import (
	"context"
	"errors"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// ctrEngine is a container engine holding a few containers in memory.
type ctrEngine struct {
	container.Engine
	ctrs    map[string]*container.Info
	removed []string
	fail    error
}

func (f *ctrEngine) List(_ context.Context, labels map[string]string, _ bool) ([]container.Info, error) {
	var out []container.Info
	for _, c := range f.ctrs {
		if c.Labels[container.LabelWorkspace] == labels[container.LabelWorkspace] {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (f *ctrEngine) Inspect(_ context.Context, ref string) (container.Info, error) {
	if c, ok := f.ctrs[ref]; ok {
		return *c, nil
	}
	return container.Info{}, domain.ErrNotFound
}

func (f *ctrEngine) Images(context.Context) ([]container.ImageInfo, error) { return nil, nil }

func (f *ctrEngine) Logs(context.Context, string, int) ([]container.LogLine, error) { return nil, nil }

func (f *ctrEngine) Stop(_ context.Context, id string, _ time.Duration) error {
	if f.fail != nil {
		return f.fail
	}
	f.ctrs[id].State = "exited"
	return nil
}

func (f *ctrEngine) Start(_ context.Context, id string) error {
	f.ctrs[id].State = "running"
	return nil
}

func (f *ctrEngine) Remove(_ context.Context, id string, _ bool) error {
	f.removed = append(f.removed, id)
	delete(f.ctrs, id)
	return nil
}

func ctrOf(id, ws, state string) *container.Info {
	return &container.Info{ID: id, Name: id, State: state, Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: ws}}
}

func TestContainersOfTheWorkspace(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	if list, err := m.Containers(ctx, "ws"); err != nil || len(list) != 0 {
		t.Fatalf("no engine: %v %v", list, err)
	}
	if _, err := m.Container(ctx, "ws", "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no engine: %v", err)
	}
	eng := &ctrEngine{ctrs: map[string]*container.Info{"a": ctrOf("a", "ws", "running"), "b": ctrOf("b", "ws", "exited"), "x": ctrOf("x", "other", "running")}}
	m.Engine = eng
	if list, _ := m.Containers(ctx, "ws"); len(list) != 2 {
		t.Fatalf("list: %v", list)
	}
	if list, _ := m.Containers(ctx, "none"); list == nil {
		t.Fatal("an empty list is not nil")
	}
	if _, err := m.Container(ctx, "ws", "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another workspace's: %v", err)
	}
	if lines, err := m.ContainerLogs(ctx, "ws", "a", 10); err != nil || lines == nil {
		t.Fatalf("logs: %v %v", lines, err)
	}
	if _, err := m.ContainerLogs(ctx, "ws", "x", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("logs of another's: %v", err)
	}

	for _, c := range []struct{ ref, action string }{{"b", "stop"}, {"a", "start"}} {
		if _, err := m.ContainerAct(ctx, "ws", c.ref, c.action); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s %s: %v", c.action, c.ref, err)
		}
	}
	if _, err := m.ContainerAct(ctx, "ws", "a", "explode"); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("unknown action: %v", err)
	}
	if _, err := m.ContainerAct(ctx, "ws", "x", "stop"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another's: %v", err)
	}
	if info, err := m.ContainerAct(ctx, "ws", "a", "stop"); err != nil || info.State != "exited" {
		t.Errorf("stop: %+v %v", info, err)
	}
	if info, err := m.ContainerAct(ctx, "ws", "a", "start"); err != nil || info.State != "running" {
		t.Errorf("start: %+v %v", info, err)
	}
	eng.fail = errors.New("boom")
	if _, err := m.ContainerAct(ctx, "ws", "a", "stop"); err == nil {
		t.Error("an engine error is returned")
	}
	if _, err := m.ContainerAct(ctx, "ws", "b", "remove"); err != nil || len(eng.removed) != 1 {
		t.Errorf("remove: %v %v", eng.removed, err)
	}

	sum, err := m.Summary(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Containers.Total != 1 || sum.Containers.OK != 1 || sum.Failed == nil || sum.Kinds == nil {
		t.Fatalf("summary: %+v", sum)
	}
}

func TestTallyStates(t *testing.T) {
	var tl Tally
	for _, s := range []string{"ready", "progressing", "failed", "stopped", "idle", "unknown"} {
		tl.add(s)
	}
	if tl != (Tally{Total: 6, OK: 1, Busy: 1, Bad: 1, Off: 3}) {
		t.Fatalf("tally: %+v", tl)
	}
}
