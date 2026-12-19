package store

import (
	"context"
	"testing"
	"unicode/utf8"

	"capivaraflow/internal/domain"
)

// A path or User-Agent with bytes that are not UTF-8 is stored cleaned:
// Postgres and MySQL would reject it, and with it the whole batch.
func TestRouteAccessInvalidUTF8(t *testing.T) {
	for _, in := range []string{"/a\xffb", "\xc3", "ok\xe2\x82", "\xff\xfe\xfd"} {
		if out := cut(in, 512); !utf8.ValidString(out) {
			t.Errorf("cut(%q) = %q, not UTF-8", in, out)
		}
	}
	if out := cut("ab\xff", 3); !utf8.ValidString(out) || len(out) > 3 {
		t.Errorf("cut at the limit: %q", out)
	}
	st := newStore(t)
	ctx := context.Background()
	if err := st.SaveRouteAccess(ctx, []domain.RouteAccess{{WorkspaceID: "ws", Route: "web", Method: "GET", Host: "w",
		Path: "/x\xff", Agent: "bot\xc3", Status: 200, IP: "203.0.113.4"}}); err != nil {
		t.Fatal(err)
	}
	out, err := st.RouteAccess(ctx, "ws", domain.RouteAccessQuery{Route: "web"})
	if err != nil || len(out) != 1 {
		t.Fatalf("%v %v", out, err)
	}
	if !utf8.ValidString(out[0].Path) || !utf8.ValidString(out[0].Agent) {
		t.Fatalf("stored %q %q", out[0].Path, out[0].Agent)
	}
}
