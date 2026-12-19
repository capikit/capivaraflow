package native

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container"
)

// volCtx is a step whose workspace knows its volumes by other names
// (refs), as the engine's do (ws-…_name).
type volCtx struct {
	*fakeCtx
	eng    container.Engine
	engErr error
	refs   map[string]string
	volErr error
	asked  [][]string
	check  bool
}

func (c *volCtx) Check() bool                           { return c.check }
func (c *volCtx) Containers() (container.Engine, error) { return c.eng, c.engErr }
func (c *volCtx) ProjectID() string                     { return "p" }
func (c *volCtx) WorkflowID() string                    { return "wf" }
func (c *volCtx) ExecutionID() string                   { return "exec" }
func (c *volCtx) Audit(string, string, map[string]any)  {}
func (c *volCtx) Credential() (string, map[string]any, error) {
	return "", nil, nil
}
func (c *volCtx) Volumes(names []string) (map[string]string, error) {
	c.asked = append(c.asked, names)
	if c.volErr != nil {
		return nil, c.volErr
	}
	out := map[string]string{}
	for _, n := range names {
		out[n] = c.refs[n]
	}
	return out, nil
}

func newVolCtx(params map[string]any) *volCtx {
	return &volCtx{fakeCtx: &fakeCtx{params: params}, refs: map[string]string{"data": "ws-1_data", "media": "ws-1_media"}}
}

// runEngine records the container it is asked to run.
type runEngine struct {
	volumeEngine
	spec *container.Spec
}

func (e *runEngine) Name() string { return "test" }
func (e *runEngine) EnsureImage(context.Context, string, container.Auth, bool, container.Progress) error {
	return nil
}
func (e *runEngine) Images(context.Context) ([]container.ImageInfo, error) { return nil, nil }
func (e *runEngine) Inspect(context.Context, string) (container.Info, error) {
	return container.Info{}, container.ErrNotFound
}
func (e *runEngine) Run(_ context.Context, s container.Spec) (container.Info, error) {
	e.spec = &s
	return container.Info{ID: "c1", Name: s.Name, State: "running"}, nil
}

// noVolumes is an engine without volume folders (Docker).
type noVolumes struct{ container.Engine }

func TestServiceVolumesByName(t *testing.T) {
	c := newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{
		map[string]any{"source": "data", "target": "/var/data"},
		map[string]any{"source": "media", "target": "/shared", "readOnly": true},
		map[string]any{"source": "data", "target": "/again"},
	}})
	s, err := serviceFromParams(c, 0, "api")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 1 || strings.Join(c.asked[0], ",") != "data,media,data" {
		t.Fatalf("asked %v", c.asked)
	}
	if s.Volumes[0].Source != "ws-1_data" || s.Volumes[1].Source != "ws-1_media" || !s.Volumes[1].ReadOnly || s.Volumes[2].Source != "ws-1_data" {
		t.Fatalf("volumes %+v", s.Volumes)
	}
	// A folder of the server is not a volume: no ref is asked for (and
	// outside the system workspace it is refused).
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{map[string]any{"source": "/srv/x", "target": "/x"}}})
	if _, err := serviceFromParams(c, 0, "api"); err == nil || !strings.Contains(err.Error(), "server folder") || len(c.asked) != 0 {
		t.Fatalf("err %v, asked %v", err, c.asked)
	}
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{map[string]any{"source": "data", "target": "/d"}}})
	c.volErr = errors.New("volume quota reached")
	if _, err := serviceFromParams(c, 0, "api"); err == nil || err.Error() != "volume quota reached" {
		t.Fatalf("volume error: %v", err)
	}
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": "data:/d"})
	if _, err := serviceFromParams(c, 0, "api"); err == nil {
		t.Fatal("volumes that are not a list accepted")
	}
}

