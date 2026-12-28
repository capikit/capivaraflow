package routing

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/caddyserver/certmagic"

	"capivaraflow/internal/domain"
)

// selfSigned is capivaraflow's own certificate (tls.cert_file) in tests.
func selfSigned(t *testing.T, names ...string) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "capivaraflow manual"}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	c := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return c, nil }
}

var testRoutes = routes{
	{Name: "shop", Host: "shop.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSAuto},
	{Name: "plainauto", Host: "old.example.com", Path: "/", Service: "web", Port: 80}, // tls left out: auto
	{Name: "plain", Host: "plain.example.com", Path: "/", Service: "web", Port: 80, TLS: domain.TLSOff},
	{Name: "corp", Host: "intranet.corp.example", Path: "/", Service: "web", Port: 80, TLS: domain.TLSManual},
	{Name: "covered", Host: "a.covered.example", Path: "/", Service: "web", Port: 80, TLS: domain.TLSAuto},
	{Name: "landing", Host: "promo.example.com", Path: "/sale", App: "landing", AppID: "landing", TLS: domain.TLSAuto},
}

func publicRouter(t *testing.T, o TLSOptions) *Router {
	t.Helper()
	r := New(testRoutes, NoServices{}, quietLog())
	r.SetTLS(o)
	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAutoHostsAndPolicy(t *testing.T) {
	certs := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	publicRouter(t, TLSOptions{ACME: certs, UIHost: "flow.example.com", HTTPS: true, Manual: selfSigned(t, "*.covered.example")})
	for host, want := range map[string]bool{
		"shop.example.com":      true,
		"old.example.com":       true, // no tls field: auto
		"promo.example.com":     true,
		"flow.example.com":      true, // capivaraflow's own public host
		"plain.example.com":     false,
		"intranet.corp.example": false,
		"a.covered.example":     false, // capivaraflow's own certificate covers it
		"evil.example.com":      false,
	} {
		if got := certs.Allowed(host); got != want {
			t.Errorf("%s allowed=%v, want %v", host, got, want)
		}
	}
}

func TestGetCertificatePicksSource(t *testing.T) {
	manual := selfSigned(t, "*.covered.example", "intranet.corp.example")
	certs := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	r := publicRouter(t, TLSOptions{ACME: certs, Manual: manual, HTTPS: true})

	for _, host := range []string{"a.covered.example", "intranet.corp.example"} {
		c, err := r.GetCertificate(&tls.ClientHelloInfo{ServerName: host})
		if err != nil || c.Leaf.Subject.CommonName != "capivaraflow manual" {
			t.Errorf("%s should use capivaraflow's own certificate: %v", host, err)
		}
	}
	// Without a manual certificate an unknown name gets nothing.
	r2 := publicRouter(t, TLSOptions{ACME: certs, HTTPS: true})
	if _, err := r2.GetCertificate(&tls.ClientHelloInfo{ServerName: "evil.example.com"}); err == nil {
		t.Error("an unknown name must get no certificate")
	}
	if _, err := r2.GetCertificate(&tls.ClientHelloInfo{ServerName: "intranet.corp.example"}); err == nil {
		t.Error("tls manual without capivaraflow's certificate has nothing to serve")
	}
}

func TestPublicHTTP(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "served "+r.Host+r.URL.Path) })
	certs := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	r := publicRouter(t, TLSOptions{ACME: certs, UIHost: "flow.example.com", HTTPS: true, HTTPSPort: "443"})
	h := r.PublicHTTP(next)
	for _, c := range []struct {
		method, url string
		code        int
		loc, body   string
	}{
		{"GET", "http://shop.example.com/cart?x=1", 308, "https://shop.example.com/cart?x=1", ""},
		{"POST", "http://old.example.com/form", 308, "https://old.example.com/form", ""},
		{"GET", "http://flow.example.com/", 308, "https://flow.example.com/", ""},
		{"GET", "http://plain.example.com/a", 200, "", "served plain.example.com/a"},
		// tls manual without capivaraflow's certificate: no redirect into a TLS error.
		{"GET", "http://intranet.corp.example/", 200, "", "served intranet.corp.example/"},
		{"GET", "http://evil.example.com/", 404, "", ""},
		{"GET", "http://promo.example.com/login", 404, "", ""}, // capivaraflow's pages stay off route domains
		{"GET", "http://anything.example.com/promo", 404, "", ""},
		// HTTP-01: a token nobody is waiting for is a request like any other.
		{"GET", "http://evil.example.com/.well-known/acme-challenge/tok", 404, "", ""},
		{"GET", "http://shop.example.com/.well-known/acme-challenge/tok", 308, "https://shop.example.com/.well-known/acme-challenge/tok", ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.url, nil))
		if w.Code != c.code || w.Header().Get("Location") != c.loc || (c.body != "" && w.Body.String() != c.body) {
			t.Errorf("%s %s: %d %q %q", c.method, c.url, w.Code, w.Header().Get("Location"), w.Body.String())
		}
	}

	// Another HTTPS port is kept in the redirect.
	r.SetTLS(TLSOptions{ACME: certs, HTTPS: true, HTTPSPort: "8443"})
	w := httptest.NewRecorder()
	r.PublicHTTP(next).ServeHTTP(w, httptest.NewRequest("GET", "http://shop.example.com:8080/x", nil))
	if w.Header().Get("Location") != "https://shop.example.com:8443/x" {
		t.Errorf("redirect with port: %q", w.Header().Get("Location"))
	}
	// Without a public HTTPS listener nothing is redirected.
	r.SetTLS(TLSOptions{ACME: certs})
	w = httptest.NewRecorder()
	r.PublicHTTP(next).ServeHTTP(w, httptest.NewRequest("GET", "http://shop.example.com/x", nil))
	if w.Code != 200 {
		t.Errorf("no https listener: %d", w.Code)
	}
}

