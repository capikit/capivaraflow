package routing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// hold is a service that takes connections, reads what comes and never
// answers nor closes (until the test ends).
func hold(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			go io.Copy(io.Discard, c)
		}
	}()
	return l.Addr().String()
}

// tcpRouter serves the given routes on 127.0.0.1 over ports lo..hi.
func tcpRouter(t *testing.T, list *routes, svc string, lo, hi int) (*Router, context.Context) {
	r := New(list, byName{"svc": svc}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	r.ServeTCP(ctx, "127.0.0.1", TCPPorts{Min: lo, Max: hi})
	return r, ctx
}

func shorten(t *testing.T, idle, linger time.Duration) {
	oldIdle, oldLinger := tcpIdle.Load(), tcpLinger.Load()
	tcpIdle.Store(int64(idle))
	tcpLinger.Store(int64(linger))
	t.Cleanup(func() { tcpIdle.Store(oldIdle); tcpLinger.Store(oldLinger) })
}

// ended tells whether the route closed c within d.
func ended(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	_, err := io.ReadAll(c)
	var ne net.Error
	return !(errors.As(err, &ne) && ne.Timeout())
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A port that could not be opened is tried again on the next sync.
func TestTCPRouteRetriesAPortThatWasTaken(t *testing.T) {
	port := freeTCP(t)
	busy, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	list := routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "svc", Port: 1}}
	r, ctx := tcpRouter(t, &list, echo(t), port, port)
	if open, _, problem := r.TCPState("ws", "db"); open || !strings.Contains(problem, "could not be opened") {
		t.Fatalf("taken: %v %q", open, problem)
	}
	busy.Close()
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if open, _, problem := r.TCPState("ws", "db"); !open || problem != "" {
		t.Fatalf("after the port was freed: %v %q", open, problem)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// A client that says nothing for the idle time is let go.
func TestTCPRouteIdleTimeout(t *testing.T) {
	shorten(t, 200*time.Millisecond, 200*time.Millisecond)
	port := freeTCP(t)
	list := routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "svc", Port: 1}}
	r, _ := tcpRouter(t, &list, hold(t), port, port)
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !ended(c, 3*time.Second) {
		t.Fatal("an idle connection stayed open")
	}
	waitFor(t, "the connection is still counted", func() bool { _, n, _ := r.TCPState("ws", "db"); return n == 0 })
}

// When the client ends its side, the service gets the linger time to
// finish; one that never does is closed.
func TestTCPRouteLingerAfterOneSideEnds(t *testing.T) {
	shorten(t, time.Hour, 200*time.Millisecond)
	port := freeTCP(t)
	list := routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "svc", Port: 1}}
	tcpRouter(t, &list, hold(t), port, port)
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "bye\n")
	c.(*net.TCPConn).CloseWrite()
	if !ended(c, 3*time.Second) {
		t.Fatal("the service side stayed open after the client ended")
	}
}

// Deleting a route ends its open connections.
func TestTCPRouteDeleteEndsConnections(t *testing.T) {
	port := freeTCP(t)
	list := routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "svc", Port: 1}}
	r, ctx := tcpRouter(t, &list, hold(t), port, port)
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "hi\n")
	waitFor(t, "the connection is not counted", func() bool { _, n, _ := r.TCPState("ws", "db"); return n == 1 })
	list = nil
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if !ended(c, 3*time.Second) {
		t.Fatal("the deleted route's connection stayed open")
	}
}

// fakeListener returns the errors given, then net.ErrClosed.
type fakeListener struct {
	errs  []error
	calls atomic.Int32
}

func (f *fakeListener) Accept() (net.Conn, error) {
	n := int(f.calls.Add(1)) - 1
	if n < len(f.errs) {
		return nil, f.errs[n]
	}
	return nil, net.ErrClosed
}
func (f *fakeListener) Close() error   { return nil }
func (f *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

// A temporary accept error (too many open files) is waited out; a
// permanent one marks the port closed with the reason, and the next sync
// opens it again.
func TestTCPRouteAcceptErrors(t *testing.T) {
	port := freeTCP(t)
	list := routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "svc", Port: 1}}
	r, ctx := tcpRouter(t, &list, echo(t), port, port)
	id, rt := "ws/db", list[0]
	r.mu.Lock()
	l := r.tcp[id]
	real := l.ln
	r.mu.Unlock()

	emfile := &acceptErrno{err: syscall.EMFILE}
	tmp := &fakeListener{errs: []error{emfile, emfile, emfile}}
	done := make(chan struct{})
	go func() { r.acceptTCP(ctx, id, rt, l, tmp); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("acceptTCP did not return")
	}
	if n := tmp.calls.Load(); n != 4 {
		t.Fatalf("accept was called %d times, want 4 (three retries)", n)
	}
	if open, _, _ := r.TCPState("ws", "db"); !open {
		t.Fatal("a temporary error closed the port")
	}

	// A permanent error on the listener in use.
	bad := &fakeListener{errs: []error{errors.New("listener broken")}}
	r.mu.Lock()
	l.ln = bad
	r.mu.Unlock()
	real.Close() // its own acceptTCP ends quietly
	r.acceptTCP(ctx, id, rt, l, bad)
	open, _, problem := r.TCPState("ws", "db")
	if open || !strings.Contains(problem, "stopped taking connections") {
		t.Fatalf("permanent error: %v %q", open, problem)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if open, _, problem := r.TCPState("ws", "db"); !open || problem != "" {
		t.Fatalf("not opened again: %v %q", open, problem)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// acceptErrno wraps an errno the way accept(2) failures come.
type acceptErrno struct{ err error }

func (e *acceptErrno) Error() string { return "accept: " + e.err.Error() }
func (e *acceptErrno) Unwrap() error { return e.err }
