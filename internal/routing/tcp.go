package routing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/domain"
)

// TCP routes: a port of the server whose connections are passed whole to a
// service's port, for databases and other programs that do not speak HTTP.
// Every connection is recorded in the access log (method TCP, the bytes
// both ways, how long it lasted; status 502 when the service could not be
// reached). The router opens the ports only once ServeTCP is called.

// TCPPorts is the range of server ports tcp routes may take.
type TCPPorts struct{ Min, Max int }

// ParseTCPPorts reads "30000-30999" (empty: tcp routes are off).
func ParseTCPPorts(s string) (TCPPorts, error) {
	if s == "" {
		return TCPPorts{}, nil
	}
	var p TCPPorts
	if _, err := fmt.Sscanf(s, "%d-%d", &p.Min, &p.Max); err != nil || p.Min < 1 || p.Max > 65535 || p.Min > p.Max {
		return TCPPorts{}, fmt.Errorf("routes.tcp_ports %q: use a range like 30000-30999", s)
	}
	return p, nil
}

// Allows says whether a tcp route may take port.
func (p TCPPorts) Allows(port int) bool { return p.Min > 0 && port >= p.Min && port <= p.Max }

func (p TCPPorts) String() string {
	if p.Min == 0 {
		return "none"
	}
	return fmt.Sprintf("%d-%d", p.Min, p.Max)
}

// tcpListener is one tcp route's open port.
type tcpListener struct {
	key  string // routeKey: a changed route gets a new listener
	ln   net.Listener
	err  string
	open atomic.Int64 // connections now
}

// ServeTCP opens the ports of tcp routes on host ("" or "0.0.0.0": every
// address) within ports, now and after every Reload, until ctx ends.
func (r *Router) ServeTCP(ctx context.Context, host string, ports TCPPorts) {
	r.mu.Lock()
	r.tcpHost, r.tcpPorts, r.tcpCtx = host, ports, ctx
	for k, l := range r.tcp { // the settings changed: every port again
		if l.ln != nil {
			l.ln.Close()
		}
		delete(r.tcp, k)
	}
	r.mu.Unlock()
	r.syncTCP()
	go func() {
		<-ctx.Done()
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.tcpCtx != ctx {
			return // a later ServeTCP owns the ports now
		}
		for k, l := range r.tcp {
			if l.ln != nil {
				l.ln.Close()
			}
			delete(r.tcp, k)
		}
		r.tcpCtx = nil
	}()
}

// syncTCP opens the ports of new tcp routes and closes those of routes
// gone or changed. Open connections of a closed port go on to their end.
func (r *Router) syncTCP() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tcpCtx == nil || r.tcpCtx.Err() != nil {
		return
	}
	if r.tcp == nil {
		r.tcp = map[string]*tcpListener{}
	}
	want := map[string]domain.Route{}
	for _, rt := range r.tcpRoutes {
		want[rt.WorkspaceID+"/"+rt.Name] = rt
	}
	for id, l := range r.tcp {
		if rt, ok := want[id]; ok && routeKey(rt) == l.key {
			continue
		}
		if l.ln != nil {
			l.ln.Close()
		}
		delete(r.tcp, id)
	}
	for id, rt := range want {
		if _, ok := r.tcp[id]; ok {
			continue
		}
		l := &tcpListener{key: routeKey(rt)}
		r.tcp[id] = l
		if !r.tcpPorts.Allows(rt.ListenPort) {
			l.err = fmt.Sprintf("port %d is outside the ports tcp routes may take on this server (%s; routes.tcp_ports)", rt.ListenPort, r.tcpPorts)
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(r.tcpHost, strconv.Itoa(rt.ListenPort)))
		if err != nil {
			l.err = fmt.Sprintf("port %d of the server could not be opened: %v", rt.ListenPort, errors.Unwrap(err))
			continue
		}
		l.ln = ln
		go r.acceptTCP(r.tcpCtx, rt, l)
	}
}

// TCPState is how a tcp route's port is doing: open (with how many
// connections) or why it is not.
func (r *Router) TCPState(workspaceID, name string) (open bool, conns int64, problem string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	l := r.tcp[workspaceID+"/"+name]
	if l == nil {
		if r.tcpCtx == nil {
			return false, 0, "tcp routes are not served by this process"
		}
		return false, 0, "not open yet"
	}
	return l.ln != nil, l.open.Load(), l.err
}

func (r *Router) acceptTCP(ctx context.Context, rt domain.Route, l *tcpListener) {
	for {
		c, err := l.ln.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return // closed
		}
		l.open.Add(1)
		go func() {
			defer l.open.Add(-1)
			r.passTCP(ctx, rt, c)
		}()
	}
}

// passTCP connects one client to the service and copies both ways until
// either side ends, then records the connection.
func (r *Router) passTCP(ctx context.Context, rt domain.Route, c net.Conn) {
	defer c.Close()
	start := time.Now()
	r.mu.RLock()
	dial, access := r.dial, r.access
	r.mu.RUnlock()
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	up, err := dial.DialService(dctx, rt.WorkspaceID, rt.Service, rt.Port)
	cancel()
	status := 200
	var in, out int64
	if err != nil {
		status = 502
	} else {
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			in, _ = io.Copy(up, c)
			closeWrite(up)
		}()
		out, _ = io.Copy(c, up)
		closeWrite(c)
		wg.Wait()
		up.Close()
	}
	if access == nil {
		return
	}
	ip := c.RemoteAddr().String()
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	access.add(domain.RouteAccess{WorkspaceID: rt.WorkspaceID, Route: rt.Name, At: start, Method: "TCP",
		Path: domain.TCPPath(rt.ListenPort), Status: status, DurationMs: time.Since(start).Milliseconds(),
		Bytes: in + out, IP: ip, Service: rt.Service})
}

// closeWrite tells the other side nothing more is coming, when the
// connection can say so (TCP), so each direction ends on its own.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
