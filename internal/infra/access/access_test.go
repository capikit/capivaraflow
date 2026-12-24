package access

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Who may come in is decided with no route, no container and no server in
// front: whether a route exists is a question to someone else.
func TestAccessAlone(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	guard := firewall.NewGuard(&firewall.Keeper{Dir: t.TempDir()})
	d := New(st, guard, func(_ context.Context, ws, name string) bool { return ws == "ws" && name == "shop" })
	office := resource.Object{Kind: "addresses", Name: "office", Spec: map[string]any{"cidrs": []any{"198.51.100.0/24"}}}
	if err := d.Addresses().Save(ctx, "ws", office, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	staff := func(route string) resource.Object {
		return resource.Object{Kind: "firewall", Name: "staff", Spec: map[string]any{"routes": []any{route}, "allow": []any{"office"}}}
	}
	if err := d.Firewalls().Save(ctx, "ws", staff("gone"), nil, desk.Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a route nobody knows: %v", err)
	}
	if err := d.Firewalls().Save(ctx, "ws", staff("shop"), nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	for visitor, refused := range map[string]bool{"198.51.100.9": false, "203.0.113.9": true} {
		if got := guard.Refuses("ws", "shop", visitor, visitor); got != refused {
			t.Errorf("%s refused: %v, want %v", visitor, got, refused)
		}
	}
	if guard.Refuses("other", "shop", "203.0.113.9", "203.0.113.9") {
		t.Error("a firewall reached another workspace")
	}
	if err := d.Addresses().Remove(ctx, "ws", office, desk.Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a list in use: %v", err)
	}
	if err := d.Firewalls().Remove(ctx, "ws", staff("shop"), desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if guard.Refuses("ws", "shop", "203.0.113.9", "203.0.113.9") {
		t.Error("the firewall is gone and still refuses")
	}
}
