package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A service of one's own reaches the deployments and pods with its labels,
// through its own port; routes go to it, and it is not deleted while one
// does.
func TestLabelService(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "v1 "+r.URL.Path)
	}))
	defer srv.Close()
	_, portText, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	ws := domain.SystemWorkspaceID
	pod := func(name string, labels map[string]string) {
		t.Helper()
		spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "ports": []any{port}, "network": "host"}
		if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: name, Labels: labels, Spec: spec}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	svc := resource.Object{Kind: "service", Name: "web", Spec: map[string]any{
		"match": map[string]any{"app": "web"}, "ports": []any{map[string]any{"port": 80, "targetPort": port}}}}

	// Nothing has the labels yet.
	if _, err := m.Create(ctx, ws, svc, Opts{}); err != nil {
		t.Fatal(err)
	}
	o, err := m.Get(ctx, ws, "service", "web")
	if err != nil || o.Status.Reason != "NothingMatches" || o.Meta.Owner != "" {
		t.Fatalf("no match: %+v %v", o.Status, err)
	}
	pod("web-v1", map[string]string{"app": "web", "version": "1"})
	pod("other", map[string]string{"app": "shop"})
	waitState(t, m, ws, "pod", "web-v1", resource.StateReady)
	waitState(t, m, ws, "service", "web", resource.StateReady)
	o, _ = m.Get(ctx, ws, "service", "web")
	if reaches := o.Status.Details.(map[string]any)["reaches"].([]string); len(reaches) != 1 || reaches[0] != "pod/web-v1" {
		t.Fatalf("reaches: %+v", o.Status.Details)
	}

	// Its port 80 leads to the pods' port.
	res, err := m.Act(ctx, ws, "service", "web", "request", map[string]any{"path": "/hi"}, Opts{})
	if rr, ok := res.(RequestResult); err != nil || !ok || rr.Body != "v1 /hi" {
		t.Fatalf("request: %+v %v", res, err)
	}
	if _, err := m.DialService(ctx, ws, "web", 81); err == nil || !strings.Contains(err.Error(), "no port 81") {
		t.Fatalf("a port it does not have: %v", err)
	}
	if a := m.ServiceAliases(ctx, domain.Service{WorkspaceID: ws, Name: "web-v1", Kind: domain.KindPod}); len(a) != 1 || a[0] != "web" {
		t.Fatalf("aliases: %v", a)
	}
	if a := m.ServiceAliases(ctx, domain.Service{WorkspaceID: ws, Name: "other", Kind: domain.KindPod}); len(a) != 0 {
		t.Fatalf("aliases of another: %v", a)
	}

	// A route reaches it on its own port, and splits with another service.
	route := resource.Object{Kind: "route", Name: "site", Spec: map[string]any{"host": "site.example.com", "to": map[string]any{"service": "web"}}}
	if _, err := m.Create(ctx, ws, route, Opts{}); err != nil {
		t.Fatal(err)
	}
	r, _ := m.Get(ctx, ws, "route", "site")
	if to := r.Spec["to"].(map[string]any); fmt.Sprint(to["port"]) != "80" {
		t.Fatalf("route port: %+v", to)
	}
	split := resource.Object{Kind: "route", Name: "split", Spec: map[string]any{"host": "split.example.com", "to": map[string]any{
		"split": []any{map[string]any{"service": "web", "weight": 9}, map[string]any{"service": "other", "weight": 1}}}}}
	if _, err := m.Create(ctx, ws, split, Opts{}); err != nil {
		t.Fatal(err)
	}
	r, _ = m.Get(ctx, ws, "route", "split")
	if parts := r.Spec["to"].(map[string]any)["split"].([]any); len(parts) != 2 {
		t.Fatalf("split: %+v", r.Spec)
	}
	if r.Status.State != resource.StateReady {
		t.Fatalf("split status: %+v", r.Status)
	}
	bad := resource.Object{Kind: "route", Name: "bad", Spec: map[string]any{"host": "bad.example.com", "to": map[string]any{
		"split": []any{map[string]any{"service": "web", "weight": 1}, map[string]any{"service": "ghost", "weight": 1}}}}}
	if _, err := m.Create(ctx, ws, bad, Opts{}); err == nil || !strings.Contains(err.Error(), "no service \"ghost\"") {
		t.Fatalf("split to nothing: %v", err)
	}

	// Its name is taken; a pod cannot have it, and it cannot take a pod's.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "web", Spec: map[string]any{"image": containertest.Image}}, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a pod named like the service: %v", err)
	}
	taken := svc
	taken.Name = "other"
	if _, err := m.Create(ctx, ws, taken, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a service named like a pod: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "service", "other", resource.Object{Spec: map[string]any{"match": map[string]any{"a": "b"}}}, Opts{}); err == nil {
		t.Fatal("a pod's service edited")
	}
	if _, err := m.Apply(ctx, ws, []resource.Object{taken}, Opts{}); err == nil || !strings.Contains(err.Error(), "comes with pod/other") {
		t.Fatalf("a pod's service applied: %v", err)
	}

	// Routes use it: it stays.
	if _, err := m.Delete(ctx, ws, "service", "web", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "route/site") {
		t.Fatalf("delete in use: %v", err)
	}
	for _, name := range []string{"site", "split"} {
		if _, err := m.Delete(ctx, ws, "route", name, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Delete(ctx, ws, "service", "web", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DialService(ctx, ws, "web", 80); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("dial a deleted service: %v", err)
	}
}

func TestLabelServiceChecks(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	for _, tc := range []struct {
		spec map[string]any
		want string
	}{
		{map[string]any{"ports": []any{80}}, "match"},
		{map[string]any{"match": map[string]any{"app": "web"}}, "give the service a port"},
		{map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{80, 80}}, "twice"},
		{map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{0}}, "1 to 65535"},
		{map[string]any{"match": map[string]any{"bad key!": "web"}, "ports": []any{80}}, "match"},
		{map[string]any{"selector": "deployment/x", "match": map[string]any{"app": "web"}, "ports": []any{80}}, "selector belongs"},
	} {
		_, err := m.Create(ctx, "ws", resource.Object{Kind: "service", Name: "web", Spec: tc.spec}, Opts{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.spec, err, tc.want)
		}
	}
	many := make([]any, maxServicePorts+1)
	for i := range many {
		many[i] = 1000 + i
	}
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "service", Name: "web", Spec: map[string]any{"match": map[string]any{"a": "b"}, "ports": many}}, Opts{}); err == nil {
		t.Fatal("too many ports")
	}
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "service", Name: "Bad_Name", Spec: map[string]any{"match": map[string]any{"a": "b"}, "ports": []any{80}}}, Opts{}); err == nil {
		t.Fatal("bad name")
	}
	// Dry run checks and stores nothing.
	out, err := m.Create(ctx, "ws", resource.Object{Kind: "service", Name: "web", Spec: map[string]any{"match": map[string]any{"a": "b"}, "ports": []any{80}}}, Opts{DryRun: true})
	if err != nil || !out.DryRun {
		t.Fatalf("dry run: %+v %v", out, err)
	}
	if _, err := m.Get(ctx, "ws", "service", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("dry run stored: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "service", "web", Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete nothing: %v", err)
	}
	if p, err := targetPort(resource.ServiceSpec{Ports: []resource.Port{{Port: 80}}}, 0); err != nil || p != 80 {
		t.Fatalf("target port: %d %v", p, err)
	}
	if _, err := targetPort(resource.ServiceSpec{}, 0); err == nil {
		t.Fatal("no ports")
	}
	if labelsMatch(nil, map[string]string{"a": "b"}) || !labelsMatch(map[string]string{"a": "b"}, map[string]string{"a": "b", "c": "d"}) {
		t.Fatal("labels match")
	}
	if labelText(map[string]string{"b": "2", "a": "1"}) != "a=1, b=2" {
		t.Fatal("label text")
	}
}

