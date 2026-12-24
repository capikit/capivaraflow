package infra

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A container whose copy keeps ending says so, with the reason.
func TestWorkloadCopyExited(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "exit"}}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "crash", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "an exited copy", 60*time.Second, func() bool {
		o, err := m.Get(ctx, ws, "container", "crash")
		if err != nil {
			return false
		}
		for _, r := range replicas(t, m, ws, "crash") {
			if r.State == "exited" && r.ExitCode == 7 {
				return o.Status.State != resource.StateReady && o.Status.Message != ""
			}
		}
		return false
	})
}

// A service of one's own tries every workload it reaches, by their ready
// copies, and gives the last error when none answers.
func TestLabelServiceDialTriesEveryWorkload(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, portText, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	// A port nothing listens on.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ws := domain.SystemWorkspaceID
	for _, name := range []string{"a", "b"} {
		spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "port": []any{port}, "network": "host"}
		if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: name, Labels: map[string]string{"app": "web"}, Spec: spec}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	svc := resource.Object{Kind: "service", Name: "web", Spec: map[string]any{
		"match": map[string]any{"app": "web"}, "ports": []any{map[string]any{"port": 80, "targetPort": closed}}}}
	if _, err := m.Create(ctx, ws, svc, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "container", "a", resource.StateReady)
	waitState(t, m, ws, "container", "b", resource.StateReady)
	for range 20 {
		conn, err := m.Workloads().DialService(ctx, ws, "web", 80)
		if err == nil {
			conn.Close()
			t.Fatal("dialled a port nothing listens on")
		}
	}
}
