package native_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/docker"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
)

func TestRiskByOperation(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(native.All()...)
	typ, _ := reg.Get("docker.container")
	d := typ.Descriptor()
	for op, want := range map[string]nodes.Risk{"list": nodes.RiskRead, "run": nodes.RiskWrite, "remove": nodes.RiskDestructive, "{{ $json.op }}": nodes.RiskDestructive} {
		if got := nodes.RiskFor(d, domain.Node{Params: map[string]any{"operation": op}}); got != want {
			t.Errorf("%s: got %s want %s", op, got, want)
		}
	}
	if got := nodes.RiskFor(d, domain.Node{}); got != nodes.RiskWrite { // default operation is run
		t.Errorf("default: got %s", got)
	}
}

// TestDockerContainerIdempotent needs a daemon and an image already present
// locally (CAPIVARAFLOW_TEST_DOCKER_IMAGE); nothing is downloaded. The steps have
// no Docker host connection, so they use the local socket.
func TestDockerContainerIdempotent(t *testing.T) {
	img := os.Getenv("CAPIVARAFLOW_TEST_DOCKER_IMAGE")
	if img == "" {
		t.Skip("set CAPIVARAFLOW_TEST_DOCKER_IMAGE to an image present locally")
	}
	cli, err := docker.New(os.Getenv("CAPIVARAFLOW_TEST_DOCKER_HOST"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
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
		engine.Options{Workers: 1}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); eng.Stop() }()
	eng.Start(ctx)

	name := "capivaraflow-node-test-" + time.Now().Format("150405")
	t.Cleanup(func() {
		cli.RemoveContainer(context.Background(), name, true, false)
		cli.RemoveNetwork(context.Background(), name)
	})
	run := func(params map[string]any) domain.Item {
		t.Helper()
		g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
			{Op: "add_node", ID: "d", Type: "docker.container", Name: "Container", Params: params},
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
	spec := map[string]any{"operation": "run", "name": name, "image": img, "command": "sleep 300", "pull": "never", "network": name,
		"env": []any{map[string]any{"name": "MODE", "value": "a"}}}
	if out := run(spec); out["action"] != "created" || out["running"] != true {
		t.Fatalf("first run: %v", out)
	}
	if out := run(spec); out["action"] != "unchanged" || out["changed"] != false {
		t.Fatalf("second run should change nothing: %v", out)
	}
	spec["env"] = []any{map[string]any{"name": "MODE", "value": "b"}}
	if out := run(spec); out["action"] != "recreated" {
		t.Fatalf("changed env should recreate: %v", out)
	}
	if out := run(map[string]any{"operation": "stop", "name": name}); out["action"] != "stopped" {
		t.Fatalf("stop: %v", out)
	}
	if out := run(spec); out["action"] != "started" {
		t.Fatalf("run on a stopped, unchanged container should start it: %v", out)
	}
	if out := run(map[string]any{"operation": "remove", "name": name}); out["action"] != "removed" {
		t.Fatalf("remove: %v", out)
	}
	if out := run(map[string]any{"operation": "remove", "name": name}); out["action"] != "absent" {
		t.Fatalf("second remove: %v", out)
	}
}