// A dry run of a file knows what the file itself creates: a route may lead
// to a service of the same file, a pod mount one of its volumes.
func TestDiffSeesTheFile(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	file := []resource.Object{
		{Kind: "route", Name: "front", Spec: map[string]any{"host": "front.localhost", "to": map[string]any{"split": []any{
			map[string]any{"service": "web", "port": 80, "weight": 9}, map[string]any{"service": "api", "weight": 1}}}}},
		{Kind: "service", Name: "web", Spec: map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{80}}},
		{Kind: "deployment", Name: "api", Spec: map[string]any{"image": containertest.Image, "ports": []any{8080},
			"volumes": []any{"data:/data"}, "network": "back"}},
		{Kind: "volume", Name: "data"},
		{Kind: "network", Name: "back"},
		{Kind: "build", Name: "b", Spec: map[string]any{"dockerfile": "FROM scratch", "context": map[string]any{"volume": "data"}}},
	}
	out, err := m.Diff(ctx, ws, file)
	if err != nil || len(out) != len(file) {
		t.Fatalf("diff: %+v %v", out, err)
	}
	// Nothing was made.
	if _, err := m.Get(ctx, ws, "volume", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a dry run made a volume: %v", err)
	}
	// A route to a service the file does not have still fails, and so does
	// one to a pod without ports.
	for _, bad := range [][]resource.Object{
		{file[0]},
		{file[0], file[1], {Kind: "pod", Name: "api", Spec: map[string]any{"image": containertest.Image}}},
	} {
		if _, err := m.Diff(ctx, ws, bad); err == nil {
			t.Fatalf("diff of %v passed", bad)
		}
	}
}
