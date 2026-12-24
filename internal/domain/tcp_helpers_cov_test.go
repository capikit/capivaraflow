package domain

import (
	"strings"
	"testing"
)

// A published port names one container and its port, and nothing a domain
// has.
func TestTCPRouteRules(t *testing.T) {
	ok := Route{WorkspaceID: "ws", Name: "db", Protocol: ProtocolTCP, ListenPort: 30432, Service: "db", Port: 5432}
	cases := map[string]func(r *Route){
		"publish: a port goes from 1": func(r *Route) { r.ListenPort = 0 },
		"a port goes from 1 to 65535": func(r *Route) { r.Port = 0 },
		"leads to one container":      func(r *Route) { r.App = "app-1" },
		"to one container":            func(r *Route) { r.Service = "" },
		"port leads to one":           func(r *Route) { r.StripPath = true },
		"use http":                    func(r *Route) { r.Protocol = "udp" },
	}
	for want, change := range cases {
		r := ok
		change(&r)
		if err := r.Normalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	r := ok
	r.Path, r.TLS = "/", "auto"
	if err := r.Normalize(); err != nil || r.Path != "" || r.TLS != "" || !r.TCP() {
		t.Fatalf("valid tcp route: %v %+v", err, r)
	}
}

// Each helper volume needs a source and an absolute target, and follows
// the same host-folder rule as the main container.
func TestHelperVolumeRules(t *testing.T) {
	if _, err := normalizeHelpers("ws", "", []Helper{{Name: "h", Image: "img:1", Volumes: []ServiceVolume{{Source: "data", Target: "rel"}}}}); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("relative target: %v", err)
	}
	if _, err := normalizeHelpers("ws", "", []Helper{{Name: "h", Image: "img:1", Volumes: []ServiceVolume{{Source: "/etc", Target: "/x"}}}}); err == nil {
		t.Fatal("a host folder was taken in a workspace")
	}
	got, err := normalizeHelpers("ws", "", []Helper{{Name: "h", Image: "img:1", Env: map[string]string{}, Volumes: []ServiceVolume{}}})
	if err != nil || got[0].Env != nil || got[0].Volumes != nil {
		t.Fatalf("empty parts: %v %+v", err, got)
	}
}
