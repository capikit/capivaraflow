package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/media/puppet"
	"capivaraflow/internal/nodes"
)

// volumeEngine is a container engine that only has volumes, in a folder.
type volumeEngine struct {
	container.Engine
	dir string
}

func (e volumeEngine) EnsureVolume(name string) (string, error) {
	d := filepath.Join(e.dir, name)
	return d, os.MkdirAll(d, 0o755)
}

// animCtx runs a step in a check run with volumes.
type animCtx struct {
	*fakeCtx
	eng   volumeEngine
	check bool
}

func (c *animCtx) Check() bool                                   { return c.check }
func (c *animCtx) Containers() (container.Engine, error)         { return c.eng, nil }
func (c *animCtx) Volumes(n []string) (map[string]string, error) { return identity(n), nil }
func (c *animCtx) ExecutionID() string                           { return "exec" }
func (c *animCtx) Audit(string, string, map[string]any)          {}

const testFigure = `
channels: { arm: 0, look.x: 0, look.y: 0 }
parts:
  - id: body
    shapes: [{ rect: [-20, -100, 40, 100], fill: "#3366FF", stroke: "#000000" }]
  - id: mouth
    parent: body
    pivot: [0, -80]
    variants:
      X: [{ line: [[-8, 0], [8, 0]], width: 3 }]
      D: [{ circle: [0, 0, 6], fill: "#000000" }]
poses:
  wave: { arm: 80 }
expressions:
  glad: {}
visemes: { part: mouth }
`

func TestAnimateCheckAndDescribe(t *testing.T) {
	dir := t.TempDir()
	vol := filepath.Join(dir, "media")
	_ = os.MkdirAll(vol, 0o755)
	_ = os.WriteFile(filepath.Join(vol, "fig.yaml"), []byte(testFigure), 0o644)
	_ = os.WriteFile(filepath.Join(vol, "voice.wav"), pcmToWAV(make([]byte, 48000*2), 24000, 1, 16), 0o644) // 2 s
	_ = os.WriteFile(filepath.Join(vol, "pop.wav"), pcmToWAV(make([]byte, 480), 24000, 1, 16), 0o644)
	n := animateNode()
	params := map[string]any{
		"volume": "media", "cast": `{"bob": "fig.yaml"}`, "audio": "voice.wav", "output": "out/a.mp4",
		"words": map[string]any{"words": []any{
			map[string]any{"text": "hello", "start": 0.2, "end": 0.6},
			map[string]any{"text": "there.", "start": 0.7, "end": 1.2}}, "duration": 2.0},
		"scenes": `[{"background": "#204060", "actors": [{"name": "bob", "x": 540, "y": 1700, "scale": 3}],
		  "beats": [{"at": {"word": 1}, "pose": "wave", "expression": "glad", "look": [0.5, 0]}],
		  "texts": [{"at": 0.5, "lines": ["TITLE"]}]}]`,
		"sounds": `[{"at": {"word": 1}, "file": "pop.wav"}]`,
	}
	c := &animCtx{fakeCtx: &fakeCtx{desc: n.Descriptor(), params: params, in: []domain.Item{{}}}, eng: volumeEngine{dir: dir}, check: true}
	res, err := n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	it := res["main"][0]
	v := it["video"].(map[string]any)
	if it["changed"] != true || it["action"] != "render" || it["name"] != "media/out/a.mp4" {
		t.Fatalf("check item = %v", it)
	}
	if v["frames"] != 84 || v["duration"] != 2.8 || v["scenes"] != 1 { // 2 s of audio + 0.8 s tail at 30 fps
		t.Fatalf("plan = %v", v)
	}
	cast := v["cast"].(map[string]puppet.Info)["bob"]
	if strings.Join(cast.Poses, ",") != "wave" || cast.Visemes != "mouth" {
		t.Fatalf("cast = %+v", cast)
	}
	if entries, _ := os.ReadDir(vol); len(entries) != 3 {
		t.Fatalf("a check run wrote files: %v", entries)
	}

	// describe needs only the cast
	c.params = map[string]any{"mode": "describe", "volume": "media", "cast": map[string]any{"bob": "fig.yaml"}}
	c.check = false
	res, err = n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res["main"][0]["cast"].(map[string]puppet.Info)["bob"]; !ok {
		t.Fatalf("describe = %v", res["main"][0])
	}

	// clear errors
	for _, bad := range []struct {
		key, val, want string
	}{
		{"cast", `{"bob": "missing.yaml"}`, `cast "bob" (missing.yaml): file missing.yaml is not in volume media`},
		{"scenes", `[{"actors": [{"name": "eve"}]}]`, `scenes[0]: actors[0]: "eve" is not in the cast`},
		{"scenes", `[{"actors": [{"name": "bob"}], "beats": [{"at": {"word": 5}, "pose": "wave"}]}]`, "word 5 does not exist"},
		{"sounds", `[{"at": 9, "file": "pop.wav"}]`, "after the end of the video"},
	} {
		p := map[string]any{}
		for k, x := range params {
			p[k] = x
		}
		p[bad.key] = bad.val
		c.params, c.check = p, true
		_, err := n.Execute(c)
		if err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s=%s: error %v, want %q", bad.key, bad.val, err, bad.want)
		}
	}
	_ = nodes.RiskWrite
}

func TestDrawFrames(t *testing.T) {
	d, err := puppet.Parse([]byte(testFigure))
	if err != nil {
		t.Fatal(err)
	}
	m, err := puppet.NewMovie(puppet.Options{Width: 64, Height: 96, FPS: 10, Duration: 1, Cast: map[string]*puppet.Drawing{"bob": d}},
		[]any{map[string]any{"background": "#204060", "actors": []any{map[string]any{"name": "bob", "x": 32.0, "y": 90.0, "scale": 0.5}}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := drawFrames(t.Context(), m, dir, 3, nil); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if len(files) != 10 || filepath.Base(files[0]) != "00000.jpg" {
		t.Fatalf("frames = %v", files)
	}
}

// identity maps each volume name to itself (no workspace prefix in tests).
func identity(names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		out[n] = n
	}
	return out
}
