package routing

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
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
	// On a path of a domain, all of the app is under that path: what it asks of
	// the server too, since the rest of the domain is somebody else's.
	for path, want := range map[string]string{
		"/promo/api/v1/apps/landing/data": "capivaraflow /api/v1/apps/landing/data", "/promo/_app/x.js": "capivaraflow /_app/x.js",
		"//promo/api/v1/media/m1": "capivaraflow /api/v1/media/m1", "/promo/api/v1/auth/login": "capivaraflow /api/v1/auth/login",
		"/promo/api/v1/workspaces": "404", "/promo/api": "404", "/promo/x/../a": "404",
		"/promo/apps/landing": "page landing at /promo", "/promo/apps/landing/edit": "page landing at /promo",
		"/api/v1/apps/landing": "404", "/_app/x.js": "404", "/apps/landing": "404", "/": "404",
	} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://promo.example.com"+path, nil))
		got := w.Body.String()
		if w.Code == http.StatusNotFound {
			got = "404"
		}
		if got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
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

// An app at a path of a domain is whole under it: its page, its data, the files
// they need, signing in and the icon of a phone's home screen. The rest of the
// name belongs to others: nothing of capivaraflow answers there.
func TestAppAtAPathOfADomain(t *testing.T) {
	rr := New(routes{{Name: "promo", Host: "promo.example.com", Path: "/promo", App: "landing", AppID: "landing"}}, NoServices{}, quietLog())
	rr.AppPage = func(w http.ResponseWriter, r *http.Request, id, base string) {
		io.WriteString(w, "page "+r.URL.Path+" of "+id+" at "+base)
	}
	if err := rr.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base, _ := AppBase(r.Context())
		io.WriteString(w, "capivaraflow "+r.URL.Path+" under "+base)
	}))
	public := rr.PublicHTTP(h)
	server := func(p string) string { return "capivaraflow " + p + " under /promo" }
	for path, want := range map[string]string{
		"/promo": "page / of landing at /promo", "/promo/prices": "page /prices of landing at /promo", "/promo/icon-512.png": "page /icon-512.png of landing at /promo",
		"/promo/_app/start.js": server("/_app/start.js"), "/promo/api/v1/apps/landing": server("/api/v1/apps/landing"),
		"/promo/api/v1/apps/landing/manifest.webmanifest": server("/api/v1/apps/landing/manifest.webmanifest"),
		"/promo/api/v1/media/abc":                         server("/api/v1/media/abc"), "/promo/api/v1/auth/login": server("/api/v1/auth/login"),
		"/promo/api/v1/apps/other": "", "/promo/api/v1/auth/me": "", "/promo/api/v1/workspaces": "",
		"/": "", "/login": "", "/other": "", "/_app/start.js": "", "/icon-512.png": "", "/api/v1/apps/landing": "", "/api/v1/auth/login": "", "/apps/landing": "",
	} {
		for name, handler := range map[string]http.Handler{"own port": h, "public port": public} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "http://promo.example.com"+path, nil))
			if got := w.Body.String(); (want == "") != (w.Code == http.StatusNotFound) || (want != "" && got != want) {
				t.Errorf("%s on the %s: %d %q, want %q", path, name, w.Code, got, want)
			}
		}
	}
	if _, ok := AppBase(t.Context()); ok {
		t.Error("a request at capivaraflow's own address is under no path")
	}
}

// copies is an application with several copies: each connection goes to the
// next one, which does with it what it does.
type copies struct {
	mu    sync.Mutex
	do    []func(net.Conn)
	dials int
}

func (c *copies) DialService(context.Context, string, string, int) (net.Conn, error) {
	here, there := net.Pipe()
	c.mu.Lock()
	do := c.do[min(c.dials, len(c.do)-1)]
	c.dials++
	c.mu.Unlock()
	go do(there)
	return here, nil
}

