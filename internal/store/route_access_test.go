package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

func TestRouteAccess(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	at := func(ago time.Duration) time.Time { return now.Add(-ago) }
	long := strings.Repeat("é", 400) // 800 bytes, cut at a rune
	list := []domain.RouteAccess{
		{WorkspaceID: "ws", Route: "web", At: at(3 * time.Hour), Method: "GET", Host: "w", Path: "/old", Status: 200, DurationMs: 10, Bytes: 100, IP: "203.0.113.4"},
		{WorkspaceID: "ws", Route: "web", At: at(time.Minute), Method: "GET", Host: "w", Path: "/api/x", Status: 503, DurationMs: 30, Bytes: 5, IP: "203.0.113.4", TLS: true},
		{WorkspaceID: "ws", Route: "web", At: at(2 * time.Minute), Method: "POST", Host: "w", Path: "/api/y", Status: 404, DurationMs: 20, Bytes: 7, IP: "203.0.113.5", Agent: long},
		{WorkspaceID: "ws", Route: "shop", At: at(time.Minute), Method: "GET", Host: "s", Path: "/", Status: 200, DurationMs: 4, Bytes: 1, IP: "203.0.113.6"},
		{WorkspaceID: "other", Route: "web", At: at(time.Minute), Method: "GET", Host: "o", Path: "/", Status: 200, IP: "203.0.113.9"},
	}
	if err := st.SaveRouteAccess(ctx, list); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRouteAccess(ctx, nil); err != nil {
		t.Fatal(err)
	}
	q := func(q domain.RouteAccessQuery) []domain.RouteAccess {
		t.Helper()
		out, err := st.RouteAccess(ctx, "ws", q)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := q(domain.RouteAccessQuery{Route: "web"})
	if len(all) != 3 || all[0].Path != "/api/x" || all[2].Path != "/old" || !all[0].TLS {
		t.Fatalf("newest first: %+v", all)
	}
	if len(all[1].Agent) > 255 || !strings.HasPrefix(all[1].Agent, "é") {
		t.Fatalf("agent cut: %d %+v", len(all[1].Agent), all)
	}
	if got := q(domain.RouteAccessQuery{Route: "web", Since: at(time.Hour)}); len(got) != 2 {
		t.Fatalf("since: %+v", got)
	}
	if got := q(domain.RouteAccessQuery{Route: "web", Status: "5xx"}); len(got) != 1 || got[0].Status != 503 {
		t.Fatalf("5xx: %+v", got)
	}
	if got := q(domain.RouteAccessQuery{Route: "web", Status: "404"}); len(got) != 1 || got[0].Method != "POST" {
		t.Fatalf("404: %+v", got)
	}
	if got := q(domain.RouteAccessQuery{Route: "web", Path: "/api"}); len(got) != 2 {
		t.Fatalf("path: %+v", got)
	}
	if got := q(domain.RouteAccessQuery{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}
	if _, err := st.RouteAccess(ctx, "ws", domain.RouteAccessQuery{Status: "bad"}); err == nil {
		t.Fatal("a bad status")
	}

	usage, err := st.RouteUsage(ctx, "ws", at(24*time.Hour))
	if err != nil || len(usage) != 2 {
		t.Fatalf("usage: %+v %v", usage, err)
	}
	if u := usage[1]; u.Route != "web" || u.Requests != 3 || u.Errors != 1 || u.ClientErrors != 1 || u.Bytes != 112 || u.AvgMs != 20 || u.MaxMs != 30 || u.Last.IsZero() {
		t.Fatalf("web usage: %+v", u)
	}

	if n, err := st.PruneRouteAccess(ctx, at(time.Hour)); err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if err := st.DeleteRouteAccess(ctx, "ws", "web"); err != nil {
		t.Fatal(err)
	}
	if got := q(domain.RouteAccessQuery{}); len(got) != 1 || got[0].Route != "shop" {
		t.Fatalf("after delete: %+v", got)
	}
	if cut("abc", 5) != "abc" || cut("ab", 1) != "a" || cut("aé", 2) != "a" {
		t.Fatal("cut")
	}
}
