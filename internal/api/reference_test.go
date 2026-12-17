package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestReferenceCoversRoutes(t *testing.T) {
	documented := map[string]bool{}
	for _, e := range reference {
		k := e.Method + " " + e.Path
		if documented[k] {
			t.Errorf("documented twice: %s", k)
		}
		documented[k] = true
	}
	routes := map[string]bool{}
	for _, k := range routesOf(New(Deps{}).Handler()) {
		routes[k] = true
		if !documented[k] {
			t.Errorf("route without an entry in reference.go: %s", k)
		}
	}
	for k := range documented {
		if !routes[k] {
			t.Errorf("reference.go documents a route that does not exist: %s", k)
		}
	}
}

func TestReferenceMarkdown(t *testing.T) {
	md := referenceMarkdown(reference)
	if !strings.Contains(md, "## Workflows") || !strings.Contains(md, "`/workspaces/{ws}/tables`") {
		t.Fatal("markdown should group routes and list paths")
	}
}

// TestReferenceCoversEntryPoints does the same for the routes outside
// /api/v1 (MCP, its sign-in, webhooks).
func TestReferenceCoversEntryPoints(t *testing.T) {
	documented := map[string]bool{}
	for _, e := range entryPoints {
		documented[e.Path] = true
	}
	seen := map[string]bool{}
	_ = chi.Walk(New(Deps{}).Handler().(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/v1/") || route == "/api/v1" {
			return nil
		}
		seen[route] = true
		if !documented[route] {
			t.Errorf("route outside /api/v1 without an entry in entryPoints: %s %s", method, route)
		}
		return nil
	})
	for p := range documented {
		if !seen[p] {
			t.Errorf("entryPoints documents a route that does not exist: %s", p)
		}
	}
}
