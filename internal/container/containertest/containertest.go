// Package containertest gives tests a built-in container engine with a tiny
// image, test/app:1, holding the static program in container/testdata/app.
// Test packages that use it must forward the engine's init call:
//
//	func TestMain(m *testing.M) {
//		if len(os.Args) == 3 && os.Args[1] == container.InitArg {
//			container.InitMain(os.Args[2])
//		}
//		os.Exit(m.Run())
//	}
package containertest

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"capivaraflow/internal/container"
)

// Image is the test image's name.
const Image = "test/app:1"

// Engine starts a built-in engine in a temporary directory with Image
// imported, or skips the test when the host cannot run containers. Every
// container of its folder is removed when the test ends, those of a server
// started later on it too.
func Engine(t *testing.T) *container.Native {
	t.Helper()
	return EngineAt(t, filepath.Join(t.TempDir(), "c"))
}

// EngineAt is Engine with its folder at root, for tests that look at what an
// engine leaves there.
func EngineAt(t *testing.T, root string) *container.Native {
	t.Helper()
	dir := t.TempDir()
	_, here, _, _ := runtime.Caller(0)
	bin := filepath.Join(dir, "app")
	build := exec.Command("go", "build", "-o", bin, filepath.Join(filepath.Dir(here), "..", "testdata", "app"))
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := container.NewNative(root, quiet)
	if err != nil {
		if strings.Contains(os.Getenv("CAPIVARAFLOW_TEST_REQUIRE"), "engine") {
			t.Fatalf("built-in engine unavailable: %v", err)
		}
		t.Skipf("built-in engine unavailable: %v", err)
	}
	app, _ := os.ReadFile(bin)
	var layer bytes.Buffer
	tw := tar.NewWriter(&layer)
	tw.WriteHeader(&tar.Header{Name: "bin/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "bin/app", Mode: 0o755, Size: int64(len(app))})
	tw.Write(app)
	tw.Close()
	cfg := []byte(`{"os":"linux","config":{"Cmd":["/bin/app","serve","8080"]}}`)
	sum := sha256.Sum256(cfg)
	cfgName := hex.EncodeToString(sum[:]) + ".json"
	manifest, _ := json.Marshal([]map[string]any{{"Config": cfgName, "RepoTags": []string{Image}, "Layers": []string{"l.tar"}}})
	archive := filepath.Join(dir, "img.tar")
	f, _ := os.Create(archive)
	aw := tar.NewWriter(f)
	for name, body := range map[string][]byte{"manifest.json": manifest, cfgName: cfg, "l.tar": layer.Bytes()} {
		aw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))})
		aw.Write(body)
	}
	aw.Close()
	f.Close()
	if _, err := eng.ImageStore().Import(archive, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		removeAll(eng)
		// A server that ran in the same folder leaves its containers running
		// when it ends, and they would outlive the test: a new engine finds
		// them.
		if len(left(root)) > 0 {
			if again, err := container.NewNative(root, quiet); err == nil {
				removeAll(again)
			}
			if ids := left(root); len(ids) > 0 {
				t.Errorf("containers left in %s: %v", root, ids)
			}
		}
	})
	return eng
}

func removeAll(eng *container.Native) {
	list, _ := eng.List(context.Background(), nil, true)
	for _, c := range list {
		eng.Remove(context.Background(), c.ID, true)
	}
}

// left are the containers an engine's folder still has.
func left(root string) []string {
	var ids []string
	entries, _ := os.ReadDir(filepath.Join(root, "run"))
	for _, e := range entries {
		ids = append(ids, e.Name())
	}
	return ids
}
