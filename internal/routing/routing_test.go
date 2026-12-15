package routing

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llmflow/internal/domain"
)

type routes []domain.Route

func (r routes) Routes(context.Context, string) ([]domain.Route, error) { return r, nil }

type dialer struct{ addr string }

func (d dialer) DialService(ctx context.Context, _, name string, _ int) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.addr)
}

func TestRouter(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "backend "+r.URL.Path+" host="+r.Host)
	}))
	defer backend.Close()
	llmflow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "llmflow "+r.URL.Path) })

	rr := New(routes{
		{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{Name: "api", Host: "shop.example.com", Path: "/api", Service: "api", Port: 80, StripPath: true},
		{Name: "promo", Path: "/promo", App: "landing", AppID: "landing"},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(llmflow)
	for _, c := range []struct{ host, path, want string }{
		{"shop.example.com", "/cart", "backend /cart host=shop.example.com"},
		{"shop.example.com:8443", "/api/items", "backend /items host=shop.example.com:8443"},
		{"other.example.com", "/cart", "llmflow /cart"},
		{"other.example.com", "/apps/landing", "llmflow /apps/landing"},
		{"other.example.com", "/promotion", "llmflow /promotion"},
	} {
		req := httptest.NewRequest("GET", "http://"+c.host+c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if got := w.Body.String(); got != c.want {
			t.Errorf("%s%s: got %q, want %q", c.host, c.path, got, c.want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://x/promo/a", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/apps/landing" {
		t.Errorf("app route: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestRouteValidation(t *testing.T) {
	for _, r := range []domain.Route{
		{Name: "a", Path: "/", Service: "web", Port: 80},            // every path without a host
		{Name: "a", Path: "/api/x", Service: "web", Port: 80},       // llmflow's own path
		{Name: "a", Host: "http://x.com", Service: "web", Port: 80}, // scheme in host
		{Name: "a", Host: "x.com", Service: "web"},                  // no port
		{Name: "a", Host: "x.com", Service: "web", Port: 80, App: "y"},
		{Name: "a", Host: "x.com"},
	} {
		if err := r.Normalize(); err == nil {
			t.Errorf("%+v should be invalid", r)
		}
	}
	ok := domain.Route{Name: "Shop", Host: "Shop.Example.com.", Path: "/store/", Service: "web", Port: 80}
	if err := ok.Normalize(); err != nil || ok.Host != "shop.example.com" || ok.Path != "/store" || ok.Name != "shop" {
		t.Fatalf("normalize: %+v %v", ok, err)
	}
}
