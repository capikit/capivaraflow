package native_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// TestOwnContainerIdempotent drives the Container node on the built-in
// engine with a local image imported through "docker save" (no download).
func TestOwnContainerIdempotent(t *testing.T) {
	img := os.Getenv("CAPIVARAFLOW_TEST_DOCKER_IMAGE")
	if img == "" {
		t.Skip("set CAPIVARAFLOW_TEST_DOCKER_IMAGE to an image present locally")
	}
	dir := t.TempDir()
	ctrs, err := container.NewNative(filepath.Join(dir, "c"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Skipf("built-in engine unavailable: %v", err)
	}
	archive := filepath.Join(dir, "img.tar")
	if out, err := exec.Command("docker", "save", "-o", archive, img).CombinedOutput(); err != nil {
		t.Skipf("docker save: %v %s", err, out)
	}
	if _, err := ctrs.ImageStore().Import(archive, img); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open("sqlite", "file:"+filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	eng := engine.New(reg, script.New(time.Second), st, eventbus.New(), crypto.TestVault(), nil,
		engine.Options{Workers: 1, Containers: ctrs}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); eng.Stop() }()
	eng.Start(ctx)
	t.Cleanup(func() { ctrs.Remove(context.Background(), "web", true) })

	run := func(params map[string]any) domain.Item {
		t.Helper()
		g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
			{Op: "add_node", ID: "d", Type: "container.manage", Name: "Container", Params: params},
			{Op: "connect", Source: "t", Target: "d"},
		})
		if err != nil {
			t.Fatal(err)
		}
		ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g}
		if err := eng.Submit(ctx, ex); err != nil {
			t.Fatal(err)
		}
		wctx, c := context.WithTimeout(ctx, time.Minute)
		defer c()
		done, err := eng.Wait(wctx, "ws", ex.ID)
		if err != nil {
			t.Fatal(err)
		}
		if done.Status != domain.StatusSuccess {
			t.Fatalf("%v: %s", params["operation"], done.Error)
		}
		for _, r := range done.NodeRuns {
			if r.NodeID == "d" && len(r.Output["main"]) > 0 {
				return r.Output["main"][0]
			}
		}
		return nil
	}
	spec := map[string]any{"operation": "run", "name": "web", "image": img, "command": "sleep 300",
		"env": []any{map[string]any{"name": "MODE", "value": "a"}}, "volumes": []any{map[string]any{"source": "data", "target": "/data"}}}
	if out := run(spec); out["action"] != "created" || out["state"] != "running" || out["engine"] != "built-in" {
		t.Fatalf("first run: %v", out)
	}
	if out := run(spec); out["action"] != "unchanged" || out["changed"] != false {
		t.Fatalf("second run should change nothing: %v", out)
	}
	spec["env"] = []any{map[string]any{"name": "MODE", "value": "b"}}
	if out := run(spec); out["action"] != "recreated" {
		t.Fatalf("changed env should recreate: %v", out)
	}
	if out := run(map[string]any{"operation": "list"}); out["name"] != "web" {
		t.Fatalf("list: %v", out)
	}
	if out := run(map[string]any{"operation": "stop", "name": "web"}); out["action"] != "stopped" {
		t.Fatalf("stop: %v", out)
	}
	if out := run(spec); out["action"] != "started" {
		t.Fatalf("run on a stopped, unchanged container should start it: %v", out)
	}
	if out := run(map[string]any{"operation": "remove", "name": "web"}); out["action"] != "removed" {
		t.Fatalf("remove: %v", out)
	}
	if out := run(map[string]any{"operation": "remove", "name": "web"}); out["action"] != "absent" {
		t.Fatalf("second remove: %v", out)
	}
}
