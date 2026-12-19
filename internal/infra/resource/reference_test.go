package resource

import (
	"strings"
	"testing"
)

// The reference names every kind, its verbs, its fields and its actions.
func TestReferenceListsTheCatalog(t *testing.T) {
	ref := Reference()
	for _, k := range Kinds() {
		if !strings.Contains(ref, "(kind: "+k.Name+")") {
			t.Fatalf("kind %s missing", k.Name)
		}
		for _, f := range k.Fields {
			if !strings.Contains(ref, "  "+f.Name+":") {
				t.Fatalf("field %s.%s missing", k.Name, f.Name)
			}
		}
		for _, a := range k.Actions {
			if !strings.Contains(ref, a.Name) {
				t.Fatalf("action %s.%s missing", k.Name, a.Name)
			}
		}
	}
	if !strings.Contains(ref, "(string, required)") || !strings.Contains(ref, "(always|on-failure|never)") {
		t.Fatal("field types")
	}
	if !strings.Contains(ref, "verbs: list, show, create, delete\n") {
		t.Fatal("a kind that cannot be edited")
	}
}
