package infra

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
)

// A container publishes a port of the server, within the range the server
// gives: who connects there reaches one of its copies.
func TestPublishedPorts(t *testing.T) {
	m := workloadManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ws := domain.SystemWorkspaceID
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	web := func(name string, publish any) resource.Object {
		return resource.Object{Kind: "container", Name: name, Spec: serveSpec(map[string]any{"publish": publish})}
	}
	to8080 := func(server int) string { return strconv.Itoa(server) + ":8080" }
	if _, err := m.Create(ctx, ws, web("web", to8080(port)), Opts{}); err == nil || !strings.Contains(err.Error(), "routes.tcp_ports") {
		t.Fatalf("without a range: %v", err)
	}
	m.TCPPorts = routing.TCPPorts{Min: port, Max: port + 1}
	m.Routes = routing.New(m.WaysIn(), m.Workloads(), quietLog())
	m.Routes.ServeTCP(ctx, "127.0.0.1", m.TCPPorts)
	for want, publish := range map[string]any{
		"write one of them before": to8080(port + 5),
		"listens on no port 9999":  strconv.Itoa(port) + ":9999",
		"server:container":         "x:80",
	} {
		if _, err := m.Create(ctx, ws, web("web", publish), Opts{DryRun: true}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", publish, err, want)
		}
	}
	if _, err := m.Create(ctx, ws, web("web", to8080(port)), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, web("other", to8080(port)), Opts{DryRun: true}); err == nil || !strings.Contains(err.Error(), "already publishes port") {
		t.Fatalf("taken: %v", err)
	}
	o := waitState(t, m, ws, "container", "web", resource.StateReady)
	if o.Spec["publish"] != to8080(port) {
		t.Fatalf("spec: %+v", o.Spec)
	}
	ends := o.Status.Details.(domain.ServiceStatus).Endpoints
	if len(ends) != 1 || ends[0].Address != ":"+strconv.Itoa(port) || ends[0].Target != 8080 || ends[0].Error != "" {
		t.Fatalf("endpoints: %+v", ends)
	}
	copies := o.Status.Details.(domain.ServiceStatus).Replicas

	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("GET / HTTP/1.0\r\n\r\n"))
	line, _ := bufio.NewReader(c).ReadString('\n')
	c.Close()
	if line != "hello from web\n" {
		t.Fatalf("through the port: %q", line)
	}
	if res, err := m.Act(ctx, ws, "container", "web", "visits", nil, Opts{}); err != nil || len(res.([]domain.RouteAccess)) != 0 {
		t.Fatalf("visits with no log: %+v %v", res, err)
	}

	// Another port replaces no copy, and the old one closes.
	if _, err := m.Edit(ctx, ws, "container", "web", resource.Object{Spec: map[string]any{"publish": to8080(port + 1)}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	o = waitState(t, m, ws, "container", "web", resource.StateReady)
	if now := o.Status.Details.(domain.ServiceStatus).Replicas; len(now) != 1 || now[0].ID != copies[0].ID {
		t.Fatalf("the copy was replaced: %+v %+v", copies, now)
	}
	if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
		c.Close()
		t.Fatal("the old port stayed open")
	}

	// A narrower server setting closes it, and the container says why.
	m.Routes.ServeTCP(ctx, "127.0.0.1", routing.TCPPorts{Min: port, Max: port})
	o, _ = m.Get(ctx, ws, "container", "web")
	if o.Status.State != resource.StateFailed || o.Status.Reason != "PortClosed" || !strings.Contains(o.Status.Message, "outside") {
		t.Fatalf("closed: %+v", o.Status)
	}
	if _, err := m.Delete(ctx, ws, "container", "web", Opts{}); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.WaysIn().Routes(ctx, ""); len(list) != 0 {
		t.Fatalf("left open: %+v", list)
	}
}
