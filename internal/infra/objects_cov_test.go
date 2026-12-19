package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Without an orchestrator, applying a service says so; export leaves out
// the kinds it cannot list.
func TestObjectsWithoutOrchestrator(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Apply(ctx, "ws", []resource.Object{{Kind: "service", Name: "web", Spec: map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{80}}}}, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("apply a service: %v", err)
	}
	if _, err := m.DialService(ctx, "ws", "web", 80); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("dial: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("config", "cfg", map[string]any{"data": map[string]any{"A": "1"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	out, err := m.Export(ctx, "ws", "", "")
	if err != nil || !strings.Contains(string(out), "kind: config") || strings.Contains(string(out), "kind: pod") {
		t.Fatalf("export: %s %v", out, err)
	}
}

// A dry-run delete checks and keeps the resource.
func TestDryRunDeletesKeep(t *testing.T) {
	m := offlineManager(t)
	v, _ := objSetup(t)
	m.Vault = v.Vault
	ctx := context.Background()
	ws := "ws"
	for _, o := range []resource.Object{
		objOf("secret", "db", map[string]any{"data": map[string]any{"password": "s3cret"}}),
		objOf("service", "web", map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{80}}),
		objOf("domain", "example.com", nil),
	} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatalf("%s: %v", o.Kind, err)
		}
		out, err := m.Delete(ctx, ws, o.Kind, o.Name, Opts{DryRun: true})
		if err != nil || out.Action != ActDeleted || !out.DryRun || !strings.Contains(out.Message, "would be deleted") {
			t.Fatalf("%s dry run: %+v %v", o.Kind, out, err)
		}
		if _, err := m.Get(ctx, ws, o.Kind, o.Name); err != nil {
			t.Fatalf("%s gone after a dry run: %v", o.Kind, err)
		}
	}
}

