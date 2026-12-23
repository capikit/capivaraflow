package routing

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// An application behind a route never sees or sets capivaraflow's own session
// cookie, and no workspace takes an address of capivaraflow itself.
func TestRoutesAreKeptApartFromThePanel(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", SessionCookie+"=stolen; Path=/")
		w.Header().Add("Set-Cookie", "cart=1; Path=/")
		io.WriteString(w, "backend cookies="+r.Header.Get("Cookie"))
	}))
	defer backend.Close()
	capivaraflow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "capivaraflow") })
	rr := New(routes{
		{Name: "shop", WorkspaceID: "w1", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{Name: "grab-ip", WorkspaceID: "w1", Host: "192.168.0.10", Path: "/", Service: "web", Port: 80},
		{Name: "grab-name", WorkspaceID: "w1", Host: "home.duckdns.org", Path: "/", Service: "web", Port: 80},
		{Name: "under", WorkspaceID: "w1", Host: "shop.home.duckdns.org", Path: "/", Service: "web", Port: 80},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rr.SetTLS(TLSOptions{Private: fakePrivate{}})
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(capivaraflow)
	get := func(url string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", url, nil)
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: "secret"})
		req.AddCookie(&http.Cookie{Name: "cart", Value: "7"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	w := get("http://shop.example.com/")
	if got := w.Body.String(); got != "backend cookies=cart=7" {
		t.Fatalf("the application saw %q", got)
	}
	if c := w.Header().Values("Set-Cookie"); len(c) != 1 || !strings.HasPrefix(c[0], "cart=") {
		t.Fatalf("cookies set by the application: %v", c)
	}
	if w.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("a route with its own domain was sandboxed")
	}
	for _, u := range []string{"http://192.168.0.10/", "http://home.duckdns.org/"} {
		if got := get(u).Body.String(); got != "capivaraflow" {
			t.Fatalf("%s was handed to a workspace: %q", u, got)
		}
	}
	if got := get("http://shop.home.duckdns.org/").Body.String(); !strings.HasPrefix(got, "backend") {
		t.Fatalf("a name under the DNS certificate's: %q", got)
	}
	for host, own := range map[string]bool{"10.0.0.1": true, "localhost": true, "server": true, "shop.example.com": false, "::1": true} {
		if OwnHost(host) != own {
			t.Errorf("OwnHost(%q) = %v", host, !own)
		}
	}
	_ = domain.Route{}
}

// On a name only routes use, a path no route covers is not found: the panel
// and its API never share an origin with somebody's application. Names of
// capivaraflow itself, and names no route has, still reach the panel.
func TestRouteOnlyNamesNeverShowThePanel(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "backend") }))
	defer backend.Close()
	panel := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") })
	rr := New(routes{
		{Name: "api", WorkspaceID: "w1", Host: "shop.example.com", Path: "/api", Service: "web", Port: 80},
		{Name: "extra", WorkspaceID: domain.SystemWorkspaceID, Host: "panel.example.com", Path: "/extra", Service: "web", Port: 80},
		{Name: "panel", WorkspaceID: domain.SystemWorkspaceID, Host: "panel.example.com", Path: "/", Panel: true},
		{Name: "blog", WorkspaceID: "w1", Host: "flows.example.com", Path: "/blog", Service: "web", Port: 80},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rr.SetTLS(TLSOptions{UIHost: "flows.example.com"})
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(panel)
	for url, want := range map[string]string{
		"http://shop.example.com/api/x":      "backend",
		"http://shop.example.com/":           "404",
		"http://shop.example.com:8443/login": "404",
		"http://SHOP.example.com./api/v1/me": "backend",
		"http://panel.example.com/":          "panel",
		"http://flows.example.com/":          "panel",
		"http://other.example.com/":          "panel",
		"http://localhost/":                  "panel",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		got := strings.TrimSpace(w.Body.String())
		if w.Code == http.StatusNotFound {
			got = "404"
		}
		if got != want {
			t.Errorf("%s answered %q, want %q", url, got, want)
		}
	}
}
