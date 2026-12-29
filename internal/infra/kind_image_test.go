package infra

import (
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/supply"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// imgEngine keeps a list of images, pulls into it, tags and removes, and
// lets workspace "other" see only public images.
type imgEngine struct {
	container.Engine
	mu       sync.Mutex
	images   []container.ImageInfo
	listErr  error
	pullErr  error
	tagErr   error
	pulled   []string
	removed  []string
	tagged   []string
	private  map[string]bool
	pullAuth container.Auth
}

func (e *imgEngine) Images(context.Context) ([]container.ImageInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]container.ImageInfo{}, e.images...), e.listErr
}

func (e *imgEngine) EnsureImage(_ context.Context, image string, auth container.Auth, always bool, _ container.Progress) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pullErr != nil {
		return e.pullErr
	}
	e.pulled, e.pullAuth = append(e.pulled, image), auth
	e.images = append(e.images, container.ImageInfo{ID: "sha256:" + strings.Repeat("c", 64), Tags: []string{image}, SizeMB: 3})
	return nil
}

func (e *imgEngine) RemoveImage(_ context.Context, name string) error {
	if name == "busy:1" {
		return errors.New("a container uses busy:1")
	}
	e.removed = append(e.removed, name)
	return nil
}

func (e *imgEngine) TagImage(src, dst, scope string) error {
	if e.tagErr != nil {
		return e.tagErr
	}
	e.tagged = append(e.tagged, src+">"+dst+"@"+scope)
	return nil
}

func (e *imgEngine) ImageAllowed(name, scope string) bool {
	return scope != "other" || !e.private[name]
}

// noTagEngine cannot tag.
type noTagEngine struct{ container.Engine }

func (noTagEngine) Images(context.Context) ([]container.ImageInfo, error) {
	return []container.ImageInfo{{ID: "sha256:" + strings.Repeat("d", 64), Tags: []string{"nginx:1"}}}, nil
}

func newImgEngine() *imgEngine {
	return &imgEngine{
		images: []container.ImageInfo{
			{ID: "sha256:" + strings.Repeat("a", 64), Tags: []string{"nginx:1.27", "docker.io/library/redis:7"}, SizeMB: 12.34, InUse: true},
			{ID: "sha256:" + strings.Repeat("b", 64), SizeMB: 1},
			{ID: "sha256:0123456789abcdef", Tags: []string{"local/secret:latest"}},
		},
		private: map[string]bool{"local/secret:latest": true, "sha256:" + strings.Repeat("b", 64): true},
	}
}

func TestImagesListAndGet(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	// Without containers there are none.
	if list, err := m.List(ctx, "ws", "image", ""); err != nil || len(list) != 0 {
		t.Fatalf("no engine: %+v %v", list, err)
	}
	if _, err := m.Get(ctx, "ws", "image", "nginx:1.27"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no engine get: %v", err)
	}
	eng := newImgEngine()
	m.Engine = eng
	list, err := m.List(ctx, "ws", "image", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, o := range list {
		names = append(names, o.Name)
	}
	if strings.Join(names, " ") != "bbbbbbbbbbbb docker.io/library/redis:7 local/secret:latest nginx:1.27" {
		t.Fatalf("names: %v", names)
	}
	if list[3].Status.State != resource.StateReady || list[3].Status.Summary != "12.3 MB" || list[0].Status.State != resource.StateIdle {
		t.Fatalf("status: %+v %+v", list[3].Status, list[0].Status)
	}
	// Another workspace sees only what it may use.
	other, _ := m.List(ctx, "other", "image", "")
	if len(other) != 2 {
		t.Fatalf("other workspace: %+v", other)
	}

	for name, want := range map[string]string{
		"nginx:1.27":                "nginx:1.27",
		"docker.io/library/redis:7": "docker.io/library/redis:7",
		"aaaaaaaa":                  "aaaaaaaa",
		"sha256:aaaaaaaaaaaa":       "sha256:aaaaaaaaaaaa",
		"012345":                    "012345",
	} {
		got, err := m.Get(ctx, "ws", "image", name)
		if err != nil || got.Name != want {
			t.Errorf("get %s: %+v %v", name, got.Name, err)
		}
	}
	// A short tag finds the full one.
	eng.images[0].Tags = []string{"nginx:latest"}
	if got, err := m.Get(ctx, "ws", "image", "docker.io/library/nginx"); err != nil || got.Name != "nginx:latest" {
		t.Fatalf("short name: %+v %v", got.Name, err)
	}
	for _, name := range []string{"aaaaa", "mysql:8", "local/secret:latest"} {
		ws := "ws"
		if name == "local/secret:latest" {
			ws = "other"
		}
		if _, err := m.Get(ctx, ws, "image", name); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("get %s in %s: %v", name, ws, err)
		}
	}
	eng.listErr = errors.New("store broken")
	if _, err := m.List(ctx, "ws", "image", ""); err == nil {
		t.Fatal("list error hidden")
	}
	if _, err := m.Get(ctx, "ws", "image", "nginx:latest"); err == nil {
		t.Fatal("get error hidden")
	}
}