// Services of one's own next to the orchestrator's: names, ports, status
// and listing.
func TestLabelServiceOffline(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	ws := "ws"
	if a := m.ServiceAliases(ctx, domain.Service{WorkspaceID: ws, Name: "x", Kind: domain.KindPod}); a != nil {
		t.Fatalf("aliases with no services: %v", a)
	}
	// A pod with no ports: its name is taken, and it cannot be routed to.
	if _, err := m.Create(ctx, ws, objOf("pod", "worker", map[string]any{"image": "nginx:1"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	svc := objOf("service", "worker", map[string]any{"match": map[string]any{"app": "w"}, "ports": []any{80}})
	if _, err := m.Create(ctx, ws, svc, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "comes with pod/worker") {
		t.Fatalf("a service named like a pod: %v", err)
	}
	route := objOf("route", "w", map[string]any{"host": "w.example.com", "to": map[string]any{"service": "worker"}})
	if _, err := m.Create(ctx, ws, route, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "service worker has no ports") {
		t.Fatalf("route to a pod with no ports: %v", err)
	}

	// A pod with the labels that never gets ready.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "web-1", Labels: map[string]string{"app": "web"}, Spec: map[string]any{"image": "nginx:1", "ports": []any{8080}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	web := objOf("service", "web", map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{map[string]any{"port": 80, "targetPort": 8080}}})
	if _, err := m.Create(ctx, ws, web, Opts{}); err != nil {
		t.Fatal(err)
	}
	o, err := m.Get(ctx, ws, "service", "web")
	if err != nil || o.Status.Reason != "NoReadyPods" || !strings.Contains(o.Status.Message, "pod/web-1") {
		t.Fatalf("status: %+v %v", o.Status, err)
	}
	if _, err := m.DialService(ctx, ws, "web", 80); err == nil || !strings.Contains(err.Error(), "no pod that service web reaches is ready") {
		t.Fatalf("dial: %v", err)
	}
	list, err := m.List(ctx, ws, "service", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range list {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "web,web-1" {
		t.Fatalf("services: %v", names)
	}
	// A deployment cannot take the service's name.
	if _, err := m.Create(ctx, ws, objOf("deployment", "web", map[string]any{"image": "nginx:1"}), Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "a deployment's service") {
		t.Fatalf("a deployment named like the service: %v", err)
	}

	// A stored service without labels to match is none.
	if _, _, err := m.Store.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: ws, Kind: "service", Name: "bare", Spec: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, ws, "service", "bare"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a service with no match: %v", err)
	}

	// A split's backend with no weight is not looked at.
	if _, err := m.Create(ctx, ws, objOf("pod", "idle", map[string]any{"image": "nginx:1", "ports": []any{8080}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	split := objOf("route", "split", map[string]any{"host": "split.example.com", "to": map[string]any{"split": []any{
		map[string]any{"service": "idle", "weight": 0}, map[string]any{"service": "web", "weight": 1}}}})
	if _, err := m.Create(ctx, ws, split, Opts{}); err != nil {
		t.Fatal(err)
	}
	r, err := m.Get(ctx, ws, "route", "split")
	if err != nil || r.Status.Reason != "NoReadyPods" || !strings.Contains(r.Status.Message, "no pod of web") {
		t.Fatalf("split status: %+v %v", r.Status, err)
	}
	// The usage of routes needs a time it understands.
	if _, err := m.Act(ctx, ws, "route", "", "usage", map[string]any{"since": "soon"}, Opts{}); err == nil {
		t.Fatal("usage since soon")
	}
}

// A pod with helpers is found as a user of its network; withHelperVolumes
// joins the helpers' mounts to the pod's.
func TestHelperVolumesAreInUse(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	ws := "ws"
	for _, o := range []resource.Object{objOf("volume", "data", nil), objOf("network", "back", nil)} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	spec := map[string]any{"image": "nginx:1", "network": "back", "helpers": []any{map[string]any{"name": "side", "image": "nginx:1", "volumes": []any{"data:/data"}}}}
	if _, err := m.Create(ctx, ws, objOf("pod", "app", spec), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, ws, "network", "back", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "pod/app") {
		t.Fatalf("delete a network in use: %v", err)
	}
	vols := []domain.ServiceVolume{{Source: "a", Target: "/a"}}
	got := withHelperVolumes(vols, []domain.Helper{{Volumes: []domain.ServiceVolume{{Source: "b", Target: "/b"}}}})
	if len(got) != 2 || got[1].Source != "b" || len(vols) != 1 {
		t.Fatalf("with helper volumes: %+v", got)
	}
}

// noExec is an engine that cannot run commands in containers.
type noExec struct{ container.Engine }

func TestExecNeedsAnExecer(t *testing.T) {
	m := offlineManager(t)
	m.Engine = noExec{}
	_, err := m.execIn(context.Background(), domain.Service{WorkspaceID: "ws", Name: "x"}, "", []string{"ls"})
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "cannot run commands") {
		t.Fatalf("exec: %v", err)
	}
}

func TestActDetachAndSplitWithoutService(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	ws := "ws"
	if _, err := m.Create(ctx, ws, objOf("config", "cfg", map[string]any{"data": map[string]any{"A": "1"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Act(ctx, ws, "config", "cfg", "detach", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "no workflow manages") {
		t.Fatalf("detach a free one: %v", err)
	}
	// A split part with no service is refused by the route's own checks.
	if _, err := m.Create(ctx, ws, objOf("pod", "web", map[string]any{"image": "nginx:1", "ports": []any{8080}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	split := objOf("route", "split", map[string]any{"host": "split.example.com", "to": map[string]any{"split": []any{
		map[string]any{"weight": 1}, map[string]any{"service": "web", "weight": 1}}}})
	if _, err := m.Create(ctx, ws, split, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a split part with no service: %v", err)
	}
	if _, err := m.Get(ctx, ws, "route", "split"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the route was made: %v", err)
	}
}
