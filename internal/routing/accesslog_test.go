package routing

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

type memAccess struct {
	mu     sync.Mutex
	saved  []domain.RouteAccess
	pruned []time.Time
}

func (m *memAccess) SaveRouteAccess(_ context.Context, l []domain.RouteAccess) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved = append(m.saved, l...)
	return nil
}

func (m *memAccess) PruneRouteAccess(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruned = append(m.pruned, before)
	return 0, nil
}

func (m *memAccess) list() []domain.RouteAccess {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.RouteAccess(nil), m.saved...)
}

// Each request through a route is recorded with its answer; capivaraflow's
// own pages and its checks are not.
func TestAccessLog(t *testing.T) {
	a, b := answer("a"), answer("b")
	defer a.Close()
	defer b.Close()
	addr := func(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "http://") }
	rr := New(routes{
		{WorkspaceID: "ws", Name: "web", Host: "web.example.com", Path: "/",
			Split: []domain.RouteBackend{{Service: "a", Port: 80, Weight: 1}, {Service: "b", Port: 80, Weight: 0}}},
		{WorkspaceID: "ws", Name: "promo", Host: "promo.example.com", Path: "/", App: "landing", AppID: "landing"},
	}, byName{"a": addr(a), "b": addr(b)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	mem := &memAccess{}
	l := NewAccessLog(mem, 0)
	l.Every = 10 * time.Millisecond
	rr.UseAccessLog(l)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()

	h := rr.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") }))
	req := httptest.NewRequest("POST", "http://web.example.com/cart?x=1", nil)
	req.RemoteAddr = "203.0.113.9:5555"
	req.Header.Set("User-Agent", "test-browser")
	h.ServeHTTP(httptest.NewRecorder(), req)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://promo.example.com/promo", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://panel.example.com/", nil))
	h.ServeHTTP(httptest.NewRecorder(), Quiet(httptest.NewRequest("GET", "http://web.example.com/check", nil)))

	deadline := time.Now().Add(2 * time.Second)
	for len(mem.list()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	got := mem.list()
	if len(got) != 2 {
		t.Fatalf("recorded: %+v", got)
	}
	w := got[0]
	if w.Route != "web.example.com" || w.WorkspaceID != "ws" || w.Method != "POST" || w.Path != "/cart" || w.Status != 200 || w.IP != "203.0.113.9" ||
		w.Agent != "test-browser" || w.Service != "a" || w.Bytes != int64(len("a web.example.com")) || w.TLS || w.Host != "web.example.com" {
		t.Fatalf("request: %+v", w)
	}
	if p := got[1]; p.Route != "promo.example.com" || p.Status != http.StatusFound || p.Service != "" {
		t.Fatalf("app request: %+v", p)
	}
	if len(mem.pruned) == 0 || time.Since(mem.pruned[0]) < 13*24*time.Hour {
		t.Fatalf("pruned: %v", mem.pruned)
	}
}

// A full queue drops requests instead of slowing them down; what is queued
// at the end is still written.
func TestAccessLogQueue(t *testing.T) {
	mem := &memAccess{}
	l := NewAccessLog(mem, time.Hour)
	l.queue = make(chan domain.RouteAccess, 2)
	l.Batch = 1
	for range 3 {
		l.add(domain.RouteAccess{Route: "x"})
	}
	if l.Dropped() != 1 {
		t.Fatalf("dropped: %d", l.Dropped())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.Run(ctx)
	if len(mem.list()) != 2 {
		t.Fatalf("written at the end: %d", len(mem.list()))
	}
	// A batch fills up before the tick.
	l2 := NewAccessLog(mem, time.Hour)
	l2.Batch, l2.Every = 1, time.Hour
	ctx2, cancel2 := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l2.Run(ctx2); close(done) }()
	l2.add(domain.RouteAccess{Route: "y"})
	deadline := time.Now().Add(2 * time.Second)
	for len(mem.list()) < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel2()
	<-done
	if len(mem.list()) != 3 {
		t.Fatalf("batch: %d", len(mem.list()))
	}
}

type hijackable struct {
	*httptest.ResponseRecorder
}

func (hijackable) Hijack() (net.Conn, *bufio.ReadWriter, error) { return nil, nil, nil }

// The counting writer passes streaming and WebSockets through.
func TestServedWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	s := &served{ResponseWriter: rec}
	s.Flush()
	if !rec.Flushed || s.Unwrap() != rec {
		t.Fatal("flush")
	}
	if _, _, err := s.Hijack(); err == nil {
		t.Fatal("a recorder cannot be hijacked")
	}
	s.WriteHeader(201)
	s.WriteHeader(500)
	if s.status != 201 {
		t.Fatalf("status: %d", s.status)
	}
	h := &served{ResponseWriter: hijackable{httptest.NewRecorder()}}
	if _, _, err := h.Hijack(); err != nil || h.status != http.StatusSwitchingProtocols {
		t.Fatalf("hijack: %v %d", err, h.status)
	}
	noteService(httptest.NewRequest("GET", "/", nil), "x") // no writer: nothing to note
}
