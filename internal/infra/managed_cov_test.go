package infra

import (
	"context"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A declaration the kind refuses stops the publish before anything is
// recorded as the workflow's.
func TestDeclareStopsOnAnInvalidObject(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	wf := newWorkflow(t, m, "ws", "Broken")
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	decl := []Declared{{Node: "Data", Object: resource.Object{Kind: "volume", Name: "data", Spec: map[string]any{"sizeMb": -1}}}}
	if _, err := m.Declare(ctx, "ws", ref, decl, Opts{}); err == nil || !strings.Contains(err.Error(), "sizeMb") {
		t.Fatalf("declare: %v", err)
	}
	if held, _ := m.Managed(ctx, "ws", wf.ID); len(held) != 0 {
		t.Fatalf("managed after a refused declare: %+v", held)
	}
}

// What a workflow held but is gone (deleted underneath, or of a kind this
// server does not know) is forgotten without an error.
func TestDeclareForgetsWhatIsGone(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	ws := "ws"
	wf := newWorkflow(t, m, ws, "Site")
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	// A container that no longer exists, and a kind nobody knows.
	if err := m.Store.SetInfraOwner(ctx, ws, "container", "ghost", wf.ID, "Way in", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Store.SetInfraOwner(ctx, ws, "gizmo", "thing", wf.ID, "Gizmo", ""); err != nil {
		t.Fatal(err)
	}
	if objs, err := m.Managed(ctx, ws, wf.ID); err != nil || len(objs) != 0 {
		t.Fatalf("managed lists what is gone: %+v %v", objs, err)
	}

	// Keeping them: the unknown kind is passed over.
	out, err := m.Release(ctx, ws, ref, false, Opts{DryRun: true})
	if err != nil || actions(out) != "container/ghost=released" {
		t.Fatalf("keep plan: %s %v", actions(out), err)
	}

	// The unknown kind cannot be let go.
	if _, err := m.Declare(ctx, ws, ref, nil, Opts{}); err == nil || !strings.Contains(err.Error(), "unknown kind gizmo") {
		t.Fatalf("unknown kind: %v", err)
	}
	if err := m.Store.DeleteInfraResource(ctx, ws, "gizmo", "thing"); err != nil {
		t.Fatal(err)
	}

	// The gone container: a dry run says it goes and keeps the record...
	out, err = m.Declare(ctx, ws, ref, nil, Opts{DryRun: true})
	if err != nil || actions(out) != "container/ghost=deleted" || !out[0].DryRun || !strings.Contains(out[0].Message, "would be deleted") {
		t.Fatalf("dry run: %+v %v", out, err)
	}
	if held, _ := m.Store.ManagedInfra(ctx, ws, wf.ID); len(held) != 1 {
		t.Fatalf("a dry run forgot: %+v", held)
	}
	// ...the real one forgets it.
	out, err = m.Declare(ctx, ws, ref, nil, Opts{})
	if err != nil || actions(out) != "container/ghost=deleted" || out[0].DryRun {
		t.Fatalf("declare: %+v %v", out, err)
	}
	if held, _ := m.Store.ManagedInfra(ctx, ws, wf.ID); len(held) != 0 {
		t.Fatalf("still held: %+v", held)
	}
}

func TestAttachRefusals(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	ws := "ws"
	wf := newWorkflow(t, m, ws, "Site")
	if _, err := m.Attach(ctx, ws, "image", "nginx:1", wf.ID, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "does not declare a image") {
		t.Fatalf("an image: %v", err)
	}
	if _, err := m.Attach(ctx, ws, "config", "x", "no-such-workflow", Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no workflow: %v", err)
	}
	if _, err := m.Attach(ctx, ws, "config", "missing", wf.ID, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no resource: %v", err)
	}
	// A copy's service comes with the copy.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "api", Spec: map[string]any{"image": "nginx:1", "port": []any{8080}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Attach(ctx, ws, "service", "api", wf.ID, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "comes with container/api") {
		t.Fatalf("a copy's service: %v", err)
	}

	// A dry run names the step and changes nothing.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "config", Name: "cfg", Spec: map[string]any{"data": map[string]any{"A": "1"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	step, err := m.Attach(ctx, ws, "config", "cfg", wf.ID, Opts{DryRun: true})
	if err != nil || step != "Config cfg" {
		t.Fatalf("dry run: %q %v", step, err)
	}
	if got, _ := m.Store.Workflow(ctx, ws, wf.ID); len(got.Graph.Nodes) != 0 {
		t.Fatalf("a dry run changed the draft: %+v", got.Graph.Nodes)
	}
	if o, _ := m.Get(ctx, ws, "config", "cfg"); o.Meta.ManagedBy != nil {
		t.Fatal("a dry run attached")
	}

	// Through the action: the workflow by id; a blank name is refused.
	res, err := m.Act(ctx, ws, "config", "cfg", "attach", map[string]any{"workflow": wf.ID}, Opts{})
	if err != nil || !strings.Contains(res.(map[string]any)["message"].(string), `the workflow "Site"`) {
		t.Fatalf("attach by id: %v %v", res, err)
	}
	if _, err := m.Act(ctx, ws, "config", "cfg", "attach", map[string]any{"workflow": "  "}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "say which workflow") {
		t.Fatalf("blank workflow: %v", err)
	}
	if _, err := m.Act(ctx, ws, "config", "cfg", "attach", map[string]any{"workflow": "nobody"}, Opts{}); err == nil {
		t.Fatal("an unknown workflow")
	}
	other := newWorkflow(t, m, ws, "Other")
	if _, err := m.Act(ctx, ws, "config", "cfg", "attach", map[string]any{"workflow": other.ID}, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "detach it there first") {
		t.Fatalf("attached to another: %v", err)
	}
}

func TestDetachCases(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	ws := "ws"
	if _, err := m.Detach(ctx, ws, "config", "missing", Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("detach nothing: %v", err)
	}

	// A step joined to the trigger: detaching drops the step and its edge.
	trigger := domain.Node{ID: "t", Type: "trigger.manual", Name: "Start"}
	step := declStep("config", "Settings", "name: cfg\ndata: {A: '1'}")
	vol := declStep("volume", "Data", "name: data")
	wf := domain.Workflow{WorkspaceID: ws, Name: "Shop", Graph: domain.Graph{
		Nodes: []domain.Node{trigger, step, vol},
		Edges: []domain.Edge{{ID: "e1", Source: "t", Target: step.ID}, {ID: "e2", Source: "t", Target: vol.ID}}}}
	if err := m.Store.CreateWorkflow(ctx, &wf); err != nil {
		t.Fatal(err)
	}
	ref := WorkflowRef{ID: wf.ID, Name: wf.Name}
	decl, err := Declarations(wf.Graph)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Declare(ctx, ws, ref, decl, Opts{}); err != nil {
		t.Fatal(err)
	}

	// A dry run names the workflow and changes nothing.
	from, err := m.Detach(ctx, ws, "config", "cfg", Opts{DryRun: true})
	if err != nil || from != "Shop" {
		t.Fatalf("dry run: %q %v", from, err)
	}
	if o, _ := m.Get(ctx, ws, "config", "cfg"); o.Meta.ManagedBy == nil {
		t.Fatal("a dry run detached")
	}
	from, err = m.Detach(ctx, ws, "config", "cfg", Opts{})
	if err != nil || from != "Shop" {
		t.Fatalf("detach: %q %v", from, err)
	}
	got, _ := m.Store.Workflow(ctx, ws, wf.ID)
	if len(got.Graph.Nodes) != 2 || len(got.Graph.Edges) != 1 || got.Graph.Edges[0].Target != vol.ID {
		t.Fatalf("draft after detach: %+v %+v", got.Graph.Nodes, got.Graph.Edges)
	}

	// Let go by its workflow: detaching only takes it.
	if _, err := m.Declare(ctx, ws, ref, nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	if orphans, _ := m.Orphans(ctx, ws); len(orphans) != 1 || orphans[0].Name != "data" {
		t.Fatalf("orphans: %+v", orphans)
	}
	if from, err := m.Detach(ctx, ws, "volume", "data", Opts{DryRun: true}); err != nil || from != "" {
		t.Fatalf("dry run of a released one: %q %v", from, err)
	}
	if orphans, _ := m.Orphans(ctx, ws); len(orphans) != 1 {
		t.Fatal("a dry run took it")
	}
	res, err := m.Act(ctx, ws, "volume", "data", "detach", nil, Opts{})
	if err != nil || res.(map[string]any)["message"] != `volume "data" is yours to change by hand now` {
		t.Fatalf("take a released one: %v %v", res, err)
	}
	if orphans, _ := m.Orphans(ctx, ws); len(orphans) != 0 {
		t.Fatalf("still an orphan: %+v", orphans)
	}
	// Nobody's now: nothing to detach.
	if _, err := m.Detach(ctx, ws, "volume", "data", Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "no workflow manages") {
		t.Fatalf("detach a free one: %v", err)
	}
}

// A workflow with no name known is named by its id.
func TestManagedCheckWithoutAName(t *testing.T) {
	o := resource.Object{Kind: "config", Name: "cfg", Meta: &resource.Meta{ManagedBy: &resource.Managed{Workflow: "wf-1"}}}
	err := managedCheck(o, Opts{})
	if !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), `the workflow "wf-1"`) {
		t.Fatalf("managed check: %v", err)
	}
	if err := managedCheck(o, Opts{Workflow: "wf-1"}); err != nil {
		t.Fatalf("its own workflow: %v", err)
	}
}

// On a closed store the managed lists and plans say so.
func TestManagedOnAClosedStore(t *testing.T) {
	m := managedManager(t)
	ctx := context.Background()
	ref := WorkflowRef{ID: "wf", Name: "Site"}
	m.Store.Close()
	if _, err := m.Declare(ctx, "ws", ref, nil, Opts{DryRun: true}); err == nil {
		t.Fatal("declare")
	}
	if _, err := m.Release(ctx, "ws", ref, false, Opts{}); err == nil {
		t.Fatal("release")
	}
	if _, err := m.Managed(ctx, "ws", ref.ID); err == nil {
		t.Fatal("managed")
	}
	if _, err := m.Orphans(ctx, "ws"); err == nil {
		t.Fatal("orphans")
	}
}
