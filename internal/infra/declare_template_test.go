package infra

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A step with a template declares everything a database needs: publishing
// makes it, its volume and its password; publishing again changes nothing;
// without the step it all stays.
func TestWorkflowDeclaresATemplate(t *testing.T) {
	m := withTemplates(t)
	ctx, ws := context.Background(), "ws"
	yaml := func(kind, name, text string) domain.Node {
		return domain.Node{ID: name, Type: "infra." + kind, Name: name, Params: map[string]any{NodeParam: text}}
	}
	wf := newWorkflow(t, m, ws, "Shop",
		yaml("container", "Database", "name: shop-db\ntemplate: postgres\ndiskMb: 1024"),
		yaml("container", "API", "name: shop\nimage: local/shop\nport: 8080\nenv: {DB_HOST: shop-db}"),
		yaml("domain", "Address", "name: shop.localhost\nto: container/shop"),
		yaml("job", "Nightly", "name: nightly\nimage: alpine:3\nschedule: \"0 3 * * *\""),
	)
	decl, err := Declarations(wf.Graph)
	if err != nil || len(decl) != 4 {
		t.Fatalf("declarations: %+v %v", decl, err)
	}
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	plan, err := m.Declare(ctx, ws, ref, decl, Opts{DryRun: true})
	if err != nil || !strings.Contains(actions(plan), "container/shop-db=created") {
		t.Fatalf("plan: %s %v", actions(plan), err)
	}
	if _, err := m.Get(ctx, ws, "secret", "shop-db"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("a plan made the secret")
	}
	out, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil {
		t.Fatalf("declare: %s %v", actions(out), err)
	}
	for _, r := range []string{"container/shop-db", "container/shop", "domain/shop.localhost", "job/nightly"} {
		if !strings.Contains(actions(out), r+"=created") {
			t.Fatalf("%s was not created: %s", r, actions(out))
		}
	}
	db, err := m.Get(ctx, ws, "container", "shop-db")
	if err != nil || db.Meta.ManagedBy == nil || db.Meta.ManagedBy.Node != "Database" {
		t.Fatalf("the database's container: %+v %v", db.Meta, err)
	}
	src, err := m.Workloads().Source(ctx, ws, "secret", "shop-db")
	password := src.Data["password"]
	if err != nil || len(password) != 32 {
		t.Fatalf("the generated password: %d characters, %v", len(password), err)
	}
	again, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil || strings.Contains(actions(again), "=updated") || strings.Contains(actions(again), "=created") {
		t.Fatalf("publishing again: %s %v", actions(again), err)
	}
	if src, _ := m.Workloads().Source(ctx, ws, "secret", "shop-db"); src.Data["password"] != password {
		t.Fatal("publishing again changed the password")
	}

	g := wf.Graph.Clone()
	g.Nodes = append(g.Nodes, yaml("domain", "Other way", "name: shop.localhost\nto: shop"))
	if _, err := Declarations(g); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "both declare domain/shop.localhost") {
		t.Fatalf("two steps for one domain: %v", err)
	}

	g = wf.Graph.Clone()
	g.Nodes = g.Nodes[1:]
	decl, _ = Declarations(g)
	gone, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil || !strings.Contains(actions(gone), "container/shop-db=released") {
		t.Fatalf("without the database step: %s %v", actions(gone), err)
	}
	if c, err := m.Get(ctx, ws, "container", "shop-db"); err != nil || c.Meta.ReleasedFrom == "" {
		t.Fatalf("the container went with the step: %+v %v", c.Meta, err)
	}
	for _, r := range []string{"volume/shop-db-postgresql", "secret/shop-db"} {
		kind, name, _ := strings.Cut(r, "/")
		if _, err := m.Get(ctx, ws, kind, name); err != nil {
			t.Fatalf("%s went with the step: %v", r, err)
		}
	}
}

// Generated keys: a value while there is none, kept afterwards, never in
// what is shown; the list is checked.
func TestSecretGeneratesKeys(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("secret", "db", map[string]any{"generate": []any{"password"}, "data": map[string]any{"user": "app"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	src, _ := m.Workloads().Source(ctx, "ws", "secret", "db")
	first := src.Data["password"]
	if len(first) != 32 || src.Data["user"] != "app" || strings.ContainsAny(first, "+/=") {
		t.Fatalf("data: %d characters", len(first))
	}
	// A key somebody set is kept; an edit of something else keeps the generated one.
	if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"user": "shop"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if src, _ := m.Workloads().Source(ctx, "ws", "secret", "db"); src.Data["password"] != first || src.Data["user"] != "shop" {
		t.Fatal("an edit changed the generated password")
	}
	// Removing the value makes a new one; clearing the list stops that.
	if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"password": nil}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if src, _ := m.Workloads().Source(ctx, "ws", "secret", "db"); src.Data["password"] == first || len(src.Data["password"]) != 32 {
		t.Fatal("a removed generated key did not get a new value")
	}
	if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"generate": nil, "data": map[string]any{"password": nil}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	src, _ = m.Workloads().Source(ctx, "ws", "secret", "db")
	o, _ := m.Get(ctx, "ws", "secret", "db")
	if _, has := src.Data["password"]; has || o.Spec["generate"] != nil {
		t.Fatalf("after clearing: keys %v, spec %v", slices.Collect(maps.Keys(src.Data)), o.Spec)
	}
	for _, bad := range []any{"password", []any{3}, []any{""}} {
		if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"generate": bad}}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("generate: %v was accepted: %v", bad, err)
		}
	}
}
