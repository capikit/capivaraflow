package routing

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llmflow/internal/domain"
)

// An application behind a route never sees or sets llmflow's own session
// cookie, a route without a domain is sandboxed (it shares llmflow's
// origin), and no workspace takes an address of llmflow itself.
func TestRoutesAreKeptApartFromThePanel(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", SessionCookie+"=stolen; Path=/")
		w.Header().Add("Set-Cookie", "cart=1; Path=/")
		io.WriteString(w, "backend cookies="+r.Header.Get("Cookie"))
	}))
	defer backend.Close()
	llmflow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "llmflow") })
	rr := New(routes{
		{Name: "shop", WorkspaceID: "w1", Host: "shop.example.com", Path: "/", Service: "web", Port: 80},
		{Name: "tool", WorkspaceID: "w1", Path: "/tool", Service: "web", Port: 80},
		{Name: "grab-ip", WorkspaceID: "w1", Host: "192.168.0.10", Path: "/", Service: "web", Port: 80},
		{Name: "grab-name", WorkspaceID: "w1", Host: "home.duckdns.org", Path: "/", Service: "web", Port: 80},
		{Name: "under", WorkspaceID: "w1", Host: "shop.home.duckdns.org", Path: "/", Service: "web", Port: 80},
	}, dialer{strings.TrimPrefix(backend.URL, "http://")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rr.SetTLS(TLSOptions{Private: fakePrivate{}})
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(llmflow)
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
	if csp := get("http://panel.example.com/tool/x").Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("a route on llmflow's own address: policy %q", csp)
	}
	for _, u := range []string{"http://192.168.0.10/", "http://home.duckdns.org/"} {
		if got := get(u).Body.String(); got != "llmflow" {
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
