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

// byName dials a different backend per service name.
type byName map[string]string

func (d byName) DialService(ctx context.Context, _, name string, _ int) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", d[name])
}

func answer(text string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, text+" "+r.Host)
	}))
}

// A route for the name itself wins over a wildcard; a wildcard covers one
// level under its domain, not the domain itself.
func TestWildcardRoutes(t *testing.T) {
	any, shop := answer("any"), answer("shop")
	defer any.Close()
	defer shop.Close()
	addr := func(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "http://") }
	rr := New(routes{
		{Name: "all", Host: "*.example.com", Path: "/", Service: "any", Port: 80},
		{Name: "shop", Host: "shop.example.com", Path: "/", Service: "shop", Port: 80},
		{Name: "local", Host: "api.localhost", Path: "/", Service: "any", Port: 80, TLS: domain.TLSOff},
	}, byName{"any": addr(any), "shop": addr(shop)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "capivaraflow") }))
	for host, want := range map[string]string{
		"shop.example.com":   "shop shop.example.com",
		"blog.example.com":   "any blog.example.com",
		"BLOG.example.com.":  "any BLOG.example.com.",
		"example.com":        "capivaraflow",
		"a.b.example.com":    "capivaraflow",
		"api.localhost:7731": "any api.localhost:7731",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/", nil))
		if got := w.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", host, got, want)
		}
	}
	// Neither a wildcard nor .localhost asks the authority for a certificate.
	rr.mu.RLock()
	hosts := rr.autoHosts()
	rr.mu.RUnlock()
	if strings.Join(hosts, ",") != "shop.example.com" {
		t.Fatalf("auto hosts: %v", hosts)
	}
	// Without a certificate covering it, a wildcard answers on plain HTTP.
	rr.mu.RLock()
	mode, known := rr.hostMode("blog.example.com")
	rr.mu.RUnlock()
	if !known || mode != domain.TLSOff {
		t.Fatalf("wildcard mode: %s %v", mode, known)
	}
	if st := rr.TLSStatus(domain.Route{Host: "*.example.com"}); st.State != "error" || !strings.Contains(st.Error, "Settings > Server > Domain and HTTPS (capi admin https)") {
		t.Fatalf("wildcard status: %+v", st)
	}
	req := httptest.NewRequest("GET", "http://blog.example.com/", nil)
	if !rr.publicAllowed(req) {
		t.Fatal("a name under the wildcard is served on the public listeners")
	}
}

// A split sends each service its share of the requests.
func TestSplitRoutes(t *testing.T) {
	a, b := answer("a"), answer("b")
	defer a.Close()
	defer b.Close()
	addr := func(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "http://") }
	rr := New(routes{{Name: "web", Host: "web.example.com", Path: "/",
		Split: []domain.RouteBackend{{Service: "a", Port: 80, Weight: 90}, {Service: "b", Port: 80, Weight: 10}}}},
		byName{"a": addr(a), "b": addr(b)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.NotFoundHandler())
	got := map[string]int{}
	for range 400 {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://web.example.com/", nil))
		got[strings.Fields(w.Body.String())[0]]++
	}
	if got["a"] < 300 || got["b"] < 10 || got["a"]+got["b"] != 400 {
		t.Fatalf("split: %v", got)
	}
}

func TestPick(t *testing.T) {
	bs := []domain.RouteBackend{{Weight: 1}, {Weight: 0}, {Weight: 3}}
	for n, want := range map[int]int{0: 0, 1: 2, 3: 2, 4: 0} {
		if got := pick(bs, n); got != want {
			t.Errorf("pick %d: %d, want %d", n, got, want)
		}
	}
	if pick(bs[:1], 7) != 0 || pick([]domain.RouteBackend{{}, {}}, 3) != 0 {
		t.Fatal("one backend or no weight")
	}
}

// A dialer set later is the one requests go through.
func TestSetDialer(t *testing.T) {
	a := answer("later")
	defer a.Close()
	rr := New(routes{{Name: "web", Host: "web.example.com", Path: "/", Service: "x", Port: 80}}, NoServices{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	rr.SetDialer(byName{"x": strings.TrimPrefix(a.URL, "http://")})
	w := httptest.NewRecorder()
	rr.Wrap(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("GET", "http://web.example.com/", nil))
	if !strings.HasPrefix(w.Body.String(), "later") {
		t.Fatalf("got %q", w.Body.String())
	}
}
