package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"capivaraflow/internal/config"
	"capivaraflow/internal/routing"
)

// Routes answer on capivaraflow's own port only where it is the only way in,
// unless the setting says otherwise.
func TestRoutesOnOwnPort(t *testing.T) {
	for _, c := range []struct {
		mode, http, https string
		want              bool
	}{
		{"auto", "", "", true},
		{"auto", ":80", "", false},
		{"auto", "", ":443", false},
		{"", "", "", true},
		{"always", ":80", ":443", true},
		{"never", "", "", false},
	} {
		got := routesOnOwnPort(&config.Config{RoutesOwnPort: c.mode, HTTPAddr: c.http, HTTPSAddr: c.https})
		if got != c.want {
			t.Errorf("own_port %q with http %q https %q: %v, want %v", c.mode, c.http, c.https, got, c.want)
		}
	}
}

// The panel answers on the own port at the machine's own addresses whatever
// the routes do, even one that breaks; other names reach the routes only
// when they answer there.
func TestOwnPortAlwaysServesThePanel(t *testing.T) {
	panel := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "panel") })
	routed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "boom.example.com" {
			panic("a broken route")
		}
		io.WriteString(w, "route")
	})
	get := func(h http.Handler, host string) string {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	shared := ownPortHandler(panel, routed, true, routing.OwnHost)
	for host, want := range map[string]string{
		"127.0.0.1:7731":   "panel",
		"localhost:7731":   "panel",
		"[::1]:7731":       "panel",
		"203.0.113.9":      "panel",
		"shop.example.com": "route",
	} {
		if got := get(shared, host); got != want {
			t.Errorf("shared port, %s: %q, want %q", host, got, want)
		}
	}
	alone := ownPortHandler(panel, routed, false, routing.OwnHost)
	for _, host := range []string{"127.0.0.1:7731", "shop.example.com", "boom.example.com"} {
		if got := get(alone, host); got != "panel" {
			t.Errorf("the panel's own port, %s: %q", host, got)
		}
	}
}
