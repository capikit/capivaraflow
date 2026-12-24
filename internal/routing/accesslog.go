package routing

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"capivaraflow/internal/domain"
)

// The access log: every request that comes in through a route is recorded
// (who, when, what, the answer, how long, how much), queued and written in
// batches, so a busy route costs one insert every few seconds. When the
// queue is full, requests are counted as dropped rather than slowing the
// visitors down.

// AccessStore keeps the access log.
type AccessStore interface {
	SaveRouteAccess(ctx context.Context, list []domain.RouteAccess) error
	PruneRouteAccess(ctx context.Context, before time.Time) (int64, error)
}

// AccessLog queues requests for the store.
type AccessLog struct {
	store AccessStore
	keep  time.Duration
	queue chan domain.RouteAccess
	// Every is how often the queue is written; Batch the most per write.
	Every   time.Duration
	Batch   int
	dropped atomic.Int64
	now     func() time.Time
}

// NewAccessLog keeps requests for keep (0: 14 days).
func NewAccessLog(st AccessStore, keep time.Duration) *AccessLog {
	if keep <= 0 {
		keep = 14 * 24 * time.Hour
	}
	return &AccessLog{store: st, keep: keep, queue: make(chan domain.RouteAccess, 8192), Every: 2 * time.Second, Batch: 500, now: time.Now}
}

// Dropped is how many requests the full queue could not take.
func (l *AccessLog) Dropped() int64 { return l.dropped.Load() }

func (l *AccessLog) add(a domain.RouteAccess) {
	select {
	case l.queue <- a:
	default:
		l.dropped.Add(1)
	}
}

// Run writes the queue until ctx ends (then writes what is left), and
// deletes requests older than the retention every hour.
func (l *AccessLog) Run(ctx context.Context) {
	tick := time.NewTicker(l.Every)
	defer tick.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	l.prune(ctx)
	var batch []domain.RouteAccess
	flush := func(ctx context.Context) {
		if len(batch) > 0 {
			_ = l.store.SaveRouteAccess(ctx, batch)
			batch = batch[:0]
		}
	}
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case a := <-l.queue:
					batch = append(batch, a)
				default:
					c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
					flush(c)
					cancel()
					return
				}
			}
		case a := <-l.queue:
			batch = append(batch, a)
			if len(batch) >= l.Batch {
				flush(ctx)
			}
		case <-tick.C:
			flush(ctx)
		case <-prune.C:
			l.prune(ctx)
		}
	}
}

func (l *AccessLog) prune(ctx context.Context) {
	_, _ = l.store.PruneRouteAccess(ctx, l.now().Add(-l.keep))
}

// UseAccessLog records every request routes answer. Call it before serving.
func (r *Router) UseAccessLog(l *AccessLog) {
	r.mu.Lock()
	r.access = l
	r.mu.Unlock()
}

// served is what a request's answer was, counted as it is written.
type served struct {
	http.ResponseWriter
	status  int
	bytes   int64
	service string // the one that answered, set by the proxy
}

func (s *served) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *served) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// Flush lets streamed answers (server-sent events) through.
func (s *served) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack lets WebSockets through.
func (s *served) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("the connection cannot be taken over")
	}
	if s.status == 0 {
		s.status = http.StatusSwitchingProtocols
	}
	return h.Hijack()
}

func (s *served) Unwrap() http.ResponseWriter { return s.ResponseWriter }

type servedKey struct{}
type quietKey struct{}

// Quiet marks a request capivaraflow sends itself (a route's check), which
// the access log leaves out.
func Quiet(req *http.Request) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), quietKey{}, true))
}

func quiet(req *http.Request) bool { return req.Context().Value(quietKey{}) != nil }

// noteService records which service a proxied request went to.
func noteService(req *http.Request, name string) {
	if s, ok := req.Context().Value(servedKey{}).(*served); ok {
		s.service = name
	}
}

// logged serves a request of a route and records it.
func (r *Router) logged(rt domain.Route, w http.ResponseWriter, req *http.Request, serve func(http.ResponseWriter, *http.Request)) {
	r.mu.RLock()
	l := r.access
	r.mu.RUnlock()
	if l == nil || quiet(req) {
		serve(w, req)
		return
	}
	start := time.Now()
	s := &served{ResponseWriter: w}
	serve(s, req.WithContext(context.WithValue(req.Context(), servedKey{}, s)))
	ip := req.RemoteAddr
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	status := s.status
	if status == 0 {
		status = http.StatusOK
	}
	l.add(domain.RouteAccess{WorkspaceID: rt.WorkspaceID, Route: domain.AccessKey(rt.Door()), At: start, Method: req.Method, Host: req.Host,
		Path: req.URL.Path, Status: status, DurationMs: time.Since(start).Milliseconds(), Bytes: s.bytes, IP: ip,
		TLS: req.TLS != nil, Agent: req.UserAgent(), Service: s.service})
}
