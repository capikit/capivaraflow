package orchestrator

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"llmflow/internal/container"
	"llmflow/internal/domain"
	"llmflow/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// setup builds the container tests' static program into an image and starts
// an orchestrator over the built-in engine and a SQLite store.
func setup(t *testing.T) (*Orchestrator, *container.Native, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "app")
	build := exec.Command("go", "build", "-o", bin, "../container/testdata/app")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := container.NewNative(filepath.Join(dir, "c"), log)
	if err != nil {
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
	manifest, _ := json.Marshal([]map[string]any{{"Config": cfgName, "RepoTags": []string{"test/app:1"}, "Layers": []string{"l.tar"}}})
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
	st, err := store.Open("sqlite", "file:"+filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := New(st, eng, log)
	o.every = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		list, _ := eng.List(context.Background(), nil, true)
		for _, c := range list {
			eng.Remove(context.Background(), c.ID, true)
		}
	})
	o.Start(ctx)
	return o, eng, st
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func get(port int) string {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
	if err != nil {
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	line, _ := bufio.NewReader(c).ReadString('\n')
	return line
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestServiceLifecycle(t *testing.T) {
	o, eng, _ := setup(t)
	ctx := context.Background()
	port := freePort(t)
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 2,
		Ports: []domain.ServicePort{{Port: port, Target: 8080}}}
	applied, changed, err := o.Apply(ctx, svc)
	if err != nil || !changed {
		t.Fatalf("apply: %v %v", changed, err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	st, err := o.WaitReady(wctx, applied)
	cancel()
	if err != nil || st.Ready != 2 {
		t.Fatalf("ready: %+v %v", st, err)
	}
	waitFor(t, "the service port to answer", func() bool { return get(port) == "hello from web\n" })

	if _, changed, _ := o.Apply(ctx, svc); changed {
		t.Fatal("applying the same service twice should change nothing")
	}

	// A replica that dies is restarted.
	victim := st.Replicas[0].ID
	if err := eng.Stop(ctx, victim, 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the replica to restart", func() bool {
		s := o.Status(applied)
		return s.Restarts >= 1 && s.Ready == 2
	})

	// A spec change replaces every replica and keeps serving.
	svc.Env = map[string]string{"MODE": "b"}
	applied, changed, _ = o.Apply(ctx, svc)
	if !changed {
		t.Fatal("env change not detected")
	}
	waitFor(t, "the rolling update", func() bool {
		s := o.Status(applied)
		if s.Ready != 2 || len(s.Replicas) != 2 {
			return false
		}
		for _, r := range s.Replicas {
			if !r.Current || r.ID == victim {
				return false
			}
		}
		return true
	})
	if got := get(port); got != "hello from web\n" {
		t.Fatalf("after update: %q", got)
	}

	// Scale down, then delete.
	svc.Replicas = 1
	applied, _, _ = o.Apply(ctx, svc)
	waitFor(t, "scale down", func() bool { s := o.Status(applied); return len(s.Replicas) == 1 && s.Ready == 1 })
	if ok, err := o.Remove(ctx, "ws", "web"); !ok || err != nil {
		t.Fatalf("remove: %v %v", ok, err)
	}
	waitFor(t, "containers to go", func() bool {
		list, _ := eng.List(ctx, map[string]string{LabelService: applied.ID}, true)
		return len(list) == 0
	})
	waitFor(t, "the port to close", func() bool { return get(port) == "" })
}

func TestServiceValidation(t *testing.T) {
	for _, s := range []domain.Service{
		{Name: "Bad_Name", Image: "x"},
		{Name: "ok"},
		{Name: "ok", Image: "x", Network: "host", Replicas: 2, Ports: []domain.ServicePort{{Port: 80, Target: 8080}}},
		{Name: "ok", Image: "x", Ports: []domain.ServicePort{{Port: 80, Target: 1}, {Port: 80, Target: 2}}},
	} {
		if err := s.Normalize(); err == nil {
			t.Errorf("%+v should be invalid", s)
		}
	}
}
