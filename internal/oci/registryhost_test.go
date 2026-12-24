package oci

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefusedPullIsUnauthorized(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"basic without login": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
			w.WriteHeader(http.StatusUnauthorized)
		},
		"forbidden": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
	} {
		srv := httptest.NewServer(h)
		ref := Reference{Registry: strings.TrimPrefix(srv.URL, "http://"), Repository: "me/app", Tag: "1"}
		c, err := newClient(ref, Auth{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.manifest(context.Background())
		srv.Close()
		if !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s: %v is not ErrUnauthorized", name, err)
		}
	}
}

func TestRegistryHostMatching(t *testing.T) {
	for _, c := range []struct {
		server, image string
		want          bool
	}{
		// Docker Hub under all its names, and an empty server.
		{"", "nginx:1.27", true},
		{"docker.io", "nginx", true},
		{"index.docker.io", "me/app:1", true},
		{"registry-1.docker.io", "docker.io/me/app", true},
		{"https://index.docker.io/v1/", "index.docker.io/me/app", true},
		{"DOCKER.IO", "me/app", true},
		{"docker.io", "ghcr.io/me/app", false},
		// Other registries, with schemes, paths and ports.
		{"ghcr.io", "ghcr.io/me/app:1", true},
		{"https://ghcr.io/", "ghcr.io/me/app", true},
		{"ghcr.io/me", "ghcr.io/me/app", true},
		{"ghcr.io", "nginx", false},
		{"ghcr.io", "quay.io/me/app", false},
		{"registry.example.com:443", "registry.example.com/team/app", true},
		{"localhost:5000", "localhost:5000/app", true},
		{"localhost", "localhost:5000/app", false},
		{"localhost:5000", "localhost:5001/app", false},
		{"Registry.Example.com", "registry.example.com/app", true},
		// A name that does not parse matches nothing.
		{"ghcr.io", "ghcr.io/Me/App", false},
	} {
		if got := SameRegistry(c.server, c.image); got != c.want {
			t.Errorf("SameRegistry(%q, %q) = %v, want %v", c.server, c.image, got, c.want)
		}
	}
	if h := RegistryHost("python:3.13"); h != dockerHub {
		t.Fatalf("docker hub host: %q", h)
	}
}
