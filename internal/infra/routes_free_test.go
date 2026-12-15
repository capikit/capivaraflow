package infra

import (
	"context"
	"path/filepath"
	"testing"

	"llmflow/internal/domain"
	"llmflow/internal/store"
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
		_, err := m.SaveRoute(ctx, domain.Route{WorkspaceID: ws, Name: name, Host: host, Path: path, App: "shop"})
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
	if err := save("a", "local", "", "/shop"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/shop", "/shop/cart", "/"} {
		if err := save("b", "local", "", p); err == nil {
			t.Fatalf("another workspace took %s", p)
		}
	}
	if err := save("b", "local", "", "/shopping"); err != nil {
		t.Fatalf("a different path: %v", err)
	}
	rt, err := st.Route(ctx, "b", "local")
	apps, _ := st.ListApps(ctx, "b")
	if err != nil || rt.AppID == "" || rt.AppID != apps[0].ID {
		t.Fatalf("route does not carry its app's id: %+v %v", rt, err)
	}
}
