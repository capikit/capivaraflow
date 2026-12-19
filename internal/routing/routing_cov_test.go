package routing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/domain"
)

// mutableRoutes is a source whose routes change between reloads.
type mutableRoutes struct {
	mu   sync.Mutex
	list []domain.Route
	err  error
}

func (m *mutableRoutes) Routes(context.Context, string) ([]domain.Route, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.Route(nil), m.list...), m.err
}

func (m *mutableRoutes) set(list []domain.Route, err error) {
	m.mu.Lock()
	m.list, m.err = list, err
	m.mu.Unlock()
}

// A reload keeps the proxies of routes that did not change and drops the
// others; a source that fails leaves the routes as they were.
func TestReloadKeepsAndDropsProxiesCov(t *testing.T) {
	backend := answer("a")
	defer backend.Close()
	shop := domain.Route{WorkspaceID: "ws", Name: "shop", Host: "shop.example.com", Path: "/", Service: "a", Port: 80}
	api := domain.Route{WorkspaceID: "ws", Name: "api", Host: "api.example.com", Path: "/", Service: "a", Port: 80}
	src := &mutableRoutes{list: []domain.Route{shop, api}}
	rr := New(src, byName{"a": strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.NotFoundHandler())
	for _, host := range []string{"shop.example.com", "api.example.com"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", host, w.Code, w.Body)
		}
	}
	rr.mu.RLock()
	before := rr.proxies[routeKey(shop)]
	n := len(rr.proxies)
	rr.mu.RUnlock()
	if before == nil || n != 2 {
		t.Fatalf("proxies: %d", n)
	}

	src.set([]domain.Route{shop}, nil)
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	rr.mu.RLock()
	kept, n := rr.proxies[routeKey(shop)], len(rr.proxies)
	rr.mu.RUnlock()
	if kept != before || n != 1 {
		t.Fatalf("after reload: kept %v, %d proxies", kept == before, n)
	}

	src.set(nil, errors.New("database is closed"))
	if err := rr.Reload(context.Background()); err == nil || err.Error() != "database is closed" {
		t.Fatalf("failing source: %v", err)
	}
	if _, ok := rr.Match("shop.example.com", "/"); !ok {
		t.Fatal("a failed reload dropped the routes")
	}
}

// The panel's own route hands its requests to capivaraflow.
func TestPanelRouteServesThePanelCov(t *testing.T) {
	rr := New(routes{{WorkspaceID: domain.SystemWorkspaceID, Name: "panel", Host: "panel.example.com", Path: "/", Panel: true}},
		byName{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	rr.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") })).
		ServeHTTP(w, httptest.NewRequest("GET", "http://panel.example.com/workflows", nil))
	if w.Body.String() != "panel" {
		t.Fatalf("panel route: %q", w.Body)
	}
}

func TestOwnHostMachineNameCov(t *testing.T) {
	name, err := os.Hostname()
	if err != nil || name == "" {
		t.Skip("no hostname")
	}
	short, _, _ := strings.Cut(strings.ToLower(name), ".")
	if !OwnHost(short + ".lan") {
		t.Fatalf("%s.lan is this machine", short)
	}
	if OwnHost("shop.example.com") {
		t.Fatal("a domain is not this machine")
	}
}

// An answer with no status written is recorded as 200, as net/http sends it.
func TestAccessLogDefaultStatusCov(t *testing.T) {
	mem := &memAccess{}
	l := NewAccessLog(mem, 0)
	rr := &Router{}
	rr.UseAccessLog(l)
	rt := domain.Route{WorkspaceID: "ws", Name: "shop"}
	req := httptest.NewRequest("GET", "http://shop.example.com/a", nil)
	rr.logged(rt, httptest.NewRecorder(), req, func(http.ResponseWriter, *http.Request) {})
	rr.logged(rt, httptest.NewRecorder(), req, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "body") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.Run(ctx)
	got := mem.list()
	if len(got) != 2 || got[0].Status != http.StatusOK || got[0].Bytes != 0 || got[1].Status != http.StatusOK || got[1].Bytes != 4 {
		t.Fatalf("recorded: %+v", got)
	}
}

func TestPanelNamesCov(t *testing.T) {
	r := &Router{}
	r.SetTLS(TLSOptions{Private: fakePrivate{}, UIHost: "panel.example.com"})
	if got := r.PanelNames(); len(got) != 2 || got[0] != "panel.example.com" || got[1] != "home.duckdns.org" {
		t.Fatalf("names: %v", got)
	}
	r.SetTLS(TLSOptions{Private: fakePrivate{}, UIHost: "home.duckdns.org"})
	if got := r.PanelNames(); len(got) != 1 {
		t.Fatalf("one name twice: %v", got)
	}
}
