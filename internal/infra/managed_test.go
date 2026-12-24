package infra

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/runconfig"
)

func declStep(kind, name, yaml string) domain.Node {
	return domain.Node{ID: domain.NewID(), Type: NodePrefix + kind, Name: name, Params: map[string]any{NodeParam: yaml}}
}

func newWorkflow(t *testing.T, m *Manager, ws, name string, nodes ...domain.Node) domain.Workflow {
	t.Helper()
	wf := domain.Workflow{WorkspaceID: ws, Name: name, Graph: domain.Graph{Nodes: nodes, Edges: []domain.Edge{}}}
	if err := m.Store.CreateWorkflow(context.Background(), &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func actions(out []Outcome) string {
	var s []string
	for _, o := range out {
		s = append(s, o.Kind+"/"+o.Name+"="+o.Action)
	}
	return strings.Join(s, " ")
}

// A workflow's steps declare its infrastructure: publishing applies it,
// dropping a step deletes nothing (it stays, with no owner),
// and nobody else changes what it manages.
func managedManager(t *testing.T) *Manager {
	t.Helper()
	m, st := objSetup(t)
	m.Orch = orchestrator.New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.Config = runconfig.New(st, m.Vault.(runconfig.Vault))
	m.Config.UseSources(m.Workloads())
	return m
}

func TestWorkflowDeclaresInfrastructure(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	ws := "ws"
	steps := []domain.Node{
		declStep("volume", "Data", "name: data"),
		declStep("secret", "DB", "name: db"),
		declStep("config", "Settings", "name: cfg\ndata: {LOG: info}"),
		declStep("container", "API", "name: api\nimage: nginx:1\nport: [8080]\nvolumes: ['data:/data']"),
		declStep("domain", "Way in", "name: api.localhost\nto: api"),
		{ID: "off", Type: NodePrefix + "network", Name: "Off", Disabled: true, Params: map[string]any{}},
		{ID: "x", Type: "core.set", Name: "Other step"},
	}
	wf := newWorkflow(t, m, ws, "Shop", steps...)
	decl, err := Declarations(wf.Graph)
	if err != nil || len(decl) != 5 {
		t.Fatalf("declarations: %+v %v", decl, err)
	}
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}

	out, err := m.Declare(ctx, ws, ref, decl, Opts{DryRun: true})
	if err != nil || actions(out) != "volume/data=created secret/db=created config/cfg=created container/api=created domain/api.localhost=created" {
		t.Fatalf("plan: %s %v", actions(out), err)
	}
	if _, err := m.Get(ctx, ws, "volume", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("a plan made something")
	}
	if out, err := m.Declare(ctx, ws, ref, decl, Opts{}); err != nil {
		t.Fatalf("declare: %s %v", actions(out), err)
	}
	api, err := m.Get(ctx, ws, "container", "api")
	if err != nil || api.Meta.ManagedBy == nil || api.Meta.ManagedBy.Workflow != wf.ID || api.Meta.ManagedBy.WorkflowName != "Shop" || api.Meta.ManagedBy.Node != "API" {
		t.Fatalf("managed: %+v %v", api.Meta, err)
	}
	if out, _ := m.Declare(ctx, ws, ref, decl, Opts{}); !strings.Contains(actions(out), "container/api=unchanged") {
		t.Fatalf("again: %s", actions(out))
	}
	managed, _ := m.Managed(ctx, ws, wf.ID)
	if len(managed) != 5 {
		t.Fatalf("managed list: %d", len(managed))
	}

	// By hand: refused, except a secret's values.
	if _, err := m.Edit(ctx, ws, "container", "api", resource.Object{Spec: map[string]any{"copies": 3}}, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), `the workflow "Shop"`) {
		t.Fatalf("edit by hand: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "domain", "api.localhost", Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("delete by hand: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"password": "s3cret"}}}, Opts{}); err != nil {
		t.Fatalf("a managed secret's values: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "secret", "db", resource.Object{Labels: map[string]string{"a": "b"}}, Opts{}); err == nil {
		t.Fatal("a managed secret's labels changed by hand")
	}

	// Another workflow cannot declare them; nor what was made by hand.
	other := newWorkflow(t, m, ws, "Other")
	oref := WorkflowRef{ID: other.ID, Name: other.Name}
	if _, err := m.Declare(ctx, ws, oref, []Declared{{Node: "x", Object: resource.Object{Kind: "container", Name: "api", Spec: map[string]any{"image": "nginx:1"}}}}, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), `"Shop"`) {
		t.Fatalf("another's: %v", err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "config", Name: "hand", Spec: map[string]any{"data": map[string]any{"A": "1"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Declare(ctx, ws, oref, []Declared{{Node: "x", Object: resource.Object{Kind: "config", Name: "hand"}}}, Opts{DryRun: true}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "attach it") {
		t.Fatalf("made by hand: %v", err)
	}
	if _, err := m.Declare(ctx, ws, oref, []Declared{{Node: "x", Object: resource.Object{Kind: "service", Name: "api"}}}, Opts{DryRun: true}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "comes with") {
		t.Fatalf("a container's service: %v", err)
	}
	if _, err := m.Declare(ctx, ws, oref, []Declared{{Node: "x", Object: resource.Object{Kind: "image", Name: "nginx:1"}}}, Opts{DryRun: true}); err == nil {
		t.Fatal("an image declared")
	}

	// Steps dropped: everything stays, with no owner.
	out, err = m.Declare(ctx, ws, ref, decl[2:4], Opts{})
	if err != nil || !strings.Contains(actions(out), "domain/api.localhost=released") || !strings.Contains(actions(out), "secret/db=released") || !strings.Contains(actions(out), "volume/data=released") {
		t.Fatalf("dropped: %s %v", actions(out), err)
	}
	if d, err := m.Get(ctx, ws, "domain", "api.localhost"); err != nil || d.Status.Reason == "LeadsNowhere" {
		t.Fatalf("the domain went with its step: %+v %v", d, err)
	}
	// The step comes back: it is the workflow's again.
	if out, err := m.Declare(ctx, ws, ref, decl[2:], Opts{}); err != nil || !strings.Contains(actions(out), "domain/api.localhost=unchanged") {
		t.Fatalf("its step came back: %s %v", actions(out), err)
	}
	if d, _ := m.Get(ctx, ws, "domain", "api.localhost"); d.Meta.ManagedBy == nil || d.Meta.ReleasedFrom != "" {
		t.Fatalf("not taken back: %+v", d.Meta)
	}
	orphans, _ := m.Orphans(ctx, ws)
	if len(orphans) != 2 || orphans[0].Meta.ReleasedFrom != "Shop" || orphans[0].Meta.ManagedBy != nil {
		t.Fatalf("orphans: %+v", orphans)
	}
	// Changed by hand, it is someone's again.
	if _, err := m.Edit(ctx, ws, "volume", "data", resource.Object{Spec: map[string]any{"sizeMb": 10}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if orphans, _ = m.Orphans(ctx, ws); len(orphans) != 1 || orphans[0].Kind != "secret" {
		t.Fatalf("after taking the volume: %+v", orphans)
	}

	// Deleting the workflow: keep (no owner) or delete.
	if out, err := m.Release(ctx, ws, ref, false, Opts{DryRun: true}); err != nil || actions(out) != "config/cfg=released container/api=released domain/api.localhost=released" {
		t.Fatalf("keep plan: %s %v", actions(out), err)
	}
	if out, err := m.Release(ctx, ws, ref, true, Opts{}); err != nil || actions(out) != "domain/api.localhost=deleted container/api=deleted config/cfg=deleted" {
		t.Fatalf("delete: %s %v", actions(out), err)
	}
	if managed, _ = m.Managed(ctx, ws, wf.ID); len(managed) != 0 {
		t.Fatalf("still managed: %+v", managed)
	}
}

// Attach hands a resource to a workflow (its step goes into the draft);
// detach takes it back (the step leaves).
func TestAttachAndDetach(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	ws := "ws"
	wf := newWorkflow(t, m, ws, "Site", domain.Node{ID: "t", Type: "trigger.manual", Name: "Config hand", Position: domain.Position{X: 10, Y: 20}})
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "config", Name: "hand", Labels: map[string]string{"a": "b"}, Spec: map[string]any{"data": map[string]any{"A": "1"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, ws, "config", "hand", "attach", map[string]any{"workflow": "site"}, Opts{})
	if err != nil || !strings.Contains(res.(map[string]any)["message"].(string), `step "Config hand 2"`) {
		t.Fatalf("attach: %v %v", res, err)
	}
	got, _ := m.Store.Workflow(ctx, ws, wf.ID)
	if len(got.Graph.Nodes) != 2 || got.Graph.Nodes[1].Type != "infra.config" || got.Graph.Nodes[1].Position.Y <= 20 {
		t.Fatalf("draft: %+v", got.Graph.Nodes)
	}
	decl, err := Declarations(got.Graph)
	if err != nil || len(decl) != 1 || decl[0].Object.Name != "hand" || decl[0].Object.Labels["a"] != "b" {
		t.Fatalf("the step: %+v %v", decl, err)
	}
	if out, err := m.Declare(ctx, ws, WorkflowRef{ID: wf.ID, Name: wf.Name}, decl, Opts{}); err != nil || actions(out) != "config/hand=unchanged" {
		t.Fatalf("publishing the attached step: %s %v", actions(out), err)
	}
	if step, err := m.Attach(ctx, ws, "config", "hand", wf.ID, Opts{}); err != nil || step != "Config hand 2" {
		t.Fatalf("attached twice: %q %v", step, err)
	}
	other := newWorkflow(t, m, ws, "Other")
	if _, err := m.Attach(ctx, ws, "config", "hand", other.ID, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("attached to another: %v", err)
	}

	res, err = m.Act(ctx, ws, "config", "hand", "detach", nil, Opts{})
	if err != nil || !strings.Contains(res.(map[string]any)["message"].(string), `left the workflow "Site"`) {
		t.Fatalf("detach: %v %v", res, err)
	}
	got, _ = m.Store.Workflow(ctx, ws, wf.ID)
	if len(got.Graph.Nodes) != 1 {
		t.Fatalf("the step stayed: %+v", got.Graph.Nodes)
	}
	if o, _ := m.Get(ctx, ws, "config", "hand"); o.Meta.ManagedBy != nil {
		t.Fatal("still managed")
	}
	if _, err := m.Detach(ctx, ws, "config", "hand", Opts{}); err == nil {
		t.Fatal("detached twice")
	}
	// Wrong workflows, wrong kinds.
	for _, c := range []struct{ kind, wf, want string }{
		{"config", "", "needs workflow"},
		{"config", "nope", "no workflow"},
		{"image", "Site", "no action"},
	} {
		if _, err := m.Act(ctx, ws, c.kind, "hand", "attach", map[string]any{"workflow": c.wf}, Opts{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("attach %s to %q: %v", c.kind, c.wf, err)
		}
	}
	newWorkflow(t, m, ws, "Twin")
	newWorkflow(t, m, ws, "twin")
	if _, err := m.Act(ctx, ws, "config", "hand", "attach", map[string]any{"workflow": "TWIN"}, Opts{}); err == nil || !strings.Contains(err.Error(), "give its id") {
		t.Fatalf("two of a name: %v", err)
	}
}

func TestDeclarationsAreChecked(t *testing.T) {
	for _, c := range []struct {
		steps []domain.Node
		want  string
	}{
		{[]domain.Node{declStep("config", "A", "")}, "declares no config"},
		{[]domain.Node{declStep("config", "A", "name: [")}, `step "A"`},
		{[]domain.Node{declStep("config", "A", "name: a\n---\nname: b")}, "exactly one"},
		{[]domain.Node{declStep("config", "A", "kind: volume\nname: a")}, "exactly one"},
		{[]domain.Node{declStep("config", "A", "name: a"), declStep("config", "B", "name: a")}, "both declare config/a"},
		{[]domain.Node{declStep("secret", "S", "name: db\ndata: {password: x}")}, "never written in a workflow"},
	} {
		if _, err := Declarations(domain.Graph{Nodes: c.steps}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.steps[0].Params, err, c.want)
		}
	}
	if kinds := strings.Join(DeclarableKinds(), ","); kinds != "container,service,domain,job,volume,secret,config,network" {
		t.Fatalf("kinds: %s", kinds)
	}
}

// Deleting a workflow's resources is all or nothing: a config another
// container still uses stops it before anything goes; one used only by
// the workflow's own container goes with it.
func TestReleaseIsAllOrNothing(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	ws := "ws"
	wf := newWorkflow(t, m, ws, "Shop")
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	decl := []Declared{
		{Node: "A", Object: resource.Object{Kind: "config", Name: "a", Spec: map[string]any{"data": map[string]any{"K": "1"}}}},
		{Node: "B", Object: resource.Object{Kind: "config", Name: "b", Spec: map[string]any{"data": map[string]any{"K": "1"}}}},
		{Node: "Web", Object: resource.Object{Kind: "container", Name: "web", Spec: map[string]any{"image": "nginx:1", "env": map[string]any{"K": map[string]any{"config": "a", "key": "K"}}}}},
	}
	if out, err := m.Declare(ctx, ws, ref, decl, Opts{}); err != nil {
		t.Fatalf("declare: %s %v", actions(out), err)
	}
	// Its own container uses a: the plan deletes both.
	if out, err := m.Release(ctx, ws, ref, true, Opts{DryRun: true}); err != nil || !strings.Contains(actions(out), "config/a=deleted") {
		t.Fatalf("own user: %s %v", actions(out), err)
	}
	// Someone else's container uses b: nothing is deleted.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "other", Spec: map[string]any{"image": "nginx:1", "env": map[string]any{"K": map[string]any{"config": "b", "key": "K"}}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Release(ctx, ws, ref, true, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "container/other") {
		t.Fatalf("used elsewhere: %v", err)
	}
	for _, n := range []string{"a", "b"} {
		if _, err := m.Get(ctx, ws, "config", n); err != nil {
			t.Fatalf("config %s went: %v", n, err)
		}
	}
	if _, err := m.Get(ctx, ws, "container", "web"); err != nil {
		t.Fatalf("web went: %v", err)
	}
	// Keeping them always works.
	if out, err := m.Release(ctx, ws, ref, false, Opts{}); err != nil || len(out) != 3 {
		t.Fatalf("keep: %s %v", actions(out), err)
	}
}