func TestPublicHTTPS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	r := publicRouter(t, TLSOptions{UIHost: "flow.example.com", HTTPS: true})
	h := r.PublicHTTPS(next)
	for url, code := range map[string]int{
		"https://shop.example.com/anything":        200,
		"https://flow.example.com/login":           200,
		"https://flow.example.com/promo":           200, // path routes live beside capivaraflow
		"https://promo.example.com/sale":           200,
		"https://promo.example.com/sale/_app/x.js": 200, // what the app's page asks for is under its path
		"https://promo.example.com/apps/landing":   404,
		"https://promo.example.com/_app/x.js":      404,
		"https://promo.example.com/login":          404,
		"https://evil.example.com/":                404,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != code {
			t.Errorf("%s: %d, want %d", url, w.Code, code)
		}
	}
}

func TestTLSStatus(t *testing.T) {
	certs := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	r := publicRouter(t, TLSOptions{ACME: certs, Manual: selfSigned(t, "*.covered.example"), HTTPS: true})
	state := func(name string) *domain.CertStatus {
		for _, rt := range testRoutes {
			if rt.Name == name {
				return r.TLSStatus(rt)
			}
		}
		t.Fatalf("no route %s", name)
		return nil
	}
	for name, want := range map[string]string{
		"shop": "pending", "plain": "off", "covered": "manual", "corp": "error",
	} {
		if got := state(name); got == nil || got.State != want {
			t.Errorf("%s: %+v, want %s", name, got, want)
		}
	}
	r.SetTLS(TLSOptions{})
	if st := state("shop"); st.State != "disabled" {
		t.Errorf("without ACME: %+v", st)
	}
}

func TestRouteTLSNormalize(t *testing.T) {
	r := domain.Route{Name: "a", Host: "a.example.com", Service: "web", Port: 80}
	if err := r.Normalize(); err != nil || r.TLS != domain.TLSAuto {
		t.Fatalf("default with a host: %q %v", r.TLS, err)
	}
	r = domain.Route{Name: "a", Host: "a.example.com", Service: "web", Port: 80, TLS: " OFF "}
	if err := r.Normalize(); err != nil || r.TLS != domain.TLSOff {
		t.Fatalf("off: %q %v", r.TLS, err)
	}
	r = domain.Route{Name: "a", Path: "/x", Service: "web", Port: 80, TLS: "auto"}
	if err := r.Normalize(); err == nil {
		t.Fatal("a route without a host was accepted")
	}
	r = domain.Route{Name: "a", Host: "a.example.com", Service: "web", Port: 80, TLS: "letsencrypt"}
	if err := r.Normalize(); err == nil {
		t.Fatal("an unknown tls mode should fail")
	}
}

type fakePrivate struct{ cert *tls.Certificate }

func (fakePrivate) Domain() string { return "home.duckdns.org" }
func (fakePrivate) Covers(h string) bool {
	return h == "home.duckdns.org" || h == "shop.home.duckdns.org"
}
func (fakePrivate) Ready() bool { return true }
func (f fakePrivate) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return f.cert, nil
}
func (fakePrivate) CertStatus() domain.CertStatus { return domain.CertStatus{State: "issued"} }

// The DNS certificate serves its name and the names right under it, and its
// name is one capivaraflow's own pages answer at; other names are untouched.
func TestPrivateCertificate(t *testing.T) {
	want := &tls.Certificate{}
	r := &Router{}
	r.SetTLS(TLSOptions{Private: fakePrivate{cert: want}, HTTPS: true})
	r.routes = []domain.Route{{Host: "shop.home.duckdns.org"}, {Host: "other.example.com"}}
	for _, h := range []string{"home.duckdns.org", "shop.home.duckdns.org"} {
		if got, err := r.GetCertificate(&tls.ClientHelloInfo{ServerName: h}); err != nil || got != want {
			t.Fatalf("%s: %v", h, err)
		}
	}
	if _, err := r.GetCertificate(&tls.ClientHelloInfo{ServerName: "other.example.com"}); err == nil {
		t.Fatal("a name outside the DNS certificate got one")
	}
	if got := r.autoHosts(); len(got) != 1 || got[0] != "other.example.com" {
		t.Fatalf("names asked from the CA over HTTP: %v", got)
	}
	if !r.publicAllowed(httptest.NewRequest("GET", "https://home.duckdns.org/settings", nil)) {
		t.Fatal("capivaraflow's pages are not served at the DNS name")
	}
	if st := r.TLSStatus(domain.Route{Host: "shop.home.duckdns.org"}); st == nil || st.State != "issued" {
		t.Fatalf("route status: %+v", st)
	}
	rec := httptest.NewRecorder()
	r.PublicHTTP(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest("GET", "http://home.duckdns.org/x", nil))
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "https://home.duckdns.org/x" {
		t.Fatalf("redirect: %d %s", rec.Code, rec.Header().Get("Location"))
	}
}
