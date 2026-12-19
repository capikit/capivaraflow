package routing

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// echo serves lines back, upper-cased, until the client ends.
func echo(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					io.WriteString(c, strings.ToUpper(sc.Text())+"\n")
				}
			}()
		}
	}()
	return l.Addr().String()
}

func freeTCP(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestParseTCPPorts(t *testing.T) {
	if p, err := ParseTCPPorts(""); err != nil || p.Min != 0 || p.Allows(1) || p.String() != "none" {
		t.Fatalf("empty: %+v %v", p, err)
	}
	p, err := ParseTCPPorts("30000-30010")
	if err != nil || !p.Allows(30000) || !p.Allows(30010) || p.Allows(30011) || p.String() != "30000-30010" {
		t.Fatalf("range: %+v %v", p, err)
	}
	for _, bad := range []string{"x", "3-1", "0-10", "1-70000"} {
		if _, err := ParseTCPPorts(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

// A tcp route passes a server port to the service and records each
// connection; a port outside the range, taken, or a service that does not
// answer is said so.
func TestTCPRoute(t *testing.T) {
	// Two ports in a row for db and down, and another for busy.
	var port, taken int
	for {
		port, taken = freeTCP(t), freeTCP(t)
		if taken == port+1 || taken == port {
			continue
		}
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port+1)); err == nil {
			l.Close()
			break
		}
	}
	busy, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(taken))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	list := routes{
		{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "pg", Port: 5432},
		{WorkspaceID: "ws", Name: "down", Protocol: domain.ProtocolTCP, ListenPort: port + 1, Service: "gone", Port: 5432},
		{WorkspaceID: "ws", Name: "far", Protocol: domain.ProtocolTCP, ListenPort: 70, Service: "pg", Port: 5432},
		{WorkspaceID: "ws", Name: "busy", Protocol: domain.ProtocolTCP, ListenPort: taken, Service: "pg", Port: 5432},
		{WorkspaceID: "ws", Name: "web", Host: "web.example.com", Path: "/", Service: "pg", Port: 80},
	}
	r := New(list, byName{"pg": echo(t), "gone": "127.0.0.1:1"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mem := &memAccess{}
	log := NewAccessLog(mem, 0)
	log.Every = 50 * time.Millisecond
	r.UseAccessLog(log)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go log.Run(ctx)
	if open, _, problem := r.TCPState("ws", "db"); open || !strings.Contains(problem, "not served") {
		t.Fatalf("before ServeTCP: %v %q", open, problem)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Match("", "/"); ok {
		t.Fatal("a tcp route matched an http request")
	}
	if _, ok := r.Match("web.example.com", "/"); !ok {
		t.Fatal("the http route is gone")
	}
	lo, hi := min(port, taken), max(port, taken)+1
	r.ServeTCP(ctx, "127.0.0.1", TCPPorts{Min: lo, Max: hi})

	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "hello\n")
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || line != "HELLO\n" {
		t.Fatalf("through the route: %q %v", line, err)
	}
	if open, n, _ := r.TCPState("ws", "db"); !open || n != 1 {
		t.Fatalf("state: %v %d", open, n)
	}
	c.Close()
	// A reload with the same routes keeps their listeners.
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if open, _, problem := r.TCPState("ws", "db"); !open {
		t.Fatalf("after a reload: %q", problem)
	}

	d, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port+1))
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(d) // the route closes it: the service is not there
	d.Close()
	if _, _, problem := r.TCPState("ws", "far"); !strings.Contains(problem, "outside") {
		t.Fatalf("far: %q", problem)
	}
	if _, _, problem := r.TCPState("ws", "busy"); !strings.Contains(problem, "could not be opened") {
		t.Fatalf("busy: %q", problem)
	}
	if _, _, problem := r.TCPState("ws", "nope"); problem != "not open yet" {
		t.Fatalf("nope: %q", problem)
	}

	deadline := time.Now().Add(5 * time.Second)
	for len(mem.list()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := map[string]domain.RouteAccess{}
	for _, a := range mem.list() {
		got[a.Route] = a
	}
	if a := got["db"]; a.Method != "TCP" || a.Status != 200 || a.Bytes != 12 || a.IP != "127.0.0.1" || a.Service != "pg" || a.Path != domain.TCPPath(port) {
		t.Fatalf("db access: %+v", a)
	}
	if a := got["down"]; a.Status != 502 {
		t.Fatalf("down access: %+v", a)
	}

	// A changed route moves to its new port; a deleted one closes.
	list[0].ListenPort = port + 1
	list[1].ListenPort = port
	r.src = list[:2]
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, problem := r.TCPState("ws", "far"); problem != "not open yet" {
		t.Fatalf("deleted route: %q", problem)
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond); err == nil {
		t.Fatal("the port stayed open after the end")
	}
}
