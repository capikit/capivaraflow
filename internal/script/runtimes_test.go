package script

import (
	"capivaraflow/internal/container"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/docker"
)

// runHarness runs a wrapped-protocol harness with a local interpreter, the
// same way the container does, to test the harness itself.
func runHarness(t *testing.T, bin, harnessName, harness, file, code string) (any, error, []string) {
	t.Helper()
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("%s not installed", bin)
	}
	dir := t.TempDir()
	in, _ := json.Marshal(PythonRequest{Items: []map[string]any{{"n": 1.0}, {"n": 2.0}}, Vars: map[string]any{"k": "v"}})
	must(t, os.WriteFile(filepath.Join(dir, "input.json"), in, 0o644))
	must(t, os.WriteFile(filepath.Join(dir, file), []byte(code), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, harnessName), []byte(harness), 0o644))
	args := []string{filepath.Join(dir, harnessName), filepath.Join(dir, "input.json"), filepath.Join(dir, file)}
	if bin == "python3" {
		args = append([]string{"-I"}, args...)
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("%s: %v", bin, err)
	}
	var logs []string
	v, err := parseWrapped(bin, out, "", func(s string) { logs = append(logs, s) })
	return v, err, logs
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestNodeHarness(t *testing.T) {
	v, err, logs := runHarness(t, "node", "harness.js", nodeHarness, "main.js",
		"console.log('n =', items.length, {a: vars.k})\nawait new Promise(r => setTimeout(r, 5))\nreturn items.map(i => ({json: {double: i.json.n * 2}}))")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if string(b) != `[{"json":{"double":2}},{"json":{"double":4}}]` || len(logs) != 1 || logs[0] != `n = 2 {"a":"v"}` {
		t.Fatalf("got %s logs %v", b, logs)
	}
	_, err, _ = runHarness(t, "node", "harness.js", nodeHarness, "main.js", "const x = 1\n\nnull.boom")
	if err == nil || !strings.HasPrefix(err.Error(), "line 3: TypeError") {
		t.Fatalf("want a line-3 TypeError, got %v", err)
	}
}

func TestPythonRunnerFileMode(t *testing.T) {
	v, err, _ := runHarness(t, "python3", "runner.py", pythonRunner, "main.py",
		"print('hi', vars['k'])\nreturn [{'json': {'sum': sum(i['json']['n'] for i in items)}}]")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if string(b) != `[{"json":{"sum":3}}]` {
		t.Fatalf("got %s", b)
	}
}

func TestMergeRuntimes(t *testing.T) {
	rs, err := MergeRuntimes([]Runtime{{ID: "python", Image: "python:3.12-slim", Cmd: []string{"python3", "-I", "/capivaraflow/runner.py", "{input}", "{file}"}, Protocol: "wrapped", File: "main.py"},
		{ID: "lua", Image: "nickblah/lua", Cmd: []string{"lua", "{file}"}}})
	if err != nil {
		t.Fatal(err)
	}
	m := RuntimeMap(rs)
	if m["python"].Image != "python:3.12-slim" || m["python"].harness["runner.py"] == "" {
		t.Fatal("python override should keep the harness")
	}
	if m["lua"].Protocol != "stdio" || m["lua"].Label != "lua" {
		t.Fatalf("lua defaults: %+v", m["lua"])
	}
	if _, err := MergeRuntimes([]Runtime{{ID: "javascript", Image: "x", Cmd: []string{"x"}}}); err == nil {
		t.Fatal("javascript is reserved")
	}
}

// TestMain lets the test binary act as the built-in engine's container init.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// TestContainerRunner runs code on both engines with an image already present
// locally (nothing is downloaded): Docker directly, and the built-in engine
// after importing the image with "docker save".
func TestContainerRunner(t *testing.T) {
	img := os.Getenv("CAPIVARAFLOW_TEST_DOCKER_IMAGE")
	if img == "" {
		t.Skip("set CAPIVARAFLOW_TEST_DOCKER_IMAGE to an image present locally")
	}
	cli, err := docker.New(os.Getenv("CAPIVARAFLOW_TEST_DOCKER_HOST"))
	must(t, err)
	t.Run("docker", func(t *testing.T) { runnerCase(t, container.Docker{C: cli}, img, "nobody") })
	t.Run("builtin", func(t *testing.T) {
		dir := t.TempDir()
		n, err := container.NewNative(filepath.Join(dir, "c"), slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Skipf("built-in engine unavailable: %v", err)
		}
		archive := filepath.Join(dir, "img.tar")
		if out, err := exec.Command("docker", "save", "-o", archive, img).CombinedOutput(); err != nil {
			t.Skipf("docker save: %v %s", err, out)
		}
		if _, err := n.ImageStore().Import(archive, img); err != nil {
			t.Fatal(err)
		}
		runnerCase(t, n, img, "root")
	})
}

func runnerCase(t *testing.T, eng container.Engine, img, user string) {
	r := &ContainerRunner{Engine: eng, Timeout: time.Minute}
	rt := Runtime{ID: "sh", Label: "Shell", Image: img, File: "main.sh", Cmd: []string{"sh", "{file}"}}
	var logs []string
	v, err := r.Run(context.Background(), rt,
		`echo "items: $(cat /capivaraflow/input.json | head -c 20)" >&2; whoami >&2; (getent hosts example.com >/dev/null 2>&1 && echo net >&2) || echo nonet >&2; echo '[{"json":{"ok":true}}]'`,
		PythonRequest{Items: []map[string]any{{"a": 1.0}}}, nil, func(s string) { logs = append(logs, s) })
	must(t, err)
	b, _ := json.Marshal(v)
	if string(b) != `[{"json":{"ok":true}}]` {
		t.Fatalf("got %s", b)
	}
	joined := strings.Join(logs, "|")
	if !strings.Contains(joined, `items: {"code":"","items`) || !strings.Contains(joined, user) || !strings.Contains(joined, "nonet") {
		t.Fatalf("logs: %v", logs)
	}
	_, err = r.Run(context.Background(), rt, "echo nope >&2; exit 4", PythonRequest{}, nil, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "exited with code 4") {
		t.Fatalf("want exit error, got %v", err)
	}
}
