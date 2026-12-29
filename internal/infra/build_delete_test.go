package infra

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/infra/supply"
	"capivaraflow/internal/store"
)

// nameEngine keeps the names of images as the image store does: a name has
// one image, and an image goes with its last name.
type nameEngine struct {
	container.Engine
	mu      sync.Mutex
	names   map[string]string // to the image's id
	removed []string
	running bool // a container was made from the images
}

func (e *nameEngine) Images(context.Context) ([]container.ImageInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []container.ImageInfo
	for name, id := range e.names {
		out = append(out, container.ImageInfo{ID: "sha256:" + id, Tags: []string{name}})
	}
	return out, nil
}

func (e *nameEngine) RemoveImage(_ context.Context, name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return errors.New("a container uses " + name)
	}
	delete(e.names, name)
	e.removed = append(e.removed, name)
	return nil
}

func (e *nameEngine) name(name, id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.names[name] = id
}

func (e *nameEngine) has(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.names[name] != ""
}

func (e *nameEngine) gone(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Contains(e.removed, name)
}

var shopID, otherID = strings.Repeat("a", 64), strings.Repeat("b", 64)

// BuildImage makes nameEngine a builder too.
func (e *nameEngine) BuildImage(_ context.Context, b domain.ImageBuild, _ bool, _ func(string)) (supply.BuildOutcome, error) {
	if strings.Contains(b.Dockerfile, "nowhere") {
		return supply.BuildOutcome{}, errors.New("no such image")
	}
	e.name(b.Tag(), shopID)
	return supply.BuildOutcome{ImageID: shopID, Steps: 1}, nil
}

// The name of an image is its workspace's while the build that makes it is
// there. Deleting the build gives it up, so that any workspace can build an
// image called that, unless something still uses the image.
func TestADeletedBuildGivesItsNameUp(t *testing.T) {
	const name = "local/shop:latest"
	ctx := context.Background()
	container := func(ws, image string) func(*testing.T, *store.Store, *nameEngine) {
		return func(t *testing.T, st *store.Store, _ *nameEngine) {
			if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: ws, Name: "web", Image: image, Replicas: 1, Restart: "always", Network: "private"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for what, c := range map[string]struct {
		from   string
		before func(*testing.T, *store.Store, *nameEngine)
		keeps  bool
	}{
		"nothing uses it": {},
		"a container uses it, however its name is written": {before: container("ws", "local/shop"), keeps: true},
		"a container uses it by its id":                    {before: container("ws", "sha256:"+shopID), keeps: true},
		"a container uses an earlier version of it":        {before: container("ws", "local/shop:1.2")},
		"another workspace waits for an image called that": {before: container("other", name)},
		"a container goes back to it when its update fails": {before: func(t *testing.T, st *store.Store, _ *nameEngine) {
			container("ws", name)(t, st, nil)
			web, err := st.Service(ctx, "ws", "web")
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(st.SetRevisionState(ctx, web.ID, 1, domain.RolloutComplete, ""), st.SetRevisionImage(ctx, web.ID, 1, "sha256:"+shopID)); err != nil {
				t.Fatal(err)
			}
			container("ws", "nginx:1.27")(t, st, nil)
		}, keeps: true},
		"the helper of a job uses it": {before: func(t *testing.T, st *store.Store, _ *nameEngine) {
			if _, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "report", Image: "alpine:3", Helpers: []domain.Helper{{Name: "key", Image: name, Once: true}}}); err != nil {
				t.Fatal(err)
			}
		}, keeps: true},
		"another build starts from it": {before: func(t *testing.T, st *store.Store, _ *nameEngine) {
			if _, err := st.SaveImageBuild(ctx, domain.ImageBuild{WorkspaceID: "ws", Name: "tools", Dockerfile: "FROM local/shop\n"}); err != nil {
				t.Fatal(err)
			}
		}, keeps: true},
		"a container was made from it":            {before: func(_ *testing.T, _ *store.Store, e *nameEngine) { e.running = true }, keeps: true},
		"somebody gave the name to another image": {before: func(_ *testing.T, _ *store.Store, e *nameEngine) { e.name(name, otherID) }, keeps: true},
		"it was never built, and an image from elsewhere has the name": {from: "nowhere",
			before: func(_ *testing.T, _ *store.Store, e *nameEngine) { e.name(name, otherID) }, keeps: true},
	} {
		t.Run(what, func(t *testing.T) {
			m, st := objSetup(t)
			eng := &nameEngine{names: map[string]string{}}
			m.Engine, m.Builder, m.Recorder = eng, eng, events.New(st, nil)
			if c.from == "" {
				c.from = "alpine:3"
			}
			if _, err := m.Create(ctx, "ws", objOf("build", "shop", map[string]any{"dockerfile": "FROM " + c.from}), Opts{}); err != nil {
				t.Fatal(err)
			}
			end := resource.StateReady
			if c.from == "nowhere" {
				end = resource.StateFailed
			}
			waitBuild(t, m, "shop", end)
			if c.before != nil {
				c.before(t, st, eng)
			}
			if _, err := m.Delete(ctx, "ws", "build", "shop", Opts{}); err != nil {
				t.Fatal(err)
			}
			if eng.has(name) != c.keeps {
				t.Errorf("the image is there: %v", eng.has(name))
			}
			if err := m.Recorder.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			evs, err := m.Recorder.List(ctx, domain.InfraEventQuery{WorkspaceID: "ws"})
			said := slices.ContainsFunc(evs, func(e domain.InfraEvent) bool {
				return e.Reason == domain.ReasonImageRemoved && e.ObjectName == name && strings.Contains(e.Message, "its build was deleted")
			})
			if err != nil || said == c.keeps {
				t.Errorf("events: %+v %v", evs, err)
			}
		})
	}
}

// deletedMeanwhile finishes its image although its build was deleted while
// the last step ran.
type deletedMeanwhile struct {
	*nameEngine
	delete func()
}

func (b deletedMeanwhile) BuildImage(ctx context.Context, def domain.ImageBuild, noCache bool, log func(string)) (supply.BuildOutcome, error) {
	b.delete()
	return b.nameEngine.BuildImage(ctx, def, noCache, log)
}

func TestABuildThatEndsAfterItWasDeletedGivesTheNameUp(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	eng := &nameEngine{names: map[string]string{}}
	deleted := make(chan error, 1)
	m.Engine, m.Builder = eng, deletedMeanwhile{eng, func() {
		_, err := m.Delete(ctx, "ws", "build", "shop", Opts{})
		deleted <- err
	}}
	if _, err := m.Create(ctx, "ws", objOf("build", "shop", map[string]any{"dockerfile": "FROM alpine:3"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !eng.gone("local/shop:latest"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the image of a build that is gone keeps its name")
		}
	}
}