func TestImagePullAndDelete(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("image", "alpine:3", nil), Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no engine: %v", err)
	}
	eng := newImgEngine()
	m.Engine = eng
	if _, err := m.Create(ctx, "ws", objOf("image", "alpine:3", nil), Opts{DryRun: true}); err != nil || len(eng.pulled) != 0 {
		t.Fatalf("dry pull: %v %v", eng.pulled, err)
	}
	if _, err := m.Create(ctx, "ws", objOf("image", "alpine:3", map[string]any{"registry": "hub"}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("registry without connections: %v", err)
	}
	out, err := m.Create(ctx, "ws", objOf("image", "alpine:3", nil), Opts{})
	mustOutcome(t, out, err, ActCreated)
	if fmt.Sprint(eng.pulled) != "[alpine:3]" || eng.pullAuth.Scope != "ws" {
		t.Fatalf("pulled: %v %+v", eng.pulled, eng.pullAuth)
	}
	// Pulling it again is refused as existing; applying it is unchanged.
	if _, err := m.Create(ctx, "ws", objOf("image", "alpine:3", nil), Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("pull twice: %v", err)
	}
	outs, err := m.Apply(ctx, "ws", []resource.Object{objOf("image", "alpine:3", nil)}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("apply an image there: %+v %v", outs, err)
	}
	if _, err := m.Edit(ctx, "ws", "image", "alpine:3", resource.Object{}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("edit an image: %v", err)
	}
	eng.pullErr = errors.New("manifest unknown")
	if _, err := m.Create(ctx, "ws", objOf("image", "nope:1", nil), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("pull error: %v", err)
	}

	// Removing is for instance administrators.
	if _, err := m.Delete(ctx, "ws", "image", "alpine:3", Opts{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("delete as a member: %v", err)
	}
	out, err = m.Delete(ctx, "ws", "image", "alpine:3", Opts{Admin: true})
	mustOutcome(t, out, err, ActDeleted)
	if fmt.Sprint(eng.removed) != "[alpine:3]" {
		t.Fatalf("removed: %v", eng.removed)
	}
	eng.images = append(eng.images, container.ImageInfo{ID: "sha256:" + strings.Repeat("e", 64), Tags: []string{"busy:1"}})
	if _, err := m.Delete(ctx, "ws", "image", "busy:1", Opts{Admin: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("engine refuses: %v", err)
	}
	// Export never writes images that are not created by hand... they are:
	// an image is exported as what to pull.
	if b, err := m.Export(ctx, "ws", "image", "nginx:1.27"); err != nil || !strings.Contains(string(b), "nginx:1.27") {
		t.Fatalf("export image: %s %v", b, err)
	}
}

func TestImageActions(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	eng := newImgEngine()
	m.Engine = eng
	if _, err := m.Act(ctx, "ws", "image", "nginx:1.27", "tag", map[string]any{"as": "Not Valid"}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad tag: %v", err)
	}
	res, err := m.Act(ctx, "ws", "image", "nginx:1.27", "tag", map[string]any{"as": "web:stable"}, Opts{DryRun: true})
	if err != nil || !strings.Contains(fmt.Sprint(res), "would also be named web:stable") || len(eng.tagged) != 0 {
		t.Fatalf("dry tag: %v %v", res, err)
	}
	res, err = m.Act(ctx, "ws", "image", "nginx:1.27", "tag", map[string]any{"as": " web:stable "}, Opts{})
	if err != nil || fmt.Sprint(eng.tagged) != "[nginx:1.27>web:stable@ws]" || !strings.Contains(fmt.Sprint(res), "is also named") {
		t.Fatalf("tag: %v %v %v", res, eng.tagged, err)
	}
	eng.tagErr = errors.New("no such image")
	if _, err := m.Act(ctx, "ws", "image", "nginx:1.27", "tag", map[string]any{"as": "x:1"}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("tag error: %v", err)
	}
	if _, err := m.Act(ctx, "ws", "image", "mysql:8", "tag", map[string]any{"as": "x:1"}, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("tag a missing image: %v", err)
	}

	// Prune is a kind action, for administrators.
	if _, err := m.Act(ctx, "ws", "image", "", "prune", nil, Opts{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("prune as a member: %v", err)
	}
	if res, err := m.Act(ctx, "ws", "image", "", "prune", nil, Opts{Admin: true, DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would be removed") {
		t.Fatalf("dry prune: %v %v", res, err)
	}
	if _, err := m.Act(ctx, "ws", "image", "", "prune", nil, Opts{Admin: true}); !errors.Is(err, supply.ErrNoImageGC) {
		t.Fatalf("prune on an engine that cannot: %v", err)
	}
	gc := &fakeEngine{}
	m.Engine = gc
	if res, err := m.Act(ctx, "ws", "image", "", "prune", map[string]any{"all": true}, Opts{Admin: true}); err != nil || !gc.prune.All {
		t.Fatalf("prune: %v %+v %v", res, gc.prune, err)
	}

	m.Engine = noTagEngine{}
	if _, err := m.Act(ctx, "ws", "image", "nginx:1", "tag", map[string]any{"as": "x:1"}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "cannot tag") {
		t.Fatalf("engine without tags: %v", err)
	}
	if _, err := m.Supply().ImageOps().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "nginx:1"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
}

// slowBuilder builds until told to finish or stopped.
type slowBuilder struct {
	release chan struct{}
	err     error
}

func (b *slowBuilder) BuildImage(ctx context.Context, _ domain.ImageBuild, _ bool, log func(string)) (supply.BuildOutcome, error) {
	log("step 1")
	select {
	case <-b.release:
	case <-ctx.Done():
		return supply.BuildOutcome{}, ctx.Err()
	}
	return supply.BuildOutcome{ImageID: "sha256:abc", Steps: 2, Cached: 1}, b.err
}

func waitBuild(t *testing.T, m *Manager, name, state string) resource.Object {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := m.Get(context.Background(), "ws", "build", name)
		if err == nil && got.Status.State == state {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("build %s never %s: %+v %v", name, state, got.Status, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBuildsWithoutBuilder(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	spec := map[string]any{"dockerfile": "FROM alpine:3\nRUN true\n", "args": map[string]any{"V": "1"}}
	if _, err := m.Create(ctx, "ws", objOf("build", "tools", spec), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "build", ""); len(list) != 0 {
		t.Fatalf("a dry run saved: %+v", list)
	}
	b := objOf("build", "tools", spec)
	b.Labels = map[string]string{"team": "a"}
	out, err := m.Create(ctx, "ws", b, Opts{UserID: "u1"})
	mustOutcome(t, out, err, ActCreated)
	got, err := m.Get(ctx, "ws", "build", "tools")
	if err != nil || got.Status.State != resource.StateIdle || got.Status.Summary != "not built yet" || got.Labels["team"] != "a" ||
		statusDetails(got)["image"] != "local/tools:latest" || got.Spec["dockerfile"] == nil {
		t.Fatalf("build: %+v %+v %v", got.Status, got.Spec, err)
	}
	if _, err := m.Act(ctx, "ws", "build", "tools", "run", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) || !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("run without a builder: %v", err)
	}
	if res, err := m.Act(ctx, "ws", "build", "tools", "run", nil, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would start") {
		t.Fatalf("dry run: %v %v", res, err)
	}
	if _, err := m.Act(ctx, "ws", "build", "tools", "stop", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "not being built") {
		t.Fatalf("stop when idle: %v", err)
	}
	if res, err := m.Act(ctx, "ws", "build", "tools", "stop", nil, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would stop") {
		t.Fatalf("dry stop: %v %v", res, err)
	}
	res, err := m.Act(ctx, "ws", "build", "tools", "logs", nil, Opts{})
	if r, _ := res.(map[string]any); err != nil || r["output"] != "" {
		t.Fatalf("logs: %v %v", res, err)
	}
	if _, err := m.Supply().BuildOps().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "gone"}, "logs", nil, Opts{}); err == nil {
		t.Fatal("logs of a missing build")
	}
	if _, err := m.Supply().BuildOps().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "tools"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}

	// Edit merges; the same apply is unchanged.
	out, err = m.Edit(ctx, "ws", "build", "tools", resource.Object{Spec: map[string]any{"args": map[string]any{"W": "2"}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	got, _ = m.Get(ctx, "ws", "build", "tools")
	if args, _ := got.Spec["args"].(map[string]any); args["V"] != "1" || args["W"] != "2" {
		t.Fatalf("args: %+v", got.Spec)
	}
	outs, err := m.Apply(ctx, "ws", []resource.Object{objOf("build", "tools", map[string]any{"args": map[string]any{"V": "1"}})}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("apply same: %+v %v", outs, err)
	}

	// A context names a volume that exists.
	ctxSpec := map[string]any{"context": map[string]any{"volume": "src", "path": "app", "dockerfile": "Dockerfile"}}
	if _, err := m.Create(ctx, "ws", objOf("build", "app", ctxSpec), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), `no volume "src"`) {
		t.Fatalf("missing context volume: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "src", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", objOf("build", "app", ctxSpec), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Get(ctx, "ws", "build", "app")
	if c, _ := got.Spec["context"].(map[string]any); c["volume"] != "src" || c["path"] != "app" {
		t.Fatalf("context: %+v", got.Spec)
	}
	if _, err := m.Create(ctx, "ws", objOf("build", "bad", map[string]any{"context": map[string]any{"volume": "src", "path": "../x"}}), Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("context outside, dry run: %v", err)
	}
	bad := objOf("build", "bad", spec)
	bad.Project = "nope"
	if _, err := m.Create(ctx, "ws", bad, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project: %v", err)
	}

	out, err = m.Delete(ctx, "ws", "build", "tools", Opts{})
	mustOutcome(t, out, err, ActDeleted)
	if _, err := m.Get(ctx, "ws", "build", "tools"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
}

func TestBuildsWithBuilder(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	b := &slowBuilder{release: make(chan struct{})}
	m.Builder = b
	// A new definition builds at once.
	if _, err := m.Create(ctx, "ws", objOf("build", "tools", map[string]any{"dockerfile": "FROM alpine:3\n"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	got := waitBuild(t, m, "tools", resource.StateProgressing)
	if !strings.Contains(fmt.Sprint(statusDetails(got)), "local/tools:latest") {
		t.Fatalf("building: %+v", got.Status)
	}
	if _, err := m.Act(ctx, "ws", "build", "tools", "run", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "already being built") {
		t.Fatalf("run while building: %v", err)
	}
	// The first line may not be written yet when the build starts.
	var res any
	var err error
	for i := 0; i < 50; i++ {
		res, err = m.Act(ctx, "ws", "build", "tools", "logs", nil, Opts{})
		if r, _ := res.(map[string]any); err != nil || strings.Contains(fmt.Sprint(r["output"]), "step 1") {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if r, _ := res.(map[string]any); err != nil || r["status"] != "building" || !strings.Contains(fmt.Sprint(r["output"]), "step 1") {
		t.Fatalf("live logs: %v %v", res, err)
	}
	if res, err := m.Act(ctx, "ws", "build", "tools", "stop", nil, Opts{}); err != nil || !strings.Contains(fmt.Sprint(res), "stopping") {
		t.Fatalf("stop: %v %v", res, err)
	}
	got = waitBuild(t, m, "tools", resource.StateFailed)
	if got.Status.Reason != "BuildFailed" || got.Status.Message != "the build was stopped" {
		t.Fatalf("stopped: %+v", got.Status)
	}
	close(b.release)
	res, err = m.Act(ctx, "ws", "build", "tools", "run", map[string]any{"noCache": true}, Opts{})
	if o, ok := res.(resource.Object); err != nil || !ok || o.Name != "tools" {
		t.Fatalf("run: %v %v", res, err)
	}
	got = waitBuild(t, m, "tools", resource.StateReady)
	if got.Status.Summary != "built local/tools:latest" {
		t.Fatalf("ready: %+v", got.Status)
	}
	if list, err := m.List(ctx, "ws", "build", ""); err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestImageKindsClosedStore(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	st.Close()
	if _, err := m.List(ctx, "ws", "build", ""); err == nil {
		t.Error("build list")
	}
}

// countingBuilder builds one definition at a time, when told to.
type countingBuilder struct {
	next  chan struct{}
	mu    sync.Mutex
	built []string
}

func (b *countingBuilder) BuildImage(ctx context.Context, def domain.ImageBuild, _ bool, _ func(string)) (supply.BuildOutcome, error) {
	b.mu.Lock()
	b.built = append(b.built, def.Dockerfile)
	b.mu.Unlock()
	select {
	case <-b.next:
		return supply.BuildOutcome{ImageID: "sha256:abc", Steps: 1}, nil
	case <-ctx.Done():
		return supply.BuildOutcome{}, ctx.Err()
	}
}

func (b *countingBuilder) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string{}, b.built...)
}

// What changes in a definition while it is being built is built afterwards;
// a build somebody stopped stays stopped.
func TestAChangeDuringABuildIsBuilt(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	b := &countingBuilder{next: make(chan struct{})}
	m.Builder = b
	save := func(dockerfile string) {
		t.Helper()
		if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("build", "tools", map[string]any{"dockerfile": dockerfile})}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(n int) {
		t.Helper()
		for i := 0; len(b.list()) != n; i++ {
			if i > 300 {
				t.Fatalf("built %q, want %d builds", b.list(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	save("FROM alpine:3")
	waitFor(1)
	save("FROM alpine:4")
	b.next <- struct{}{}
	waitFor(2)
	if got := b.list(); got[1] != "FROM alpine:4" {
		t.Fatalf("built %q", got)
	}
	b.next <- struct{}{}
	waitBuild(t, m, "tools", resource.StateReady)

	save("FROM alpine:5")
	waitFor(3)
	save("FROM alpine:6")
	if _, err := m.Act(ctx, "ws", "build", "tools", "stop", nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitBuild(t, m, "tools", resource.StateFailed)
	time.Sleep(50 * time.Millisecond)
	if got := b.list(); len(got) != 3 {
		t.Fatalf("a stopped build went on: %q", got)
	}
}

// startedAt tells one build from the next, for whoever waits for the one they
// asked for, and changing the definition meanwhile leaves it as it was.
func TestABuildSaysWhenItStarted(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	b := &countingBuilder{next: make(chan struct{})}
	m.Builder = b
	started := func(o resource.Object) string { return fmt.Sprint(statusDetails(o)["startedAt"]) }
	save := func(dockerfile string) {
		t.Helper()
		if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("build", "tools", map[string]any{"dockerfile": dockerfile})}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	save("FROM alpine:3")
	first := started(waitBuild(t, m, "tools", resource.StateProgressing))
	b.next <- struct{}{}
	if got := started(waitBuild(t, m, "tools", resource.StateReady)); got != first || first == "<nil>" {
		t.Fatalf("the build of %s ended as the one of %s", first, got)
	}
	res, err := m.Act(ctx, "ws", "build", "tools", "run", nil, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	second := started(res.(resource.Object))
	save("FROM alpine:4")
	if got := started(waitBuild(t, m, "tools", resource.StateProgressing)); second == first || got != second {
		t.Fatalf("the second build began at %s, the first at %s; now %s", second, first, got)
	}
	b.next <- struct{}{} // the second ends, and what changed is built
	b.next <- struct{}{}
	if got := started(waitBuild(t, m, "tools", resource.StateReady)); got == second {
		t.Fatalf("the third build has the start of the second: %s", got)
	}
}

// What cannot be built is refused when it is written, by a dry run too.
func TestADefinitionIsReadBeforeItIsKept(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		spec map[string]any
		want string
	}{
		"a key it has not":   {map[string]any{"recipe": "from: alpine:3\npackagez: [git]"}, `recipe: there is no key "packagez"; a recipe has from, packages, pip`},
		"no image to start":  {map[string]any{"recipe": "packages: [git]"}, "recipe: from is required"},
		"an old instruction": {map[string]any{"dockerfile": "FROM alpine:3\nONBUILD RUN true"}, "dockerfile: line 2"},
		"an address to add":  {map[string]any{"dockerfile": "FROM alpine:3\nADD https://example.com/a.tar /a"}, "dockerfile: line 2: ADD takes files of the build's folder"},
	} {
		for _, dry := range []bool{true, false} {
			_, err := m.Apply(ctx, "ws", []resource.Object{objOf("build", "tools", tc.spec)}, Opts{DryRun: dry})
			if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s (dry run %v): %v, want %q", name, dry, err, tc.want)
			}
		}
	}
	if list, _ := m.List(ctx, "ws", "build", ""); len(list) != 0 {
		t.Errorf("kept: %+v", list)
	}
}
