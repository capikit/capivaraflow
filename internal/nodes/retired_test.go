package nodes

import "testing"

func TestUnknownType(t *testing.T) {
	for _, typ := range []string{"media.speech", "media.image", "media.align", "media.video", "media.animate"} {
		if !Retired(typ) || UnknownType(typ).Error() != "step type "+typ+" is no longer part of capivaraflow; replace or remove this step" {
			t.Fatalf("%s: %v", typ, UnknownType(typ))
		}
	}
	if Retired("http.request") || UnknownType("no.such").Error() != `unknown node type "no.such"` {
		t.Fatal(UnknownType("no.such"))
	}
}
