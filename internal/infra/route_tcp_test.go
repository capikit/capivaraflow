package infra

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
)

// A tcp route takes a port of the server within the range and passes it to
// a service; checks, status and export say so.
func TestTCPRoutes(t *testing.T) {
	m := workloadManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ws := domain.SystemWorkspaceID
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	route := func(name string, listen int) resource.Object {
		svc := "web"
		if name == "x" {
			svc = "nope"
		}
		return resource.Object{Kind: "route", Name: name, Spec: map[string]any{"protocol": "tcp", "listenPort": listen,
			"to": map[string]any{"service": svc, "port": 8080}}}
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "web", Spec: serveSpec(nil)}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, route("x", port), Opts{}); err == nil || !strings.Contains(err.Error(), "service") {
		t.Fatalf("no such service: %v", err)
	}
	if _, err := m.Create(ctx, ws, route("db", port), Opts{}); err == nil || !strings.Contains(err.Error(), "routes.tcp_ports") {
		t.Fatalf("without a range: %v", err)
	}
	m.TCPPorts = routing.TCPPorts{Min: port, Max: port + 1}
	m.Routes = routing.New(m.Store, m.Workloads(), quietLog())
	m.Routes.ServeTCP(ctx, "127.0.0.1", m.TCPPorts)

	if _, err := m.Create(ctx, ws, route("db", port+5), Opts{}); err == nil || !strings.Contains(err.Error(), "tcp routes take a port from") {
		t.Fatalf("outside: %v", err)
	}
	bad := route("db", port)
	bad.Spec["host"] = "db.example.com"
	if _, err := m.Create(ctx, ws, bad, Opts{}); err == nil || !strings.Contains(err.Error(), "not a domain") {
		t.Fatalf("tcp with a host: %v", err)
	}
	if _, err := m.Create(ctx, ws, route("db", port), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, route("db2", port), Opts{DryRun: true}); err == nil || !strings.Contains(err.Error(), "already takes port") {
		t.Fatalf("taken: %v", err)
	}
	waitState(t, m, ws, "deployment", "web", resource.StateReady)
	o := waitState(t, m, ws, "route", "db", resource.StateReady)
	if o.Spec["protocol"] != "tcp" || o.Spec["path"] != nil || o.Status.Summary != ":"+strconv.Itoa(port)+" → web:8080" {
		t.Fatalf("route: %+v %+v", o.Spec, o.Status)
	}

	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("GET / HTTP/1.0\r\n\r\n"))
	line, _ := bufio.NewReader(c).ReadString('\n')
	c.Close()
	if line != "hello from web\n" {
		t.Fatalf("through the tcp route: %q", line)
	}
	res, err := m.Act(ctx, ws, "route", "db", "check", nil, Opts{})
	if ch, ok := res.(gateway.Check); err != nil || !ok || ch.Status != 200 || !strings.Contains(ch.Note, "is open") {
		t.Fatalf("check: %+v %v", res, err)
	}

	// Moved off the range by a narrower server setting: it says why.
	m.Routes.ServeTCP(ctx, "127.0.0.1", routing.TCPPorts{Min: port + 1, Max: port + 1})
	o, _ = m.Get(ctx, ws, "route", "db")
	if o.Status.State != resource.StateFailed || o.Status.Reason != "PortClosed" {
		t.Fatalf("closed: %+v", o.Status)
	}
	res, _ = m.Act(ctx, ws, "route", "db", "check", nil, Opts{})
	if ch := res.(gateway.Check); !strings.Contains(ch.Note, "outside") {
		t.Fatalf("check closed: %+v", ch)
	}
	if _, err := m.Delete(ctx, ws, "deployment", "web", Opts{}); err != nil {
		t.Fatal(err)
	}
	res, _ = m.Act(ctx, ws, "route", "db", "check", nil, Opts{})
	if ch := res.(gateway.Check); ch.Status != 502 {
		t.Fatalf("check without service: %+v", ch)
	}
}