// goesAway reads a request and ends without an answer; halfAnswers after its
// first bytes; answers does it well, and stays for more.
func goesAway(c net.Conn) {
	_, _ = http.ReadRequest(bufio.NewReader(c))
	c.Close()
}

func halfAnswers(c net.Conn) {
	_, _ = http.ReadRequest(bufio.NewReader(c))
	_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-")
	c.Close()
}

func answers(c net.Conn) {
	in := bufio.NewReader(c)
	for {
		req, err := http.ReadRequest(in)
		if err != nil {
			c.Close()
			return
		}
		_, _ = io.Copy(io.Discard, req.Body)
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}
}

// A copy that went away without a byte of an answer is not the last word when
// asking again changes nothing.
func TestAnotherCopyAnswers(t *testing.T) {
	for _, c := range []struct {
		name, method, body string
		do                 []func(net.Conn)
		code, dials        int
	}{
		{"asked again", "GET", "", []func(net.Conn){goesAway, answers}, 200, 2},
		{"not for ever", "GET", "", []func(net.Conn){goesAway}, 502, 3},
		{"what may change something is asked once", "POST", "", []func(net.Conn){goesAway, answers}, 502, 1},
		{"so is what carries something", "GET", "x", []func(net.Conn){goesAway, answers}, 502, 1},
		{"and what began to be answered", "GET", "", []func(net.Conn){halfAnswers, answers}, 502, 1},
	} {
		d := &copies{do: c.do}
		rr := New(routes{{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80}}, d, slog.New(slog.DiscardHandler))
		if err := rr.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		rr.Wrap(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(c.method, "http://shop.example.com/", strings.NewReader(c.body)))
		if w.Code != c.code || d.dials != c.dials {
			t.Errorf("%s: %d after %d connections, want %d after %d", c.name, w.Code, d.dials, c.code, c.dials)
		}
		// Whoever visits reads what is wrong and who can see why.
		if says := w.Body.String(); c.code == 502 && !strings.HasPrefix(says, "The program behind this address is not answering. Its owner can see why") {
			t.Errorf("%s: the page says %q", c.name, says)
		}
	}
}

// When a copy is about to stop, its idle connections close at once, a request
// under way gets to end on its own, and the next one makes a new connection.
func TestRenew(t *testing.T) {
	arrived, goOn := make(chan bool), make(chan bool)
	closed := make(chan string, 4)
	stays := func(name string, slow bool) func(net.Conn) {
		return func(c net.Conn) {
			in := bufio.NewReader(c)
			for {
				if _, err := http.ReadRequest(in); err != nil {
					closed <- name
					return
				}
				if slow {
					arrived <- true
					<-goOn
				}
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: "+strconv.Itoa(len(name))+"\r\n\r\n"+name)
			}
		}
	}
	d := &copies{do: []func(net.Conn){stays("idle", false), stays("slow", true), stays("new", false)}}
	rr := New(routes{{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80, WorkspaceID: "ws"}}, d, slog.New(slog.DiscardHandler))
	if err := rr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rr.Wrap(http.NotFoundHandler())
	ask := func() string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://shop.example.com/", nil))
		return w.Body.String()
	}
	if got := ask() + " " + ask(); got != "idle idle" || d.dials != 1 {
		t.Fatalf("a connection serves many requests: %q on %d", got, d.dials)
	}
	rr.Renew("ws")
	if got := <-closed; got != "idle" {
		t.Fatalf("closed %q", got)
	}
	slow := make(chan string)
	go func() { slow <- ask() }()
	<-arrived
	rr.Renew("another workspace")
	rr.Renew("ws")
	if got := ask(); got != "new" {
		t.Errorf("after it: %q", got)
	}
	goOn <- true
	if got := <-slow; got != "slow" {
		t.Errorf("the request under way: %q", got)
	}
	if got := <-closed; got != "slow" {
		t.Errorf("its connection closes with it: %q", got)
	}
}
