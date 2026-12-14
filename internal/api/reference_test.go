package api

import (
	"strings"
	"testing"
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
