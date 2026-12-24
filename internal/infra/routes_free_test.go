package infra

import (
	"context"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A route's address belongs to one workspace: another cannot take the same
// domain, nor a path that contains or sits inside one already taken.
func TestRouteAddressBelongsToOneWorkspace(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: st}
	for _, ws := range []string{"a", "b"} {
		if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: ws, Name: "Shop", Slug: "shop"}); err != nil {
			t.Fatalf("the same app name in two workspaces: %v", err)
		}
	}
	save := func(ws, name, host, path string) error {
		_, err := m.gateway().SaveRoute(ctx, domain.Route{WorkspaceID: ws, Name: name, Host: host, Path: path, App: "shop"})
		return err
	}
	if err := save("a", "site", "shop.example.com", "/"); err != nil {
		t.Fatal(err)
	}
	if err := save("a", "site", "shop.example.com", "/"); err != nil {
		t.Fatalf("saving its own route again: %v", err)
	}
	if err := save("a", "site2", "shop.example.com", "/blog"); err != nil {
		t.Fatalf("a second path on its own domain: %v", err)
	}
	if err := save("b", "site", "shop.example.com", "/other"); err == nil {
		t.Fatal("another workspace took a path on a domain in use")
	}
	// A route always has a domain: a path on capivaraflow's own address would
	// share the panel's origin.
	if err := save("a", "local", "", "/shop"); err == nil {
		t.Fatal("a route without a domain was saved")
	}
	// a's first route claimed example.com: names under it are a's.
	if err := save("b", "local", "b.example.com", "/shop"); err == nil {
		t.Fatal("another workspace took a name under a claimed domain")
	}
	if err := save("b", "local", "b.example.org", "/shop"); err != nil {
		t.Fatal(err)
	}
	rt, err := st.Route(ctx, "b", "local")
	apps, _ := st.ListApps(ctx, "b")
	if err != nil || rt.AppID == "" || rt.AppID != apps[0].ID {
		t.Fatalf("route does not carry its app's id: %+v %v", rt, err)
	}
}
