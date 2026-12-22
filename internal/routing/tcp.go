package routing

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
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

// How long a tcp route's connection may stay quiet: tcpIdle with nothing
// moving either way, tcpLinger for the other direction once one side has
// ended (a client gone half-way would keep it open forever). Atomic so
// tests can shorten them.
var tcpIdle, tcpLinger atomic.Int64

func init() {
	tcpIdle.Store(int64(time.Hour))
	tcpLinger.Store(int64(30 * time.Second))
}

// tcpListener is one tcp route's open port.
type tcpListener struct {
	key  string // routeKey: a changed route gets a new listener
	ln   net.Listener
	err  string
	open atomic.Int64 // connections now
	// gone is closed when the route is deleted: its connections end.
	gone     chan struct{}
	goneOnce sync.Once
}

func newTCPListener(key string) *tcpListener {
	return &tcpListener{key: key, gone: make(chan struct{})}
}

// end ends the route's open connections.
func (l *tcpListener) end() { l.goneOnce.Do(func() { close(l.gone) }) }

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

// syncTCP opens the ports of new tcp routes, tries again those that could
// not be opened, and closes those of routes gone or changed. Open
// connections of a changed route go on to their end; those of a deleted
// route are ended.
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
		rt, ok := want[id]
		if ok && routeKey(rt) == l.key {
			continue
		}
		if l.ln != nil {
			l.ln.Close()
		}
		if !ok {
			l.end()
		}
		delete(r.tcp, id)
	}
	for id, rt := range want {
		l := r.tcp[id]
		if l != nil && l.ln != nil {
			continue
		}
		if l == nil {
			l = newTCPListener(routeKey(rt))
			r.tcp[id] = l
		}
		if !r.tcpPorts.Allows(rt.ListenPort) {
			l.err = fmt.Sprintf("port %d is outside the ports tcp routes may take on this server (%s; routes.tcp_ports)", rt.ListenPort, r.tcpPorts)
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(r.tcpHost, strconv.Itoa(rt.ListenPort)))
		if err != nil {
			l.err = fmt.Sprintf("port %d of the server could not be opened: %v", rt.ListenPort, errors.Unwrap(err))
			continue
		}
		l.ln, l.err = ln, ""
		go r.acceptTCP(r.tcpCtx, id, rt, l, ln)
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

// temporaryAccept tells an accept error that goes away by itself (too many
// open files, a client gone before it was taken) from one that does not.
func temporaryAccept(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	for _, e := range []error{syscall.EMFILE, syscall.ENFILE, syscall.ENOBUFS, syscall.ENOMEM, syscall.ECONNABORTED, syscall.ECONNRESET} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func (r *Router) acceptTCP(ctx context.Context, id string, rt domain.Route, l *tcpListener, ln net.Listener) {
	var wait time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return // closed on purpose
			}
			if temporaryAccept(err) {
				// Back off like net/http: 5ms doubling up to a second.
				wait = min(max(2*wait, 5*time.Millisecond), time.Second)
				select {
				case <-time.After(wait):
					continue
				case <-ctx.Done():
					return
				case <-l.gone:
					return
				}
			}
			// The port cannot take connections any more: say so, and let the
			// next sync open it again.
			r.mu.Lock()
			if r.tcp[id] == l && l.ln == ln {
				l.ln = nil
				l.err = fmt.Sprintf("port %d of the server stopped taking connections: %v", rt.ListenPort, err)
			}
			r.mu.Unlock()
			ln.Close()
			if r.log != nil {
				r.log.Warn("tcp route stopped taking connections", "route", id, "port", rt.ListenPort, "err", err)
			}
			return
		}
		wait = 0
		l.open.Add(1)
		go func() {
			defer l.open.Add(-1)
			r.passTCP(ctx, rt, c, l.gone)
		}()
	}
}

// passTCP connects one client to the service and copies both ways until
// both sides end, then records the connection. When one side ends, the
// other is told (half-close) and has tcpLinger to finish; a connection
// quiet for tcpIdle, a deleted route (gone) or the end of ctx end it.
func (r *Router) passTCP(ctx context.Context, rt domain.Route, c net.Conn, gone <-chan struct{}) {
	defer c.Close()
	start := time.Now()
	r.mu.RLock()
	dial, access := r.dial, r.access
	r.mu.RUnlock()
	status := 200
	var in, out int64
	var up net.Conn
	var err error
	// A tcp connection has no proxy header: who connects is the visitor.
	blocked := r.refused(rt, c.RemoteAddr().String(), "")
	if !blocked {
		// Long enough for a sleeping deployment to wake; one that is not
		// being woken is answered by the orchestrator within seconds.
		dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		up, err = dial.DialService(dctx, rt.WorkspaceID, rt.Service, rt.Port)
		cancel()
	}
	if blocked {
		status = 403 // refused by a firewall: closed without a word
	} else if err != nil {
		status = 502
	} else {
		p := &tcpPipe{}
		p.last.Store(time.Now().UnixNano())
		finished := make(chan struct{})
		go func() { // a deleted route or the end of the server ends it
			select {
			case <-finished:
				return
			case <-ctx.Done():
			case <-gone:
			}
			c.Close()
			up.Close()
		}()
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			in = p.copy(up, c)
			closeWrite(up)
			p.linger(up)
		}()
		out = p.copy(c, up)
		closeWrite(c)
		p.linger(c)
		wg.Wait()
		close(finished)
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

// tcpPipe is what both directions of a connection share: when data last
// moved either way, and whether one side has ended.
type tcpPipe struct {
	last      atomic.Int64 // unix nanoseconds
	lingering atomic.Bool
}

// linger starts the end of a connection one side of which has ended: the
// other direction, reading from other, has tcpLinger to finish.
func (p *tcpPipe) linger(other net.Conn) {
	p.lingering.Store(true)
	_ = other.SetReadDeadline(time.Now().Add(time.Duration(tcpLinger.Load())))
}

func (p *tcpPipe) quiet() time.Duration {
	if p.lingering.Load() {
		return time.Duration(tcpLinger.Load())
	}
	return time.Duration(tcpIdle.Load())
}

// copy moves src to dst until src ends, either fails, or nothing has moved
// either way for quiet(); it returns the bytes moved.
func (p *tcpPipe) copy(dst, src net.Conn) int64 {
	buf := make([]byte, 32*1024)
	var n int64
	for {
		q := p.quiet()
		_ = src.SetReadDeadline(time.Now().Add(q))
		if p.quiet() != q { // linger began meanwhile: keep its shorter deadline
			q = p.quiet()
			_ = src.SetReadDeadline(time.Now().Add(q))
		}
		nr, er := src.Read(buf)
		if nr > 0 {
			p.last.Store(time.Now().UnixNano())
			_ = dst.SetWriteDeadline(time.Now().Add(q))
			nw, ew := dst.Write(buf[:nr])
			n += int64(nw)
			if ew != nil {
				return n
			}
			p.last.Store(time.Now().UnixNano())
		}
		if er != nil {
			var ne net.Error
			if errors.As(er, &ne) && ne.Timeout() && time.Since(time.Unix(0, p.last.Load())) < p.quiet() {
				continue // the other way is busy
			}
			return n
		}
	}
}

// closeWrite tells the other side nothing more is coming, when the
// connection can say so (TCP), so each direction ends on its own.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
