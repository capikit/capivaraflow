package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// A page of another site cannot sign a visitor in to someone else's account
// (login CSRF): sign-in and setup read only JSON bodies, and a form post
// (text/plain, urlencoded) or a body without a type is refused.
func TestLoginReadsOnlyJSON(t *testing.T) {
	f := ctlServer(t)
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "mallory@example.com", Name: "Mallory", PasswordHash: hash}
	if err := f.st.CreateUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	h := f.api.Handler()
	body := `{"email":"mallory@example.com","password":"correct horse battery"}`
	post := func(path, ctype string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, ct := range []string{"text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
		for _, path := range []string{"/api/v1/auth/login", "/api/v1/setup"} {
			w := post(path, ct)
			if w.Code != http.StatusUnsupportedMediaType || len(w.Result().Cookies()) != 0 {
				t.Errorf("%s with %q: %d %s %v", path, ct, w.Code, w.Body, w.Result().Cookies())
			}
		}
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		if w := post("/api/v1/auth/login", ct); w.Code != http.StatusOK || len(w.Result().Cookies()) == 0 {
			t.Errorf("login with %q: %d %s", ct, w.Code, w.Body)
		}
	}
}

// Strict-Transport-Security goes only on HTTPS: TLS here, a trusted proxy
// saying X-Forwarded-Proto: https, or secure_cookies on; never on plain
// HTTP, and a stranger's X-Forwarded-Proto is not believed.
func TestHSTSOnlyOnHTTPS(t *testing.T) {
	s := &Server{trusted: parseProxies([]string{"10.0.0.0/8"}, nil)}
	h := s.transportSecurity(s.realIP(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	for _, c := range []struct {
		name, peer, proto string
		tls, secure, want bool
	}{
		{"plain HTTP", "203.0.113.9:1", "", false, false, false},
		{"TLS here", "203.0.113.9:1", "", true, false, true},
		{"a trusted proxy on HTTPS", "10.1.1.1:1", "https", false, false, true},
		{"a trusted proxy on HTTP", "10.1.1.1:1", "http", false, false, false},
		{"a stranger's header", "203.0.113.9:1", "https", false, false, false},
		{"secure_cookies on", "203.0.113.9:1", "", false, true, true},
	} {
		s.SecureCookies = c.secure
		r := httptest.NewRequest("GET", "/api/v1/health", nil)
		r.RemoteAddr = c.peer
		r.Header.Set("X-Forwarded-For", "198.51.100.7")
		if c.proto != "" {
			r.Header.Set("X-Forwarded-Proto", c.proto)
		}
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Strict-Transport-Security"); (got == "max-age=31536000") != c.want || (got != "" && !c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

// With secure_cookies left unset, requests for public_host (served over
// HTTPS) get Secure cookies and HSTS; the same server reached by another
// address over plain HTTP keeps working without them.
func TestPublicHostIsTreatedAsHTTPS(t *testing.T) {
	f := ctlServer(t)
	f.api.PanelHost, f.api.SecurePanel = func() string { return "flow.example.com" }, true
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.CreateUser(t.Context(), &domain.User{Email: "p@example.com", Name: "P", PasswordHash: hash}); err != nil {
		t.Fatal(err)
	}
	h := f.api.Handler()
	for _, c := range []struct {
		host   string
		secure bool
	}{{"flow.example.com", true}, {"Flow.Example.com:443", true}, {"192.168.1.10:7731", false}} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"p@example.com","password":"correct horse battery"}`))
		r.Host = c.host
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cs := w.Result().Cookies()
		if w.Code != http.StatusOK || len(cs) == 0 {
			t.Fatalf("%s: %d %s", c.host, w.Code, w.Body)
		}
		if cs[0].Secure != c.secure || (w.Header().Get("Strict-Transport-Security") != "") != c.secure {
			t.Errorf("%s: Secure %v, HSTS %q; want %v", c.host, cs[0].Secure, w.Header().Get("Strict-Transport-Security"), c.secure)
		}
	}
}
