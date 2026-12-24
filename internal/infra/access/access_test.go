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

// Who may come in is decided with no domain, no container and no server in
// front: whether a domain exists is a question to someone else.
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
	d := New(st, guard, Doors{
		HasDomain:    func(_ context.Context, ws, name string) bool { return ws == "ws" && name == "shop.example.com" },
		HasContainer: func(_ context.Context, ws, name string) bool { return ws == "ws" && name == "db" },
		Rules:        func(context.Context) ([]firewall.Rule, error) { return nil, nil },
	})
	office := resource.Object{Kind: "addresses", Name: "office", Spec: map[string]any{"cidrs": []any{"198.51.100.0/24"}}}
	if err := d.Addresses().Save(ctx, "ws", office, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	staff := func(name string) resource.Object {
		return resource.Object{Kind: "firewall", Name: "staff", Spec: map[string]any{"domains": []any{name}, "containers": []any{"db"}, "allow": []any{"office"}}}
	}
	if err := d.Firewalls().Save(ctx, "ws", staff("gone"), nil, desk.Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a domain nobody knows: %v", err)
	}
	if err := d.Firewalls().Save(ctx, "ws", staff("shop.example.com"), nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	for visitor, refused := range map[string]bool{"198.51.100.9": false, "203.0.113.9": true} {
		if got := guard.Refuses("ws", "shop.example.com", visitor, visitor); got != refused {
			t.Errorf("%s refused: %v, want %v", visitor, got, refused)
		}
	}
	if !guard.Refuses("ws", "container/db", "203.0.113.9", "203.0.113.9") || !guard.Refuses("ws", "shop.example.com/admin", "203.0.113.9", "203.0.113.9") {
		t.Error("the published ports of a container, and the paths of a domain")
	}
	if guard.Refuses("other", "shop.example.com", "203.0.113.9", "203.0.113.9") {
		t.Error("a firewall reached another workspace")
	}
	if err := d.Addresses().Remove(ctx, "ws", office, desk.Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a list in use: %v", err)
	}
	if err := d.Firewalls().Remove(ctx, "ws", staff("shop.example.com"), desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if guard.Refuses("ws", "shop.example.com", "203.0.113.9", "203.0.113.9") {
		t.Error("the firewall is gone and still refuses")
	}
}