func TestOwnContainerMountsVolumeRefs(t *testing.T) {
	eng := &runEngine{volumeEngine: volumeEngine{dir: t.TempDir()}}
	c := newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{
		map[string]any{"source": "data", "target": "/data"},
		map[string]any{"source": "media", "target": "/media", "readOnly": true},
	}})
	if _, err := runOwnContainer(c, eng, 0, "web"); err != nil {
		t.Fatal(err)
	}
	if eng.spec == nil || len(eng.spec.Mounts) != 2 || eng.spec.Mounts[0].Source != "ws-1_data" || eng.spec.Mounts[1].Source != "ws-1_media" ||
		!eng.spec.Mounts[1].ReadOnly || eng.spec.Mounts[1].Target != "/media" {
		t.Fatalf("spec %+v", eng.spec)
	}
	if len(c.asked) != 1 || strings.Join(c.asked[0], ",") != "data,media" {
		t.Fatalf("asked %v", c.asked)
	}
	// The same step in a check run plans with the same refs.
	c.check = true
	if out, err := runOwnContainer(c, eng, 0, "web"); err != nil || out[0]["action"] != "created" {
		t.Fatalf("check: %v %v", out, err)
	}
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{map[string]any{"source": "data", "target": "/d"}}})
	c.volErr = errors.New("no such volume")
	if _, err := runOwnContainer(c, eng, 0, "web"); err == nil || err.Error() != "no such volume" {
		t.Fatalf("volume error: %v", err)
	}
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{map[string]any{"source": "data", "target": "relative"}}})
	if _, err := runOwnContainer(c, eng, 0, "web"); err == nil || !strings.Contains(err.Error(), "absolute path") || len(c.asked) != 0 {
		t.Fatalf("relative target: %v, asked %v", err, c.asked)
	}
	// A folder of the server is not a volume: no ref is asked for, and
	// outside the system workspace it is refused.
	c = newVolCtx(map[string]any{"image": "nginx:1", "volumes": []any{map[string]any{"source": "/etc", "target": "/etc"}}})
	if _, err := runOwnContainer(c, eng, 0, "web"); err == nil || !strings.Contains(err.Error(), "server folder") || len(c.asked) != 0 {
		t.Fatalf("server folder: %v, asked %v", err, c.asked)
	}
}

func TestVolumeDir(t *testing.T) {
	dir := t.TempDir()
	c := newVolCtx(nil)
	c.eng = volumeEngine{dir: dir}
	got, err := volumeDir(c, "  media ")
	if err != nil || got != filepath.Join(dir, "ws-1_media") {
		t.Fatalf("dir %q %v", got, err)
	}
	if len(c.asked) != 1 || c.asked[0][0] != "media" {
		t.Fatalf("asked %v", c.asked)
	}
	if _, err := volumeDir(c, " "); err == nil || !strings.Contains(err.Error(), "set the volume") {
		t.Fatalf("no volume: %v", err)
	}
	c.volErr = errors.New("refused")
	if _, err := volumeDir(c, "media"); err == nil || err.Error() != "refused" {
		t.Fatalf("volume error: %v", err)
	}
	c.eng = noVolumes{}
	if _, err := volumeDir(c, "media"); err == nil || !strings.Contains(err.Error(), "built-in container engine") {
		t.Fatalf("docker: %v", err)
	}
	c.engErr = errors.New("no containers")
	if _, err := volumeDir(c, "media"); err == nil || err.Error() != "no containers" {
		t.Fatalf("no engine: %v", err)
	}
}

// git.fetch puts the code in the workspace's volume, by its ref.
func TestGitFetchUsesVolumeRef(t *testing.T) {
	n := gitFetch()
	params := map[string]any{"repository": "https://github.com/owner/name", "ref": "main", "volume": "data", "folder": "/src/"}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // no download: the request fails at once and the step stops
	c := newVolCtx(params)
	c.desc, c.ctx, c.eng = n.Descriptor(), ctx, volumeEngine{dir: dir}
	_, err := n.Execute(c)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if len(c.asked) != 1 || c.asked[0][0] != "data" {
		t.Fatalf("asked %v", c.asked)
	}
	if _, err := os.Stat(filepath.Join(dir, "ws-1_data", "src")); err != nil {
		t.Fatalf("the folder is not in the volume's ref: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); err == nil {
		t.Fatal("a volume was made under the bare name")
	}

	c = newVolCtx(params)
	c.desc, c.eng, c.volErr = n.Descriptor(), volumeEngine{dir: dir}, errors.New("volume quota reached")
	if _, err := n.Execute(c); err == nil || !strings.Contains(err.Error(), "volume quota reached") {
		t.Fatalf("volume error: %v", err)
	}
	c = newVolCtx(params)
	c.desc, c.eng = n.Descriptor(), noVolumes{}
	if _, err := n.Execute(c); err == nil || !strings.Contains(err.Error(), "built-in container engine") || len(c.asked) != 0 {
		t.Fatalf("docker: %v", err)
	}
	// A check run asks for no volume.
	c = newVolCtx(params)
	c.desc, c.check = n.Descriptor(), true
	if _, err := n.Execute(c); err != nil || len(c.asked) != 0 {
		t.Fatalf("check: %v, asked %v", err, c.asked)
	}
}
