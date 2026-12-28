package routing

import (
	"net/url"
	"testing"

	"github.com/caddyserver/certmagic"

	"capivaraflow/internal/domain"
)

// An app is told to people by the address they can really open: its domain,
// over what the server answers there, and nothing while it answers nowhere.
func TestAppURL(t *testing.T) {
	acme := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Storage: &certmagic.FileStorage{Path: t.TempDir()}, Log: quietLog()})
	own := selfSigned(t, "shop.example.com", "example.com")
	lan := &url.URL{Scheme: "http", Host: "192.0.2.7:7731"}
	proxy := &url.URL{Scheme: "https", Host: "flows.example.com"}
	at := func(host, path, tls string) domain.Route {
		return domain.Route{Name: host + path, Host: host, Path: path, App: "shop", AppID: "shop", TLS: tls}
	}
	whole := at("shop.example.com", "/", domain.TLSAuto)
	for name, c := range map[string]struct {
		routes  routes
		tls     TLSOptions
		own     *url.URL
		proxied bool
		want    string
	}{
		"no domain":                        {routes{at("*.example.com", "/", "")}, TLSOptions{}, lan, false, ""},
		"with a certificate":               {routes{whole}, TLSOptions{HTTPS: true, HTTPSPort: "443", HTTPPort: "80", Manual: own}, lan, false, "https://shop.example.com"},
		"HTTPS on another port":            {routes{whole}, TLSOptions{HTTPS: true, HTTPSPort: "8443", Manual: own}, lan, false, "https://shop.example.com:8443"},
		"the certificate is still to come": {routes{whole}, TLSOptions{HTTPS: true, HTTPSPort: "443", HTTPPort: "80", ACME: acme}, lan, false, ""},
		"another domain answers already": {routes{whole, at("example.com", "/shop", domain.TLSOff)},
			TLSOptions{HTTPS: true, HTTPSPort: "443", HTTPPort: "80", ACME: acme}, lan, false, "http://example.com/shop"},
		"plain HTTP":                       {routes{at("shop.example.com", "/", domain.TLSOff)}, TLSOptions{HTTPPort: "80"}, lan, false, "http://shop.example.com"},
		"HTTP is off and no certificate":   {routes{at("shop.example.com", "/", domain.TLSOff)}, TLSOptions{HTTPS: true, HTTPSPort: "443"}, lan, false, ""},
		"only the server's own port":       {routes{whole}, TLSOptions{}, lan, false, "http://shop.example.com:7731"},
		"behind a proxy that does HTTPS":   {routes{whole}, TLSOptions{HTTPPort: "8080"}, proxy, true, "https://shop.example.com"},
		"a whole domain before a path":     {routes{at("a.example.com", "/shop", ""), whole}, TLSOptions{}, lan, false, "http://shop.example.com:7731"},
		"a name of this machine goes last": {routes{at("shop.localhost", "/", ""), at("example.com", "/shop", "")}, TLSOptions{}, lan, false, "http://example.com:7731/shop"},
	} {
		r := New(c.routes, NoServices{}, quietLog())
		r.SetTLS(c.tls)
		if err := r.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := r.AppURL("shop", c.own, c.proxied); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if got := r.AppURL("other", c.own, c.proxied); got != "" {
			t.Errorf("%s: an app no domain leads to is at %q", name, got)
		}
	}
	var none *Router
	if none.AppURL("shop", lan, false) != "" {
		t.Error("a server without routes has no address for an app")
	}
}

// Under the name of a domain the app is at the path that leads to it.
func TestAppPath(t *testing.T) {
	r := New(routes{
		{Name: "shop", Host: "example.com", Path: "/shop", App: "shop", AppID: "shop"},
		{Name: "any", Host: "*.example.org", Path: "/", App: "shop", AppID: "shop"},
	}, NoServices{}, quietLog())
	r.SetTLS(TLSOptions{UIHost: "flows.example.com"})
	r.SetHTTP("80")
	if err := r.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"example.com:8080": "/shop", "Example.com.": "/shop", "a.example.org": "/",
		"flows.example.com": "", "192.0.2.7:7731": "", "example.net": "",
	} {
		if got, ok := r.AppPath(host, "shop"); got != want || ok != (want != "") {
			t.Errorf("at %s the app is under %q (%v), want %q", host, got, ok, want)
		}
	}
	if _, ok := r.AppPath("example.com", "other"); ok {
		t.Error("another app is not at that domain")
	}
}
