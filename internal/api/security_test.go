package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// X-Forwarded-For counts only from a trusted proxy.
func TestRealIP(t *testing.T) {
	s := &Server{trusted: parseProxies([]string{"10.0.0.0/8", "bad"}, nil)}
	seen := ""
	h := s.realIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = clientIP(r) }))
	for _, c := range []struct{ peer, xff, want string }{
		{"203.0.113.9:1234", "1.2.3.4", "203.0.113.9"}, // a stranger's header is ignored
		{"127.0.0.1:1234", "1.2.3.4", "127.0.0.1"},     // loopback is not a proxy unless listed
		{"[::1]:1234", "1.2.3.4", "::1"},
		{"10.1.1.1:1234", "6.6.6.6, 1.2.3.4", "1.2.3.4"},  // what the client claimed comes first and is not believed
		{"10.1.1.1:1234", "1.2.3.4, 10.2.2.2", "1.2.3.4"}, // a chain of trusted proxies
		{"127.0.0.1:1234", "not-an-ip", "127.0.0.1"},
		{"127.0.0.1:1234", "", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		if seen != c.want {
			t.Errorf("peer %s, header %q: got %s, want %s", c.peer, c.xff, seen, c.want)
		}
	}
}

// Loopback is trusted as a proxy only when trusted_proxies lists it: a
// workflow or any program on the server could otherwise forge the address.
func TestTrustedPeer(t *testing.T) {
	plain := &Server{trusted: parseProxies([]string{"203.0.113.0/24"}, nil)}
	for _, ip := range []string{"127.0.0.1", "127.9.9.9", "::1", "::ffff:127.0.0.1", "10.0.0.1"} {
		if plain.trustedPeer(net.ParseIP(ip)) {
			t.Errorf("%s trusted without being listed", ip)
		}
	}
	if !plain.trustedPeer(net.ParseIP("203.0.113.7")) || plain.trustedPeer(nil) {
		t.Error("listed range")
	}
	local := &Server{trusted: parseProxies([]string{"127.0.0.1", "::1"}, nil)}
	for _, ip := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1"} {
		if !local.trustedPeer(net.ParseIP(ip)) {
			t.Errorf("%s listed but not trusted", ip)
		}
	}
	if local.trustedPeer(net.ParseIP("127.0.0.2")) {
		t.Error("only the listed address")
	}
	seen := ""
	h := local.realIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = clientIP(r) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr, seen = "127.0.0.1:1234", ""
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen != "1.2.3.4" {
		t.Fatalf("a listed local proxy: got %s", seen)
	}
}

func TestAPIAnswersCarryAPolicy(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/health", nil))
	if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers: %v", w.Header())
	}
}

// A stranger learns only that the server is up, and cannot tell a route
// that exists from one that does not.
func TestStrangersLearnLittle(t *testing.T) {
	h := ctlServer(t).api.Handler()
	ask := func(path, peer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := ask("/api/v1/health", "203.0.113.9:1234"); w.Code != 200 || strings.Contains(w.Body.String(), "version") || strings.Contains(w.Body.String(), "database") {
		t.Fatalf("health to a stranger: %d %s", w.Code, w.Body)
	}
	if w := ask("/api/v1/health", "127.0.0.1:1234"); !strings.Contains(w.Body.String(), "version") {
		t.Fatalf("health on the machine itself: %s", w.Body)
	}
	known, unknown := ask("/api/v1/reference", "203.0.113.9:1234"), ask("/api/v1/no-such-thing", "203.0.113.9:1234")
	if known.Code != 401 || unknown.Code != 401 || known.Body.String() != unknown.Body.String() {
		t.Fatalf("known: %d %s; unknown: %d %s", known.Code, known.Body, unknown.Code, unknown.Body)
	}
}
