package infra

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/resource"
)

// Two ways of writing one name are one resource: what it said before stays
// said, and whoever manages it still does.
func TestOneNameHoweverItIsWritten(t *testing.T) {
	m := managedManager(t)
	ctx, ws := context.Background(), "ws"
	if _, err := m.Create(ctx, ws, objOf("domain", "Shop.example.com.", map[string]any{"allow": []any{"192.0.2.0/24"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Shop.example.com", "shop.example.com.", " shop.example.com"} {
		out, err := m.Apply(ctx, ws, []resource.Object{objOf("Domain", name, map[string]any{"tls": "off"})}, Opts{})
		if err != nil || out[0].Name != "shop.example.com" || out[0].Action == ActCreated {
			t.Fatalf("%q: %+v %v", name, out, err)
		}
		o, err := m.Get(ctx, ws, "domain", name)
		if err != nil || o.Spec["allow"] == nil {
			t.Fatalf("%q: who may come in is gone: %+v %v", name, o.Spec, err)
		}
		if _, err := m.Create(ctx, ws, objOf("domain", name, nil), Opts{}); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("%q made again: %v", name, err)
		}
	}
	if err := m.Store.SetInfraOwner(ctx, ws, "domain", "shop.example.com", "wf-other", "Address", ""); err != nil {
		t.Fatal(err)
	}
	change := objOf("domain", "SHOP.example.com", map[string]any{"allow": nil})
	if _, err := m.Apply(ctx, ws, []resource.Object{change}, Opts{}); err == nil {
		t.Fatal("a managed domain was changed by hand")
	}
	g := domain.Graph{Nodes: []domain.Node{
		{Name: "A", Type: "infra.domain", Params: map[string]any{"resource": "name: Shop.example.com"}},
		{Name: "B", Type: "infra.domain", Params: map[string]any{"resource": "name: shop.example.com."}},
	}}
	if _, err := Declarations(g); err == nil || !strings.Contains(err.Error(), "both declare") {
		t.Fatalf("declared twice: %v", err)
	}
	decl, err := Declarations(domain.Graph{Nodes: g.Nodes[:1]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Declare(ctx, ws, WorkflowRef{ID: "wf-mine", Name: "Mine"}, decl, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("taken from another workflow: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "domain", "SHOP.example.com", Opts{Workflow: "wf-other"}); err != nil {
		t.Fatal(err)
	}
}

// A template leaves a secret somebody made alone, however the container's
// name is written; the one it makes is told, for the activity log.
func TestTemplateSecrets(t *testing.T) {
	m := withTemplates(t)
	ctx, ws := context.Background(), "ws"
	if _, err := m.Create(ctx, ws, objOf("secret", "keys", map[string]any{"data": map[string]any{"api": "x"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, objOf("container", " keys", map[string]any{"template": "postgres"}), Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("wrote in a secret that was there: %v", err)
	}
	o, _ := m.Get(ctx, ws, "secret", "keys")
	if keys, _ := details(o)["keys"].([]string); !slices.Equal(keys, []string{"api"}) {
		t.Fatalf("keys: %v", keys)
	}
	out, err := m.Create(ctx, ws, objOf("container", "db", map[string]any{"template": "postgres"}), Opts{})
	if err != nil || out.MadeSecret != "db" {
		t.Fatalf("made %q: %v", out.MadeSecret, err)
	}

	// The secret a login names is in use.
	if _, err := m.Delete(ctx, ws, "secret", "db", Opts{}); err == nil {
		t.Fatal("deleted the password of a database")
	}
	// How it is opened can be taken away, and given back, alone.
	if _, err := m.Edit(ctx, ws, "container", "db", resource.Object{Spec: map[string]any{"login": nil}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if o, _ := m.Get(ctx, ws, "container", "db"); o.Spec["login"] != nil {
		t.Fatalf("login stayed: %+v", o.Spec["login"])
	}
	if _, err := m.Edit(ctx, ws, "container", "db", resource.Object{Spec: map[string]any{"login": map[string]any{"type": "redis"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if o, _ := m.Get(ctx, ws, "container", "db"); o.Spec["login"] == nil {
		t.Fatal("login was not stored")
	}
}

// A file says who may come in before it opens anything, so one that stops
// halfway leaves nothing open.
func TestFirewallComesFirst(t *testing.T) {
	m := managedManager(t)
	ctx, ws := context.Background(), "ws"
	if _, err := m.Create(ctx, "other", objOf("domain", "taken.example.com", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	file := []resource.Object{
		objOf("container", "db", map[string]any{"image": "example.com/db:1", "port": 5432}),
		objOf("domain", "taken.example.com", nil),
		objOf("firewall", "office", map[string]any{"containers": []any{"db"}, "domains": []any{"taken.example.com"}, "allow": []any{"192.0.2.0/24"}}),
	}
	for _, dry := range []bool{true, false} {
		if _, err := m.Apply(ctx, ws, file, Opts{DryRun: dry}); err == nil || !strings.Contains(err.Error(), "domain/taken.example.com") {
			t.Fatalf("dry %v: %v", dry, err)
		}
	}
	if _, err := m.Get(ctx, ws, "firewall", "office"); err != nil {
		t.Fatalf("the container is there without its firewall: %v", err)
	}
	if _, err := m.Create(ctx, ws, objOf("firewall", "lost", map[string]any{"containers": []any{"nothing"}, "allow": []any{"192.0.2.0/24"}}), Opts{}); err == nil {
		t.Fatal("named a container nobody has")
	}
}

// Rules that cannot be read after a change shut the domains until they can.
func TestReloadThatFailsShuts(t *testing.T) {
	m, st := setup(t)
	m.Firewall = firewall.NewGuard(&firewall.Keeper{})
	m.LoadFirewall(context.Background(), time.Millisecond, func(error) {})
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	// The one who asked left: the server reads them all the same.
	if err := m.access().Reload(gone); err != nil || m.Firewall.Refuses("ws", "shop", "203.0.113.9", "") {
		t.Fatalf("after the visitor left: %v", err)
	}
	st.Close()
	if err := m.access().Reload(context.Background()); err == nil || !m.Firewall.Refuses("ws", "shop", "203.0.113.9", "") {
		t.Fatalf("served by the rules of before: %v", err)
	}
}

// A domain that was deleted, and taken by another workspace, while somebody
// was changing it does not come back.
func TestDomainTakenMeanwhile(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	name := "shop.example.com"
	if _, err := m.Create(ctx, "ws", objOf("domain", name, nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	cur, err := m.Get(ctx, "ws", "domain", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, "ws", "domain", name, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "other", objOf("domain", name, nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	save := func(ws string, cur *resource.Object) error {
		return m.gateway().Domains().Save(ctx, ws, objOf("domain", name, map[string]any{"tls": "off"}), cur, Opts{})
	}
	if err := save("ws", &cur); err == nil {
		t.Fatal("two workspaces have it")
	}
	if err := save("other", nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("made over one that is there: %v", err)
	}
}

// A file with a kind of before makes nothing, and says what it is now.
func TestOldKindsMakeNothing(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	_, err := m.Apply(ctx, "ws", []resource.Object{objOf("volume", "files", nil), objOf("firewall", "closed", map[string]any{"routes": []any{"x"}}),
		objOf("deployment", "site", map[string]any{"image": "nginx:1"})}, Opts{})
	if err == nil || !strings.Contains(err.Error(), "kind: container") {
		t.Errorf("%v", err)
	}
	if _, err := m.Get(ctx, "ws", "volume", "files"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the volume was made: %v", err)
	}
}
