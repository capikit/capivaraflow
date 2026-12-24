package domain

import (
	"errors"
	"testing"
)

func fieldOf(t *testing.T, err error) string {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error, got %v", err)
	}
	return ve.Field
}

func TestServiceNormalizeRejectsCov(t *testing.T) {
	for name, tc := range map[string]struct {
		svc   Service
		field string
	}{
		"bad restart":           {Service{Name: "a", Image: "x", Restart: "sometimes"}, "restart"},
		"several that end":      {Service{Name: "a", Image: "x", Replicas: 3, Restart: "never"}, "restart"},
		"one that ends, asleep": {Service{Name: "a", Image: "x", Replicas: 1, Restart: "never", SleepAfterMin: 5}, "sleepAfterMin"},
		"unknown strategy":      {Service{Name: "a", Image: "x", Replicas: 1, Strategy: "canary"}, "strategy"},
		"too many":              {Service{Name: "a", Image: "x", Replicas: 51}, "copies"},
		"port out of range":     {Service{Name: "a", Image: "x", Ports: []ServicePort{{Port: 70000, Target: 80}}}, "ports"},
		"no target":             {Service{Name: "a", Image: "x", Ports: []ServicePort{{Port: 8080}}}, "ports"},
	} {
		if got := fieldOf(t, tc.svc.Normalize()); got != tc.field {
			t.Errorf("%s: field %q, want %q", name, got, tc.field)
		}
	}
	one := Service{Name: "a", Image: "x", Replicas: 1, Restart: "on-failure"}
	if err := one.Normalize(); err != nil {
		t.Fatalf("one copy that restarts on failure: %v", err)
	}
}

func TestRouteNormalizeRejectsCov(t *testing.T) {
	for name, tc := range map[string]struct {
		rt    Route
		field string
	}{
		"http with listen port": {Route{Name: "a", Host: "shop.example.com", Service: "web", Port: 80, ListenPort: 8080}, "listenPort"},
		"path with query":       {Route{Name: "a", Host: "shop.example.com", Path: "/a?b", Service: "web", Port: 80}, "path"},
		"path without slash":    {Route{Name: "a", Host: "shop.example.com", Path: "api", Service: "web", Port: 80}, "path"},
		"service and app":       {Route{Name: "a", Host: "shop.example.com", Service: "web", App: "crm", Port: 80}, "service"},
		"no target":             {Route{Name: "a", Host: "shop.example.com"}, "service"},
		"bad port":              {Route{Name: "a", Host: "shop.example.com", Service: "web", Port: 0}, "port"},
		"port too high":         {Route{Name: "a", Host: "shop.example.com", Service: "web", Port: 65536}, "port"},
	} {
		if got := fieldOf(t, tc.rt.Normalize()); got != tc.field {
			t.Errorf("%s: field %q, want %q", name, got, tc.field)
		}
	}
	ok := Route{Name: "a", Host: "shop.example.com", Path: "/api/", Service: "web", Port: 8080}
	if err := ok.Normalize(); err != nil || ok.Path != "/api" || ok.TLS != TLSAuto {
		t.Fatalf("valid route: %v %+v", err, ok)
	}
}

func TestConfigFileFromKeyNeedsOneSourceCov(t *testing.T) {
	for name, f := range map[string]ConfigFile{
		"secret and config": {Path: "/a", Secret: "s", Config: "c", Key: "k"},
		"no key":            {Path: "/a", Config: "c"},
		"key only":          {Path: "/a", Key: "k"},
	} {
		s := Service{Name: "a", Image: "x", Files: []ConfigFile{f}}
		if got := fieldOf(t, s.Normalize()); got != "files" {
			t.Errorf("%s: field %q", name, got)
		}
	}
	s := Service{Name: "a", Image: "x", Files: []ConfigFile{{Path: "app.conf", Config: "c", Key: "k"}}}
	if err := s.Normalize(); err != nil || s.Files[0].Path != SecretsDir+"/app.conf" {
		t.Fatalf("a file from a config key: %v %+v", err, s.Files)
	}
}
