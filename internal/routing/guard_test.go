package routing

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// fakeGuard refuses what its func says and remembers what it was asked.
type fakeGuard struct {
	mu     sync.Mutex
	asked  []string
	refuse func(route, visitor, peer string) bool
}

func (g *fakeGuard) Refuses(ws, route, visitor, peer string) bool {
	g.mu.Lock()
	g.asked = append(g.asked, ws+" "+route+" "+visitor+" "+peer)
	g.mu.Unlock()
	return g.refuse(route, visitor, peer)
}

// A request a firewall refuses gets a plain 403, never reaches the
// application and is in the access log; the guard is told the visitor and,
// behind a proxy, the peer; capivaraflow's own pages are not asked about.
func TestGuardOnHTTPRoutes(t *testing.T) {
	reached := 0
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		io.WriteString(w, "secret page")
	}))
	defer app.Close()
	rr := New(routes{
		{WorkspaceID: "ws", Name: "web", Host: "web.example.com", Path: "/", Service: "a", Port: 80},
		{WorkspaceID: "ws", Name: "open", Host: "open.example.com", Path: "/", Service: "a", Port: 80},
		{WorkspaceID: domain.SystemWorkspaceID, Name: "panel", Host: "panel.example.com", Path: "/", Panel: true},
	}, byName{"a": strings.TrimPrefix(app.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	mem := &memAccess{}
	l := NewAccessLog(mem, 0)
	l.Every = 10 * time.Millisecond
	rr.UseAccessLog(l)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)

	h := rr.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") }))
	get := func(host, remote, peer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://"+host+"/x", nil)
		req.RemoteAddr = remote
		if peer != "" {
			req = req.WithContext(domain.WithPeer(req.Context(), peer))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	// No guard: everything passes.
	if w := get("web.example.com", "203.0.113.9:1", ""); w.Code != 200 {
		t.Fatalf("without a guard: %d", w.Code)
	}
	g := &fakeGuard{refuse: func(route, visitor, _ string) bool { return route == "web" && strings.HasPrefix(visitor, "203.0.113.") }}
	rr.UseGuard(g)
	reached = 0
	w := get("web.example.com", "203.0.113.9:1", "192.0.2.1:443")
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "secret") || reached != 0 {
		t.Fatalf("refused request: %d %q, reached the app %d times", w.Code, w.Body.String(), reached)
	}
	if w := get("web.example.com", "198.51.100.1:1", ""); w.Code != 200 || w.Body.String() != "secret page" {
		t.Fatalf("allowed visitor: %d %q", w.Code, w.Body.String())
	}
	if w := get("open.example.com", "203.0.113.9:1", ""); w.Code != 200 {
		t.Fatalf("another route: %d", w.Code)
	}
	if w := get("panel.example.com", "203.0.113.9:1", ""); w.Body.String() != "panel" {
		t.Fatalf("the panel: %q", w.Body.String())
	}
	g.mu.Lock()
	asked := strings.Join(g.asked, "\n")
	g.mu.Unlock()
	want := "ws web 203.0.113.9:1 192.0.2.1:443\nws web 198.51.100.1:1 198.51.100.1:1\nws open 203.0.113.9:1 203.0.113.9:1"
	if asked != want {
		t.Fatalf("the guard was asked:\n%s\nwant:\n%s", asked, want)
	}
	// A check capivaraflow sends itself is not a visit: no firewall is asked.
	before := reached
	check := Quiet(httptest.NewRequest("GET", "http://web.example.com/x", nil))
	check.RemoteAddr = "203.0.113.9:1"
	cw := httptest.NewRecorder()
	h.ServeHTTP(cw, check)
	g.mu.Lock()
	again := strings.Join(g.asked, "\n")
	g.mu.Unlock()
	if cw.Code != 200 || reached != before+1 || again != want {
		t.Fatalf("the route's own check: %d, guard asked:\n%s", cw.Code, again)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(mem.list()) < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var refused []domain.RouteAccess
	for _, a := range mem.list() {
		if a.Status == http.StatusForbidden {
			refused = append(refused, a)
		}
	}
	if len(refused) != 1 || refused[0].IP != "203.0.113.9" || refused[0].Route != "web.example.com" || refused[0].Service != "" {
		t.Fatalf("the access log of the refusal: %+v", refused)
	}
}

// A tcp connection a firewall refuses is closed before the service is
// reached, and recorded as 403.
func TestGuardOnTCPRoutes(t *testing.T) {
	port := freeTCP(t)
	r := New(routes{{WorkspaceID: "ws", Name: "db", Protocol: domain.ProtocolTCP, ListenPort: port, Service: "pg", Port: 5432}},
		byName{"pg": echo(t)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	refuse := true
	var mu sync.Mutex
	g := &fakeGuard{refuse: func(string, string, string) bool { mu.Lock(); defer mu.Unlock(); return refuse }}
	r.UseGuard(g)
	mem := &memAccess{}
	log := NewAccessLog(mem, 0)
	log.Every = 20 * time.Millisecond
	r.UseAccessLog(log)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go log.Run(ctx)
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	r.ServeTCP(ctx, "127.0.0.1", TCPPorts{Min: port, Max: port})
	say := func() (string, error) {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		io.WriteString(c, "hello\n")
		b := make([]byte, 16)
		n, err := c.Read(b)
		return string(b[:n]), err
	}
	if got, err := say(); err == nil || got != "" {
		t.Fatalf("a refused connection was answered: %q %v", got, err)
	}
	mu.Lock()
	refuse = false
	mu.Unlock()
	if got, err := say(); err != nil || got != "HELLO\n" {
		t.Fatalf("an allowed connection: %q %v", got, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(mem.list()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := mem.list()
	if len(got) != 2 || got[0].Status != 403 || got[0].IP != "127.0.0.1" || got[1].Status != 200 {
		t.Fatalf("recorded: %+v", got)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !strings.HasPrefix(g.asked[0], "ws db 127.0.0.1:") || strings.Count(g.asked[0], "127.0.0.1:") != 2 {
		t.Fatalf("asked: %q", g.asked[0])
	}
}

// A path is the address it means: written another way it leads to the same
// container and passes by the same firewall.
func TestAPathIsReadAsAnAddress(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Host+" "+r.URL.EscapedPath())
	}))
	defer app.Close()
	rr := New(routes{
		{WorkspaceID: "ws", Name: "shop.example.com", Host: "shop.example.com", Path: "/", Service: "a", Port: 80},
		{WorkspaceID: "ws", Name: "shop.example.com/admin", Host: "shop.example.com", Path: "/admin", Service: "a", Port: 80},
		{WorkspaceID: "ws", Name: "shop.example.com/api", Host: "shop.example.com", Path: "/api", Service: "a", Port: 80, StripPath: true},
		{WorkspaceID: "ws", Name: "blog.example.com", Host: "blog.example.com", Path: "/", Service: "a", Port: 80},
	}, byName{"a": strings.TrimPrefix(app.URL, "http://")}, quietLog())
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	rr.UseGuard(&fakeGuard{refuse: func(route, _, _ string) bool { return route == "shop.example.com/admin" }})
	h := rr.Wrap(http.NotFoundHandler())
	get := func(host, path string) string {
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		u, err := url.ParseRequestURI(path)
		if err != nil {
			t.Fatal(err)
		}
		req.URL.Path, req.URL.RawPath = u.Path, u.RawPath
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			return strconv.Itoa(w.Code)
		}
		return strings.TrimPrefix(w.Body.String(), host+" ")
	}
	for path, want := range map[string]string{
		"/admin": "403", "/admin/": "403", "/admin/x": "403", "/%61dmin": "403", "//admin": "403", "/./admin": "403", "/x/../admin/y": "403",
		"/x%2f..%2fadmin": "403", "/ADMIN/x": "403", "/admin;v=1": "403", "/%2561dmin": "403", `/x\..\admin`: "403", "/admin%00": "403",
		"/": "/", "/x": "/x", "/administration": "/administration", "/admin/../x/": "/x/", "/a//b": "/a//b", "/a%2Fb": "/a%2Fb", "/x/admin": "/x/admin",
		"/api": "/", "/api/orders/": "/orders/", "//api/orders": "/orders", "/x/../api/orders": "/orders", "/api/https://example.com/a": "/https://example.com/a",
	} {
		if got := get("shop.example.com", path); got != want {
			t.Errorf("%s answered %s, want %s", path, got, want)
		}
	}
	if got := get("blog.example.com", "/ADMIN"); got != "/ADMIN" {
		t.Errorf("another domain: %s", got)
	}
}
