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

// An intent step declares everything it needs: publishing makes the
// resources in the right order, all managed by the step; publishing again
// changes nothing; the generated password stays what it was; one piece
// cannot be detached while the step stays; removing the step removes what
// runs and keeps the data.
func TestWorkflowDeclaresIntents(t *testing.T) {
	m := managedManager(t)
	ctx := AllowSecrets(context.Background())
	ws := "ws"
	wf := newWorkflow(t, m, ws, "Shop",
		domain.Node{ID: "db", Type: "run.database", Name: "Database", Params: map[string]any{"name": "shop-db"}},
		domain.Node{ID: "api", Type: "run.api", Name: "API", Params: map[string]any{"name": "shop", "image": "local/shop", "domain": "shop.localhost",
			"env": []any{map[string]any{"name": "DB_HOST", "value": "shop-db"}}}},
		domain.Node{ID: "t", Type: "run.task", Name: "Nightly", Params: map[string]any{"name": "nightly", "image": "alpine:3", "schedule": "0 3 * * *"}},
		domain.Node{ID: "off", Type: "run.site", Name: "Off", Disabled: true, Params: map[string]any{}},
	)
	decl, err := Declarations(wf.Graph)
	if err != nil || len(decl) != 6 {
		t.Fatalf("declarations: %+v %v", decl, err)
	}
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	// The plan sees the whole set, the secret the deployment reads included,
	// and makes nothing.
	plan, err := m.Declare(ctx, ws, ref, decl, Opts{DryRun: true})
	if err != nil || !strings.Contains(actions(plan), "deployment/shop-db=created") {
		t.Fatalf("plan: %s %v", actions(plan), err)
	}
	if _, err := m.Get(ctx, ws, "secret", "shop-db"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("a plan made the secret")
	}
	out, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil {
		t.Fatalf("declare: %s %v", actions(out), err)
	}
	for _, r := range []string{"volume/shop-db-data", "secret/shop-db", "deployment/shop-db", "deployment/shop", "route/shop", "job/nightly"} {
		if !strings.Contains(actions(out), r+"=created") {
			t.Fatalf("%s was not created: %s", r, actions(out))
		}
	}
	db, err := m.Get(ctx, ws, "deployment", "shop-db")
	if err != nil || db.Meta.ManagedBy == nil || db.Meta.ManagedBy.Node != "Database" {
		t.Fatalf("the database's deployment: %+v %v", db.Meta, err)
	}
	src, err := m.Workloads().Source(ctx, ws, "secret", "shop-db")
	password := src.Data["password"]
	if err != nil || len(password) != 32 {
		t.Fatalf("the generated password: %d characters, %v", len(password), err)
	}
	sec, _ := m.Get(ctx, ws, "secret", "shop-db")
	if g, _ := sec.Spec["generate"].([]any); len(g) != 1 || g[0] != "password" {
		t.Fatalf("the secret's spec: %v", sec.Spec)
	}

	again, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil || strings.Contains(actions(again), "=updated") || strings.Contains(actions(again), "=created") {
		t.Fatalf("publishing again: %s %v", actions(again), err)
	}
	if src, _ := m.Workloads().Source(ctx, ws, "secret", "shop-db"); src.Data["password"] != password {
		t.Fatal("publishing again changed the password")
	}

	if _, err := m.Detach(ctx, ws, "route", "shop", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), `step "API" (Run an API)`) {
		t.Fatalf("detaching a piece of an intent: %v", err)
	}

	// Two steps cannot make the same resource; a setting that is wrong names its step.
	g := wf.Graph.Clone()
	g.Nodes = append(g.Nodes, domain.Node{ID: "dup", Type: "infra.route", Name: "Other way", Params: map[string]any{NodeParam: "name: shop\nhost: x.localhost\nto: {service: shop, port: 1}"}})
	if _, err := Declarations(g); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "both declare route/shop") {
		t.Fatalf("two steps for one route: %v", err)
	}
	g.Nodes = append(g.Nodes[:len(g.Nodes)-1], domain.Node{ID: "dup2", Type: "run.api", Name: "Twin", Params: map[string]any{"name": "shop", "image": "x"}})
	if _, err := Declarations(g); err == nil || !strings.Contains(err.Error(), "both declare deployment/shop") {
		t.Fatalf("two intents with one name: %v", err)
	}
	g.Nodes[len(g.Nodes)-1] = domain.Node{ID: "bad", Type: "run.api", Name: "Broken", Params: map[string]any{"name": "x"}}
	if _, err := Declarations(g); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), `step "Broken": image is required`) {
		t.Fatalf("a missing setting: %v", err)
	}

	// The database's step leaves: what runs goes, the data stays.
	g = wf.Graph.Clone()
	g.Nodes = g.Nodes[1:]
	decl, _ = Declarations(g)
	gone, err := m.Declare(ctx, ws, ref, decl, Opts{})
	if err != nil || !strings.Contains(actions(gone), "deployment/shop-db=deleted") {
		t.Fatalf("without the database step: %s %v", actions(gone), err)
	}
	if _, err := m.Get(ctx, ws, "volume", "shop-db-data"); err != nil {
		t.Fatalf("the volume went with the step: %v", err)
	}
	if _, err := m.Get(ctx, ws, "secret", "shop-db"); err != nil {
		t.Fatalf("the secret went with the step: %v", err)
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
