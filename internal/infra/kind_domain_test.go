package infra

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

func domainSetup(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rt := routing.New(st, routing.NoServices{}, quietLog())
	rt.SetTLS(routing.TLSOptions{UIHost: "panel.example.net"})
	m := &Manager{Store: st, Routes: rt}
	for _, ws := range []string{"a", "b", domain.SystemWorkspaceID} {
		if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: ws, Name: "Shop", Slug: "shop"}); err != nil {
			t.Fatal(err)
		}
	}
	return m, st
}

// Domains belong to one workspace each: claimed by hand or by a route's
// first save; capivaraflow's own domain is shared name by name.
func TestDomains(t *testing.T) {
	m, _ := domainSetup(t)
	ctx := context.Background()
	route := func(ws, name, host string) error {
		_, err := m.gateway().SaveRoute(ctx, domain.Route{WorkspaceID: ws, Name: name, Host: host, App: "shop"})
		return err
	}
	claim := func(ws, d string) error {
		_, err := m.Create(ctx, ws, resource.Object{Kind: "domain", Name: d}, Opts{})
		return err
	}
	names := func(ws string) string {
		list, err := m.List(ctx, ws, "domain", "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, o := range list {
			out = append(out, o.Name)
		}
		return strings.Join(out, ",")
	}

	// A route's first save claims its registrable domain.
	if err := route("a", "shop", "shop.example.com"); err != nil {
		t.Fatal(err)
	}
	if names("a") != "example.com" {
		t.Fatalf("claimed: %s", names("a"))
	}
	if err := route("a", "blog", "*.blog.example.com"); err != nil {
		t.Fatalf("a wildcard under its own domain: %v", err)
	}
	if err := route("b", "x", "x.example.com"); err == nil || !strings.Contains(err.Error(), "belongs to another workspace") {
		t.Fatalf("a name under another's domain: %v", err)
	}
	if err := claim("b", "deep.example.com"); err == nil || !strings.Contains(err.Error(), "overlaps example.com") {
		t.Fatalf("a claim inside another's: %v", err)
	}
	o, err := m.Get(ctx, "a", "domain", "example.com")
	if err != nil || o.Status.Summary != "2 routes" {
		t.Fatalf("status: %+v %v", o.Status, err)
	}

	// Under capivaraflow's domain each workspace gets the names it uses.
	if err := route("a", "p1", "one.example.net"); err != nil {
		t.Fatal(err)
	}
	if err := route("b", "p2", "two.example.net"); err != nil {
		t.Fatalf("another name under the panel's domain: %v", err)
	}
	if !strings.Contains(names("a"), "one.example.net") || names("b") != "two.example.net" {
		t.Fatalf("panel names: a=%s b=%s", names("a"), names("b"))
	}
	if err := route("b", "p3", "x.one.example.net"); err == nil {
		t.Fatal("a name under another's name")
	}
	if err := claim("b", "example.net"); err == nil || !strings.Contains(err.Error(), "capivaraflow's own address") {
		t.Fatalf("the panel's domain: %v", err)
	}
	if err := route("b", "p4", "panel.example.net"); err == nil {
		t.Fatal("the panel's address as a route")
	}

	// When part of a domain is someone else's, only the name is claimed.
	if err := route(domain.SystemWorkspaceID, "sys", "sys.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := route("b", "solo", "solo.example.org"); err == nil {
		t.Fatal("a name under the system workspace's domain")
	}

	// .localhost names are claimed one by one.
	if err := route("a", "l1", "api.localhost"); err != nil {
		t.Fatal(err)
	}
	if err := route("b", "l2", "web.localhost"); err != nil {
		t.Fatalf("another local name: %v", err)
	}
	if err := route("b", "l3", "api.localhost"); err == nil {
		t.Fatal("a local name taken twice")
	}

	// Claims by hand.
	for d, want := range map[string]string{
		"com":               "domain",
		"github.io":         "public suffix",
		"localhost":         "domain",
		"10.0.0.1":          "this server",
		"*.mine.dev":        "domain",
		"panel.example.net": "capivaraflow's own address",
	} {
		if err := claim("b", d); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("claim %s: %v, want %q", d, err, want)
		}
	}
	if err := claim("b", "Mine.Dev."); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(names("b"), "mine.dev") {
		t.Fatalf("claimed by hand: %s", names("b"))
	}
	if err := route("a", "m", "m.mine.dev"); err == nil {
		t.Fatal("a route under another's claim")
	}
	if err := claim("a", "mine.dev"); err == nil {
		t.Fatal("the same domain twice")
	}
	// Dry run claims nothing.
	if _, err := m.Create(ctx, "a", resource.Object{Kind: "domain", Name: "dry.dev"}, Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(names("a"), "dry.dev") {
		t.Fatal("a dry run claimed")
	}

	// A domain its routes use stays.
	if _, err := m.Delete(ctx, "a", "domain", "example.com", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "route/shop") {
		t.Fatalf("delete in use: %v", err)
	}
	if _, err := m.Delete(ctx, "b", "domain", "mine.dev", Opts{}); err != nil {
		t.Fatal(err)
	}
}

// A route's logs and the usage of every route come from the access log;
// deleting a route forgets its requests.
func TestRouteLogsAndUsage(t *testing.T) {
	m, st := domainSetup(t)
	ctx := context.Background()
	if _, err := m.gateway().SaveRoute(ctx, domain.Route{WorkspaceID: "a", Name: "shop", Host: "shop.example.com", App: "shop"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := st.SaveRouteAccess(ctx, []domain.RouteAccess{
		{WorkspaceID: "a", Route: "shop", At: now.Add(-time.Minute), Method: "GET", Path: "/a", Status: 200, IP: "203.0.113.1"},
		{WorkspaceID: "a", Route: "shop", At: now.Add(-48 * time.Hour), Method: "GET", Path: "/b", Status: 500, IP: "203.0.113.1"},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, "a", "route", "shop", "logs", nil, Opts{})
	if list, ok := res.([]domain.RouteAccess); err != nil || !ok || len(list) != 2 {
		t.Fatalf("logs: %+v %v", res, err)
	}
	res, err = m.Act(ctx, "a", "route", "shop", "logs", map[string]any{"since": "1d", "status": "2xx", "limit": 5}, Opts{})
	if list, ok := res.([]domain.RouteAccess); err != nil || !ok || len(list) != 1 || list[0].Path != "/a" {
		t.Fatalf("filtered logs: %+v %v", res, err)
	}
	res, err = m.Act(ctx, "a", "route", "", "usage", nil, Opts{})
	if u, ok := res.([]domain.RouteUsage); err != nil || !ok || len(u) != 1 || u[0].Requests != 1 {
		t.Fatalf("usage over a day: %+v %v", res, err)
	}
	res, _ = m.Act(ctx, "a", "route", "", "usage", map[string]any{"since": "7d"}, Opts{})
	if u := res.([]domain.RouteUsage); u[0].Requests != 2 || u[0].Errors != 1 {
		t.Fatalf("usage over a week: %+v", u)
	}
	for _, bad := range []string{"soon", "-1h", "0d", "xd"} {
		if _, err := m.Act(ctx, "a", "route", "shop", "logs", map[string]any{"since": bad}, Opts{}); err == nil {
			t.Errorf("since %q accepted", bad)
		}
	}
	if _, err := m.Delete(ctx, "a", "route", "shop", Opts{}); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.RouteAccess(ctx, "a", domain.RouteAccessQuery{}); len(list) != 0 {
		t.Fatalf("a deleted route's log: %+v", list)
	}
}
