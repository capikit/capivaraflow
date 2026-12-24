package domain

import (
	"strings"
	"testing"
)

func TestRouteHostsAndSplit(t *testing.T) {
	ok := func(r Route) Route {
		t.Helper()
		if err := r.Normalize(); err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
		return r
	}
	bad := func(r Route, want string) {
		t.Helper()
		if err := r.Normalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%+v: %v, want %q", r, err, want)
		}
	}
	r := ok(Route{Name: "all", Host: "*.Example.com", Service: "web", Port: 80})
	if !r.Wildcard() || r.Host != "*.example.com" || r.TLS != TLSAuto {
		t.Fatalf("%+v", r)
	}
	if !r.HostMatches("a.example.com") || r.HostMatches("example.com") || r.HostMatches("a.b.example.com") || r.HostMatches(".example.com") {
		t.Fatal("wildcard matches one level")
	}
	if l := ok(Route{Name: "l", Host: "api.localhost", Service: "web", Port: 80}); !l.Local() || l.TLS != TLSOff {
		t.Fatalf("local: %+v", l)
	}
	bad(Route{Name: "x", Host: "*.localhost", Service: "web", Port: 80}, "name each local address")
	bad(Route{Name: "x", Host: "a.*.example.com", Service: "web", Port: 80}, "domain name")
	bad(Route{Name: "x", Host: "*", Service: "web", Port: 80}, "domain name")

	s := ok(Route{Name: "s", Host: "s.example.com", Split: []RouteBackend{{Service: " a ", Port: 80, Weight: 9}, {Service: "b", Weight: 1}}})
	if s.Split[0].Service != "a" || len(s.Backends()) != 2 {
		t.Fatalf("%+v", s)
	}
	if b := (Route{Service: "web", Port: 80}).Backends(); len(b) != 1 || b[0].Weight != 1 {
		t.Fatalf("%+v", b)
	}
	if (Route{App: "x"}).Backends() != nil {
		t.Fatal("an app route has no services")
	}
	two := func(a, b RouteBackend) []RouteBackend { return []RouteBackend{a, b} }
	bad(Route{Name: "s", Host: "s.example.com", Split: []RouteBackend{{Service: "a", Weight: 1}}}, "two containers")
	bad(Route{Name: "s", Host: "s.example.com", Split: two(RouteBackend{Service: "a", Weight: 0}, RouteBackend{Service: "b"})}, "above 0")
	bad(Route{Name: "s", Host: "s.example.com", Split: two(RouteBackend{Service: "a", Weight: 1}, RouteBackend{Service: "a", Weight: 1})}, "twice")
	bad(Route{Name: "s", Host: "s.example.com", Split: two(RouteBackend{Weight: 1}, RouteBackend{Service: "b", Weight: 1})}, "names its container")
	bad(Route{Name: "s", Host: "s.example.com", Split: two(RouteBackend{Service: "a", Weight: -1}, RouteBackend{Service: "b", Weight: 1})}, "part of the traffic")
	bad(Route{Name: "s", Host: "s.example.com", Split: two(RouteBackend{Service: "a", Port: 70000, Weight: 1}, RouteBackend{Service: "b", Weight: 1})}, "port")
	bad(Route{Name: "s", Host: "s.example.com", Service: "c", Port: 80, Split: two(RouteBackend{Service: "a", Weight: 1}, RouteBackend{Service: "b", Weight: 1})}, "shares its traffic")
	bad(Route{Name: "s", Host: "s.example.com", Panel: true, Split: two(RouteBackend{Service: "a", Weight: 1}, RouteBackend{Service: "b", Weight: 1})}, "choose one")
	many := make([]RouteBackend, 11)
	for i := range many {
		many[i] = RouteBackend{Service: string(rune('a' + i)), Weight: 1}
	}
	bad(Route{Name: "s", Host: "s.example.com", Split: many}, "10 containers")
}
