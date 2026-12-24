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

	"capivaraflow/internal/domain"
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
	capivaraflow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "capivaraflow "+r.URL.Path) })

	rr := New(routes{
		{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{Name: "api", Host: "shop.example.com", Path: "/api", Service: "api", Port: 80, StripPath: true},
		{Name: "promo", Host: "promo.example.com", Path: "/promo", App: "landing", AppID: "landing"},
		{Name: "site", Host: "site.example.com", Path: "/", App: "site", AppID: "site"},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(capivaraflow)
	for _, c := range []struct{ host, path, want string }{
		{"shop.example.com", "/cart", "backend /cart host=shop.example.com"},
		{"shop.example.com:8443", "/api/items", "backend /items host=shop.example.com:8443"},
		{"other.example.com", "/cart", "capivaraflow /cart"},
		{"other.example.com", "/apps/landing", "capivaraflow /apps/landing"},
		{"other.example.com", "/promotion", "capivaraflow /promotion"},
		{"other.example.com", "/promo/a", "capivaraflow /promo/a"},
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
	// The panel's editor does not exist at an app's address: back to the app.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://site.example.com/apps/site/edit", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Errorf("editor at an app's address: %d %s", w.Code, w.Header().Get("Location"))
	}
	// An app for members asks for the sign-in at its own address, so signing
	// in and out reach capivaraflow there; the rest of the API still does not.
	for path, want := range map[string]int{
		"/api/v1/auth/login": http.StatusOK, "/api/v1/auth/logout": http.StatusOK,
		"/api/v1/apps/site/view": http.StatusOK, "/api/v1/apps/site/../other": http.StatusNotFound, "/apps/site/..": http.StatusNotFound,
		"/api/v1/auth/me": http.StatusNotFound, "/api/v1/workspaces": http.StatusNotFound,
	} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "http://site.example.com"+path, nil))
		if w.Code != want {
			t.Errorf("%s at an app's address: %d, want %d", path, w.Code, want)
		}
	}
}
