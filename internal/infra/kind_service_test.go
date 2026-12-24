package infra

import (
	"capivaraflow/internal/infra/workload"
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

// A service of one's own reaches the containers with its labels,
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
	copy := func(name string, labels map[string]string) {
		t.Helper()
		spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "port": []any{port}, "network": "host"}
		if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: name, Labels: labels, Spec: spec}, Opts{}); err != nil {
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
	copy("web-v1", map[string]string{"app": "web", "version": "1"})
	copy("other", map[string]string{"app": "shop"})
	waitState(t, m, ws, "container", "web-v1", resource.StateReady)
	waitState(t, m, ws, "service", "web", resource.StateReady)
	o, _ = m.Get(ctx, ws, "service", "web")
	if reaches := o.Status.Details.(map[string]any)["reaches"].([]string); len(reaches) != 1 || reaches[0] != "container/web-v1" {
		t.Fatalf("reaches: %+v", o.Status.Details)
	}

	// Its port 80 leads to the copies' port.
	res, err := m.Act(ctx, ws, "service", "web", "request", map[string]any{"path": "/hi"}, Opts{})
	if rr, ok := res.(workload.RequestResult); err != nil || !ok || rr.Body != "v1 /hi" {
		t.Fatalf("request: %+v %v", res, err)
	}
	if _, err := m.Workloads().DialService(ctx, ws, "web", 81); err == nil || !strings.Contains(err.Error(), "no port 81") {
		t.Fatalf("a port it does not have: %v", err)
	}
	if a := m.Workloads().ServiceAliases(ctx, domain.Service{WorkspaceID: ws, Name: "web-v1"}); len(a) != 1 || a[0] != "web" {
		t.Fatalf("aliases: %v", a)
	}
	if a := m.Workloads().ServiceAliases(ctx, domain.Service{WorkspaceID: ws, Name: "other"}); len(a) != 0 {
		t.Fatalf("aliases of another: %v", a)
	}

	// A domain leads to it, and shares its traffic with a container.
	if _, err := m.Create(ctx, ws, newDomain("site.example.com", "web"), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, newDomain("split.example.com", map[string]any{"web": 9, "other": 1}), Opts{}); err != nil {
		t.Fatal(err)
	}
	r, _ := m.Get(ctx, ws, "domain", "split.example.com")
	if fmt.Sprint(r.Spec["to"]) != "map[container/other:1 service/web:9]" {
		t.Fatalf("split: %+v", r.Spec)
	}
	if r.Status.State != resource.StateReady {
		t.Fatalf("split status: %+v", r.Status)
	}
	if _, err := m.Create(ctx, ws, newDomain("bad.example.com", map[string]any{"web": 1, "ghost": 1}), Opts{}); err == nil || !strings.Contains(err.Error(), "named \"ghost\"") {
		t.Fatalf("split to nothing: %v", err)
	}

	// Its name is taken; a copy cannot have it, and it cannot take a copy's.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "web", Spec: map[string]any{"image": containertest.Image}}, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a copy named like the service: %v", err)
	}
	taken := svc
	taken.Name = "other"
	if _, err := m.Create(ctx, ws, taken, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a service named like a copy: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "service", "other", resource.Object{Spec: map[string]any{"match": map[string]any{"a": "b"}}}, Opts{}); err == nil {
		t.Fatal("a copy's service edited")
	}
	if _, err := m.Apply(ctx, ws, []resource.Object{taken}, Opts{}); err == nil || !strings.Contains(err.Error(), "comes with container/other") {
		t.Fatalf("a copy's service applied: %v", err)
	}

	// Domains lead to it: it stays.
	if _, err := m.Delete(ctx, ws, "service", "web", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "domain/site.example.com") {
		t.Fatalf("delete in use: %v", err)
	}
	for _, name := range []string{"site.example.com", "split.example.com"} {
		if _, err := m.Delete(ctx, ws, "domain", name, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Delete(ctx, ws, "service", "web", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Workloads().DialService(ctx, ws, "web", 80); !errors.Is(err, domain.ErrNotFound) {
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
		{map[string]any{"selector": "container/x", "match": map[string]any{"app": "web"}, "ports": []any{80}}, "selector belongs"},
	} {
		_, err := m.Create(ctx, "ws", resource.Object{Kind: "service", Name: "web", Spec: tc.spec}, Opts{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.spec, err, tc.want)
		}
	}
	many := make([]any, 21)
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
}

// A dry run of a file knows what the file itself creates: a domain may lead
// to a service of the same file, a copy mount one of its volumes.
func TestDiffSeesTheFile(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	file := []resource.Object{
		newDomain("front.localhost", map[string]any{"web:80": 9, "api": 1}),
		{Kind: "service", Name: "web", Spec: map[string]any{"match": map[string]any{"app": "web"}, "ports": []any{80}}},
		{Kind: "container", Name: "api", Spec: map[string]any{"image": containertest.Image, "port": []any{8080},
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
	// A domain to a service the file does not have still fails, and so does
	// one to a copy without ports.
	for _, bad := range [][]resource.Object{
		{file[0]},
		{file[0], file[1], {Kind: "container", Name: "api", Spec: map[string]any{"image": containertest.Image}}},
	} {
		if _, err := m.Diff(ctx, ws, bad); err == nil {
			t.Fatalf("diff of %v passed", bad)
		}
	}
}
