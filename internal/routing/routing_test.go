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
		{Name: "promo", Host: "promo.example.com", Path: "/promo", App: "landing", AppID: "landing"},
		{Name: "old", Path: "/old", Service: "web", Port: 80}, // saved before routes needed a domain: never served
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
		{"other.example.com", "/promo/a", "llmflow /promo/a"},
		{"shop2.example.com", "/old/x", "llmflow /old/x"},
	} {
		req := httptest.NewRequest("GET", "http://"+c.host+c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if got := w.Body.String(); got != c.want {
			t.Errorf("%s%s: got %q, want %q", c.host, c.path, got, c.want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://promo.example.com/promo/a", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/apps/landing" {
		t.Errorf("app route without a page: %d %s", w.Code, w.Header().Get("Location"))
	}
	// With the frontend's page, the app is shown at the route's own address.
	rr.AppPage = func(w http.ResponseWriter, _ *http.Request, id, base string) {
		io.WriteString(w, "page "+id+" at "+base)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://promo.example.com/promo/a", nil))
	if w.Code != http.StatusOK || w.Body.String() != "page landing at /promo" {
		t.Errorf("app route: %d %q", w.Code, w.Body.String())
	}
}
