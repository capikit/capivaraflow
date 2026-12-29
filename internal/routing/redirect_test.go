package routing

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/caddyserver/certmagic"

	"capivaraflow/internal/domain"
)

// A domain may send its visitors to another one, for good and with what they
// asked for. The name has HTTPS as any other, and a firewall is asked first.
func TestADomainSendsItsVisitorsToAnother(t *testing.T) {
	list := routes{
		{Name: "example.com", Host: "example.com", Path: "/", Service: "site", Port: 80},
		{Name: "www.example.com", Host: "www.example.com", Path: "/", Redirect: "example.com"},
		{Name: "*.old.example", Host: "*.old.example", Path: "/", Redirect: "new.example"},
		{Name: "panel.example.net", Host: "go.example.net", Path: "/", Redirect: "flows.example.net"},
		{Name: "a.example", Host: "a.example", Path: "/", Redirect: "b.example"},
		{Name: "b.example", Host: "b.example", Path: "/", Redirect: "a.example"},
		{Name: "*.lost.example", Host: "*.lost.example", Path: "/", Redirect: "www.lost.example"},
	}
	certs := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	r := New(list, NoServices{}, quietLog())
	r.SetTLS(TLSOptions{ACME: certs, UIHost: "flows.example.net", HTTPS: true})
	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := r.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "panel") }))
	for from, to := range map[string]string{
		"http://www.example.com/":                       "//example.com/",
		"http://www.example.com/a%2Fb/%C3%A7?x=1&y=%20": "//example.com/a%2Fb/%C3%A7?x=1&y=%20",
		"http://www.example.com//other.example/x":       "//example.com//other.example/x",
		// The port stays only when this server also has the other name.
		"http://WWW.example.com:8443/x":    "//example.com:8443/x",
		"http://shop.old.example:8443/x":   "//new.example/x",
		"http://go.example.net:7731/login": "//flows.example.net:7731/login",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", from, strings.NewReader("order=1")))
		if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != to || w.Header().Get("Cache-Control") != "max-age=86400" {
			t.Errorf("%s: %d %q %q, want %q", from, w.Code, w.Header().Get("Location"), w.Header().Get("Cache-Control"), to)
		}
	}
	for host, asked := range map[string]bool{"www.example.com": true, "example.com": true, "shop.old.example": false} {
		if certs.Allowed(host) != asked {
			t.Errorf("a certificate for %s: %v, want %v", host, !asked, asked)
		}
	}
	for name, round := range map[string]bool{"www.example.com": false, "*.old.example": false, "a.example": true, "b.example": true, "*.lost.example": true} {
		for _, rt := range list {
			if rt.Name == name && r.Circles(rt) != round {
				t.Errorf("%s goes round: %v, want %v", name, !round, round)
			}
		}
	}
	r.UseGuard(&fakeGuard{refuse: func(string, string, string) bool { return true }})
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, httptest.NewRequest("GET", "http://www.example.com/", nil)); w.Code != http.StatusForbidden {
		t.Errorf("a visitor the firewall refuses: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// A domain that leads nowhere yet shows nothing, on any port: neither the
// panel nor what a wildcard leads to. The server's own names stay the panel's.
func TestADomainKeptForLaterShowsNothing(t *testing.T) {
	r := New(routes{
		{Name: "*.example.com", Host: "*.example.com", Path: "/", Panel: true, WorkspaceID: domain.SystemWorkspaceID},
		{Name: "later.example.com", Host: "later.example.com", Path: "/", Nowhere: true},
		{Name: "*.later.example", Host: "*.later.example", Path: "/", Nowhere: true},
		{Name: "flows.example.net", Host: "flows.example.net", Path: "/", Nowhere: true},
	}, NoServices{}, quietLog())
	r.SetTLS(TLSOptions{UIHost: "flows.example.net"})
	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := r.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "panel") }))
	for host, want := range map[string]int{
		"later.example.com": 404, "LATER.example.com.:7731": 404, "a.later.example": 404,
		"any.example.com": 200, "later.example": 200, "b.a.later.example": 200, "flows.example.net": 200, "localhost:7731": 200, "192.0.2.7": 200,
	} {
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/", nil)); w.Code != want {
			t.Errorf("%s: %d, want %d", host, w.Code, want)
		}
	}
	if r.publicAllowed(httptest.NewRequest("GET", "http://later.example.com/", nil)) {
		t.Error("the public ports answer at a name that leads nowhere")
	}
	// A link cannot name a wildcard: public_host stays the name in them.
	if own := r.PanelDomain(); own != "flows.example.net" {
		t.Errorf("links to the panel name %q", own)
	}
}

// What keeps a person in capivaraflow or in an app is between them and it: a
// program on the same domain neither reads nor sets it.
func TestCookiesOfCapivaraflowStayItsOwn(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range []string{SessionCookie + "=x", AppLinkCookie + "a1=x", " " + AppLinkCookie + "a2=x", "capi_apple=1"} {
			w.Header().Add("Set-Cookie", c+"; Path=/")
		}
		io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer backend.Close()
	r := New(routes{{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80}}, dialer{strings.TrimPrefix(backend.URL, "http://")}, quietLog())
	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://shop.example.com/", nil)
	req.Header.Set("Cookie", SessionCookie+"=s; cart=7; "+AppLinkCookie+"a1=k")
	w := httptest.NewRecorder()
	r.Wrap(http.NotFoundHandler()).ServeHTTP(w, req)
	if set := w.Header().Values("Set-Cookie"); w.Body.String() != "cart=7" || len(set) != 1 || !strings.HasPrefix(set[0], "capi_apple=") {
		t.Errorf("read %q, set %q", w.Body, set)
	}
}
