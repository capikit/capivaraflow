package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/store"
)

// objSetup is setup with a vault for secrets.
func objSetup(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	m, st := setup(t)
	v, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), st)
	if err != nil {
		t.Fatal(err)
	}
	m.Vault = v
	return m, st
}

func objOf(kind, name string, spec map[string]any) resource.Object {
	if spec == nil {
		spec = map[string]any{}
	}
	return resource.Object{Kind: kind, Name: name, Spec: spec}
}

func mustOutcome(t *testing.T, o Outcome, err error, action string) Outcome {
	t.Helper()
	if err != nil {
		t.Fatalf("want %s, got error %v", action, err)
	}
	if o.Action != action {
		t.Fatalf("want %s, got %+v", action, o)
	}
	return o
}

func changedFields(o Outcome) []string {
	var out []string
	for _, c := range o.Changes {
		out = append(out, c.Field)
	}
	return out
}

func TestObjectsUnknownKind(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.List(ctx, "ws", "nope", ""); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "volume") {
		t.Errorf("list: %v", err)
	}
	if _, err := m.Get(ctx, "ws", "nope", "x"); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("get: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("nope", "x", nil), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("create: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "nope", "x", resource.Object{}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("edit: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "nope", "x", Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("delete: %v", err)
	}
	if _, err := m.Act(ctx, "ws", "nope", "x", "run", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("act: %v", err)
	}
	if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("nope", "x", nil)}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.HasPrefix(err.Error(), "nope/x: ") {
		t.Errorf("apply: %v", err)
	}
	if _, err := m.Export(ctx, "ws", "nope", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("export: %v", err)
	}
	// A plural or capitalised kind is the same kind.
	if _, err := m.List(ctx, "ws", "Volumes", ""); err != nil {
		t.Errorf("plural kind: %v", err)
	}
}

func TestCreateChecksObject(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		obj  resource.Object
	}{
		{"bad name", objOf("config", "Bad_Name", nil)},
		{"empty name", objOf("config", "  ", nil)},
		{"bad labels", resource.Object{Kind: "config", Name: "web", Labels: map[string]string{"bad key!": "x"}}},
		{"unknown field", objOf("config", "web", map[string]any{"nope": 1})},
		{"wrong type", objOf("volume", "data", map[string]any{"sizeMb": "big"})},
		{"bad image name", objOf("image", "Not An Image", nil)},
	} {
		if _, err := m.Create(ctx, "ws", tc.obj, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if list, _ := m.List(ctx, "ws", "config", ""); len(list) != 0 {
		t.Fatalf("a refused create stored something: %+v", list)
	}
	// Status and meta sent by the client are the server's to say.
	o := objOf("config", " web ", map[string]any{"data": map[string]any{"A": "1"}})
	o.Status = &resource.Status{State: "ready"}
	o.Meta = &resource.Meta{Owner: "deployment/x"}
	out, err := m.Create(ctx, "ws", o, Opts{UserID: "u1"})
	mustOutcome(t, out, err, ActCreated)
	if out.Name != "web" || out.Message != `config "web" created` || out.Kind != "config" {
		t.Fatalf("outcome: %+v", out)
	}
	got, err := m.Get(ctx, "ws", "config", "web")
	if err != nil || got.Meta.Owner != "" || got.Meta.CreatedBy != "u1" || got.Status.State != resource.StateIdle {
		t.Fatalf("get: %+v %+v %v", got.Meta, got.Status, err)
	}
	if _, err := m.Create(ctx, "ws", objOf("config", "web", nil), Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("create twice: %v", err)
	}
}

func TestEditMergesAndDeletes(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	o := objOf("config", "web", map[string]any{"data": map[string]any{"A": "1", "B": "2"}})
	o.Labels = map[string]string{"tier": "web"}
	if _, err := m.Create(ctx, "ws", o, Opts{}); err != nil {
		t.Fatal(err)
	}

	// A field left out keeps its value; a key set to null is removed.
	out, err := m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"data": map[string]any{"B": nil, "C": "3"}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if f := changedFields(out); strings.Join(f, ",") != "data.B,data.C" {
		t.Fatalf("changes: %v", f)
	}
	got, _ := m.Get(ctx, "ws", "config", "web")
	data, _ := got.Spec["data"].(map[string]any)
	if data["A"] != "1" || data["C"] != "3" || data["B"] != nil || got.Labels["tier"] != "web" {
		t.Fatalf("after edit: %+v %v", got.Spec, got.Labels)
	}
	if got.Meta.Version != 2 {
		t.Fatalf("version: %d", got.Meta.Version)
	}

	// The same edit again changes nothing.
	out, err = m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"data": map[string]any{"C": "3"}}}, Opts{})
	mustOutcome(t, out, err, ActUnchanged)
	if out.Message != `config "web" unchanged` {
		t.Fatalf("message: %q", out.Message)
	}

	// Labels merge like fields: an empty value removes one.
	out, err = m.Edit(ctx, "ws", "config", "web", resource.Object{Labels: map[string]string{"team": "a", "tier": ""}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if f := changedFields(out); strings.Join(f, ",") != "labels" {
		t.Fatalf("changes: %v", f)
	}
	if got, _ := m.Get(ctx, "ws", "config", "web"); got.Labels["team"] != "a" || got.Labels["tier"] != "" {
		t.Fatalf("labels: %v", got.Labels)
	}

	// A dry run says what would change and changes nothing.
	out, err = m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"data": nil}}, Opts{DryRun: true})
	mustOutcome(t, out, err, ActUpdated)
	if !out.DryRun || out.Message != `config "web" would be updated` {
		t.Fatalf("dry run: %+v", out)
	}
	if got, _ := m.Get(ctx, "ws", "config", "web"); got.Spec["data"] == nil {
		t.Fatal("a dry run changed the config")
	}

	// A field set to null goes back to its default.
	out, err = m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"data": nil}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "config", "web"); got.Spec["data"] != nil {
		t.Fatalf("data kept: %+v", got.Spec)
	}

	// An edit that breaks the spec is refused.
	if _, err := m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"nope": true}}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad edit: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "config", "missing", resource.Object{}, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("edit missing: %v", err)
	}

	// Delete: a dry run keeps it.
	out, err = m.Delete(ctx, "ws", "config", "web", Opts{DryRun: true})
	mustOutcome(t, out, err, ActDeleted)
	if out.Message != `config "web" would be deleted` {
		t.Fatalf("message: %q", out.Message)
	}
	if _, err := m.Get(ctx, "ws", "config", "web"); err != nil {
		t.Fatalf("a dry run deleted it: %v", err)
	}
	out, err = m.Delete(ctx, "ws", "config", "web", Opts{})
	mustOutcome(t, out, err, ActDeleted)
	if _, err := m.Get(ctx, "ws", "config", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "config", "web", Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestObjectsProjects(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	p := &domain.Project{WorkspaceID: "ws", Name: "Infra"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	a := objOf("volume", "a", nil)
	a.Project = "infra" // by name, any case
	if _, err := m.Create(ctx, "ws", a, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "b", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	bad := objOf("volume", "c", nil)
	bad.Project = "nope"
	if _, err := m.Create(ctx, "ws", bad, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := m.Create(ctx, "ws", bad, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project, dry run: %v", err)
	}

	list, err := m.List(ctx, "ws", "volume", p.ID)
	if err != nil || len(list) != 1 || list[0].Name != "a" || list[0].Project != "Infra" || list[0].Kind != "volume" {
		t.Fatalf("by project: %+v %v", list, err)
	}
	if list, _ := m.List(ctx, "ws", "volume", ""); len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("every project, by name: %+v", list)
	}
	if _, err := m.List(ctx, "ws", "volume", "nope"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project filter: %v", err)
	}

	// Moving is an edit of project; "none" takes it out.
	out, err := m.Edit(ctx, "ws", "volume", "b", resource.Object{Project: "Infra"}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if c := out.Changes; len(c) != 1 || c[0].Field != "project" || c[0].Before != "" || c[0].After != "Infra" {
		t.Fatalf("changes: %+v", c)
	}
	if list, _ := m.List(ctx, "ws", "volume", p.ID); len(list) != 2 {
		t.Fatalf("moved: %+v", list)
	}
	out, err = m.Edit(ctx, "ws", "volume", "b", resource.Object{Project: "none"}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "volume", "b"); got.Project != "" {
		t.Fatalf("project: %q", got.Project)
	}

	// A new resource that names no project goes into the context's.
	if _, err := m.Create(WithProject(ctx, p.ID), "ws", objOf("config", "c", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "config", "c"); got.Project != "Infra" {
		t.Fatalf("context project: %q", got.Project)
	}
}

func TestApplyOrderMergeAndUnchanged(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	job := objOf("job", "backup", map[string]any{"image": "alpine:3", "volumes": []any{"data:/data"}})
	vol := objOf("volume", "data", map[string]any{"sizeMb": 100})
	cfg := objOf("config", "app", map[string]any{"data": map[string]any{"A": "1"}})
	cfg.Labels = map[string]string{"tier": "web"}

	// The job comes first in the file but needs the volume: the volume is
	// made first.
	outs, err := m.Apply(ctx, "ws", []resource.Object{job, vol, cfg}, Opts{UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, o := range outs {
		order = append(order, o.Kind+"/"+o.Name+"="+o.Action)
	}
	if strings.Join(order, " ") != "volume/data=created config/app=created job/backup=created" {
		t.Fatalf("order: %v", order)
	}

	// The same file again changes nothing.
	outs, err = m.Apply(ctx, "ws", []resource.Object{job, vol, cfg}, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if o.Action != ActUnchanged {
			t.Fatalf("second apply: %+v", o)
		}
	}

	// What a file leaves out keeps its value (labels, other keys).
	outs, err = m.Apply(ctx, "ws", []resource.Object{objOf("config", "app", map[string]any{"data": map[string]any{"B": "2"}})}, Opts{})
	if err != nil || len(outs) != 1 || outs[0].Action != ActUpdated {
		t.Fatalf("merge apply: %+v %v", outs, err)
	}
	got, _ := m.Get(ctx, "ws", "config", "app")
	data, _ := got.Spec["data"].(map[string]any)
	if data["A"] != "1" || data["B"] != "2" || got.Labels["tier"] != "web" {
		t.Fatalf("merged: %+v %v", got.Spec, got.Labels)
	}

	// The first error stops, with what was done before it.
	outs, err = m.Apply(ctx, "ws", []resource.Object{objOf("config", "ok", nil), objOf("config", "Bad", nil), objOf("config", "after", nil)}, Opts{})
	if err == nil || !strings.HasPrefix(err.Error(), "config/Bad: ") || len(outs) != 1 || outs[0].Name != "ok" {
		t.Fatalf("stop on error: %+v %v", outs, err)
	}
	if _, err := m.Get(ctx, "ws", "config", "after"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("applied after the error: %v", err)
	}

	// An applied change that breaks an existing object is refused.
	if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("volume", "data", map[string]any{"nope": 1})}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad apply: %v", err)
	}
}

func TestApplyOrder(t *testing.T) {
	want := map[string]int{"network": 0, "Volume": 0, "secret": 0, "config": 0, "image": 1, "build": 1,
		"pod": 2, "deployment": 2, "job": 2, "service": 3, "route": 4}
	for k, n := range want {
		if got := applyOrder(k); got != n {
			t.Errorf("%s: %d, want %d", k, got, n)
		}
	}
}

func TestDiffChangesNothing(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	outs, err := m.Diff(ctx, "ws", []resource.Object{
		objOf("config", "a", map[string]any{"data": map[string]any{"K": "v"}}),
		objOf("secret", "s", map[string]any{"data": map[string]any{"K": "v"}}),
		objOf("volume", "v", nil),
		objOf("network", "back", nil),
	})
	if err != nil || len(outs) != 4 {
		t.Fatalf("diff: %+v %v", outs, err)
	}
	for _, o := range outs {
		if o.Action != ActCreated || !o.DryRun || !strings.Contains(o.Message, "would be created") {
			t.Errorf("outcome: %+v", o)
		}
	}
	for _, k := range []string{"config", "secret", "volume"} {
		if list, _ := m.List(ctx, "ws", k, ""); len(list) != 0 {
			t.Errorf("diff stored a %s: %+v", k, list)
		}
	}
	if list, _ := m.List(ctx, "ws", "network", ""); len(list) != 1 {
		t.Errorf("diff stored a network: %+v", list)
	}

	// On an existing config it lists the changes.
	if _, err := m.Create(ctx, "ws", objOf("config", "a", map[string]any{"data": map[string]any{"K": "v"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	outs, err = m.Diff(ctx, "ws", []resource.Object{objOf("config", "a", map[string]any{"data": map[string]any{"K": "w"}})})
	if err != nil || len(outs) != 1 || outs[0].Action != ActUpdated || len(outs[0].Changes) != 1 ||
		outs[0].Changes[0].Before != "v" || outs[0].Changes[0].After != "w" {
		t.Fatalf("diff of a change: %+v %v", outs, err)
	}
	if got, _ := m.Get(ctx, "ws", "config", "a"); got.Spec["data"].(map[string]any)["K"] != "v" {
		t.Fatal("diff changed the config")
	}
}

func TestManagedResources(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	r, _ := st.InfraResource(ctx, "ws", "volume", "data")
	r.ManagedWorkflow, r.ManagedNode = "wf1", "node1"
	if _, _, err := st.SaveInfraResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "volume", "data")
	if got.Meta.ManagedBy == nil || got.Meta.ManagedBy.Workflow != "wf1" || got.Meta.ManagedBy.Node != "node1" {
		t.Fatalf("managed by: %+v", got.Meta)
	}
	change := resource.Object{Spec: map[string]any{"sizeMb": 5}}
	if _, err := m.Edit(ctx, "ws", "volume", "data", change, Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "wf1") {
		t.Fatalf("edit from elsewhere: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "volume", "data", change, Opts{Workflow: "wf2"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("edit from another workflow: %v", err)
	}
	if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("volume", "data", map[string]any{"sizeMb": 5})}, Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("apply from elsewhere: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "volume", "data", Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("delete from elsewhere: %v", err)
	}
	out, err := m.Edit(ctx, "ws", "volume", "data", change, Opts{Workflow: "wf1"})
	mustOutcome(t, out, err, ActUpdated)
	// The managing workflow is kept across its own change.
	if got, _ := m.Get(ctx, "ws", "volume", "data"); got.Meta.ManagedBy == nil || got.Spec["sizeMb"] == nil {
		t.Fatalf("after managed edit: %+v %+v", got.Meta, got.Spec)
	}
	out, err = m.Delete(ctx, "ws", "volume", "data", Opts{Workflow: "wf1"})
	mustOutcome(t, out, err, ActDeleted)
}

func TestKindsWithoutEdit(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("network", "back", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Edit(ctx, "ws", "network", "back", resource.Object{Labels: map[string]string{"a": "b"}}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("edit a network: %v", err)
	}
	outs, err := m.Apply(ctx, "ws", []resource.Object{objOf("network", "back", nil)}, Opts{})
	if err != nil || len(outs) != 1 || outs[0].Action != ActUnchanged {
		t.Fatalf("apply the same network: %+v %v", outs, err)
	}
	n := objOf("network", "back", nil)
	n.Labels = map[string]string{"a": "b"}
	if _, err := m.Apply(ctx, "ws", []resource.Object{n}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatalf("apply a changed network: %v", err)
	}
}

func TestLabelsOfKindsWithTheirOwnTable(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	// Without labels, a job leaves no row in the generic table.
	if _, err := m.Create(ctx, "ws", objOf("job", "plain", map[string]any{"image": "alpine:3"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InfraResource(ctx, "ws", "job", "plain"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("row for a job without labels: %v", err)
	}
	j := objOf("job", "backup", map[string]any{"image": "alpine:3"})
	j.Labels = map[string]string{"team": "ops"}
	if _, err := m.Create(ctx, "ws", j, Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	r, err := st.InfraResource(ctx, "ws", "job", "backup")
	if err != nil || r.Labels["team"] != "ops" || r.CreatedBy != "u1" {
		t.Fatalf("meta row: %+v %v", r, err)
	}
	got, _ := m.Get(ctx, "ws", "job", "backup")
	if got.Labels["team"] != "ops" {
		t.Fatalf("labels: %v", got.Labels)
	}
	out, err := m.Edit(ctx, "ws", "job", "backup", resource.Object{Labels: map[string]string{"team": ""}}, Opts{UserID: "u2"})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "job", "backup"); len(got.Labels) != 0 {
		t.Fatalf("labels after clearing: %v", got.Labels)
	}
	if r, _ := st.InfraResource(ctx, "ws", "job", "backup"); r.CreatedBy != "u1" {
		t.Fatalf("creator changed: %+v", r)
	}
	// An owner kept there shows in the object.
	r, _ = st.InfraResource(ctx, "ws", "job", "backup")
	r.Owner = "deployment/api"
	if _, _, err := st.SaveInfraResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "job", "backup"); got.Meta.Owner != "deployment/api" {
		t.Fatalf("owner: %+v", got.Meta)
	}
	// Deleting the job removes its row.
	if _, err := m.Delete(ctx, "ws", "job", "backup", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InfraResource(ctx, "ws", "job", "backup"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("meta row left: %v", err)
	}
	// A job whose row is already gone deletes fine.
	if _, err := m.Delete(ctx, "ws", "job", "plain", Opts{}); err != nil {
		t.Fatal(err)
	}
}

func TestActChecksActionAndArgs(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("job", "backup", map[string]any{"image": "alpine:3"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	_, err := m.Act(ctx, "ws", "job", "backup", "explode", nil, Opts{})
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "run, runs, stop, logs, events") {
		t.Fatalf("unknown action: %v", err)
	}
	if _, err := m.Act(ctx, "ws", "job", "backup", "run", map[string]any{"x": 1}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "it takes none") {
		t.Fatalf("arg of an action with none: %v", err)
	}
	if _, err := m.Act(ctx, "ws", "job", "backup", "logs", map[string]any{"x": 1}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "it takes run, follow, tail") {
		t.Fatalf("unknown arg: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{nil, {"path": nil}, {"path": ""}} {
		if _, err := m.Act(ctx, "ws", "volume", "data", "read", args, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "read needs path") {
			t.Fatalf("missing arg %v: %v", args, err)
		}
	}
	if _, err := m.Act(ctx, "ws", "job", "missing", "runs", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("act on a missing job: %v", err)
	}
}

func TestExport(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Export(ctx, "ws", "config", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("export of nothing: %v", err)
	}
	cfg := objOf("config", "app", map[string]any{"data": map[string]any{"MODE": "prod"}})
	cfg.Labels = map[string]string{"tier": "web"}
	for _, o := range []resource.Object{
		cfg,
		objOf("secret", "db", map[string]any{"data": map[string]any{"PASSWORD": "hunter2"}}),
		objOf("volume", "data", nil),
		objOf("job", "backup", map[string]any{"image": "alpine:3"}),
	} {
		if _, err := m.Create(ctx, "ws", o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	// A volume a deployment owns goes away with it: not exported.
	if _, _, err := st.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "owned", Ref: "x", Owner: "deployment/api"}); err != nil {
		t.Fatal(err)
	}
	b, err := m.Export(ctx, "ws", "", "")
	if err != nil {
		t.Fatal(err)
	}
	y := string(b)
	for _, want := range []string{"kind: config", "name: app", "MODE: prod", "tier: web", "kind: secret", "name: db", "kind: volume", "name: data", "kind: job", "name: backup"} {
		if !strings.Contains(y, want) {
			t.Errorf("export misses %q:\n%s", want, y)
		}
	}
	for _, not := range []string{"hunter2", "PASSWORD", "owned", "status", "meta", "createdAt"} {
		if strings.Contains(y, not) {
			t.Errorf("export has %q:\n%s", not, y)
		}
	}
	objs, err := resource.Decode(b)
	if err != nil || len(objs) != 5 { // and the default network, which always exists
		t.Fatalf("export does not decode: %v %v", objs, err)
	}

	b, err = m.Export(ctx, "ws", "configs", "app")
	if err != nil || !strings.Contains(string(b), "name: app") || strings.Contains(string(b), "volume") {
		t.Fatalf("export one: %s %v", b, err)
	}
	if _, err := m.Export(ctx, "ws", "config", "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("export a missing one: %v", err)
	}
	if b, err := m.Export(ctx, "ws", "volume", ""); err != nil || strings.Contains(string(b), "owned") {
		t.Fatalf("export of a kind: %s %v", b, err)
	}
	// Services are not made by hand: nothing to export of them.
	if _, err := m.Export(ctx, "ws", "service", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("export services: %v", err)
	}
}

func TestArgHelpers(t *testing.T) {
	args := map[string]any{"s": "x", "num": json.Number("42"), "f": 3.9, "i": 7, "i64": int64(8), "str": "12", "bad": "x1",
		"b": true, "bs": "yes", "bf": "no", "other": []int{1}}
	for k, want := range map[string]string{"s": "x", "nil": "", "num": "42", "i": "7", "f": "3.9"} {
		if got := desk.ArgString(args, k); got != want {
			t.Errorf("argString %s = %q, want %q", k, got, want)
		}
	}
	for k, want := range map[string]int{"f": 3, "i": 7, "i64": 8, "num": 42, "str": 12, "bad": 0, "b": 0, "nil": 0} {
		if got := desk.ArgInt(args, k); got != want {
			t.Errorf("argInt %s = %d, want %d", k, got, want)
		}
	}
	for k, want := range map[string]bool{"b": true, "bs": true, "bf": false, "i": false, "nil": false} {
		if got := desk.ArgBool(args, k); got != want {
			t.Errorf("argBool %s = %v, want %v", k, got, want)
		}
	}
	if desk.ArgBool(map[string]any{"x": "1"}, "x") != true || desk.ArgBool(map[string]any{"x": "true"}, "x") != true {
		t.Error("argBool of 1/true")
	}
}

func TestSameLabelsAndHideWriteOnly(t *testing.T) {
	if !sameLabels(nil, map[string]string{}) || sameLabels(map[string]string{"a": "1"}, map[string]string{"b": "1"}) ||
		sameLabels(map[string]string{"a": "1"}, map[string]string{"a": "2"}) || sameLabels(nil, map[string]string{"a": "1"}) {
		t.Error("sameLabels")
	}
	k := resource.KindOf("secret")
	ch := hideWriteOnly(*k, []resource.Change{{Field: "data.A", Before: "x"}, {Field: "data.B", After: "y"}, {Field: "data.C", Before: "1", After: "2"}})
	if ch[0].Before != "(hidden)" || ch[0].After != nil || ch[1].Before != nil || ch[1].After != "(hidden)" || ch[2].Before != "(hidden)" || ch[2].After != "(hidden)" {
		t.Errorf("hidden: %+v", ch)
	}
	cfg := resource.KindOf("config")
	if ch := hideWriteOnly(*cfg, []resource.Change{{Field: "data.A", Before: "x"}}); ch[0].Before != "x" {
		t.Errorf("config values hidden: %+v", ch)
	}
}

// The service a deployment or pod comes with is not deleted by hand, nor
// exported.
func TestServiceIsNotDeletedByHand(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Orch = orchestrator.New(st, nil, quietLog())
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "api", Image: "nginx:1", Replicas: 1,
		Ports: []domain.ServicePort{{Target: 8080}}}); err != nil {
		t.Fatal(err)
	}
	_, err := m.Delete(ctx, "ws", "service", "api", Opts{})
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "goes away with deployment/api") {
		t.Fatalf("delete a service: %v", err)
	}
	if b, err := m.Export(ctx, "ws", "", ""); err != nil || strings.Contains(string(b), "kind: service") {
		t.Fatalf("export with a service: %s %v", b, err)
	}
}

func TestObjectsContextProjectAndClosedStore(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	// The context names a project that is not the workspace's.
	for _, kind := range []string{"volume", "config", "secret", "network"} {
		if _, err := m.Create(WithProject(ctx, "bogus"), "ws", objOf(kind, "x", nil), Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s in a bogus context project: %v", kind, err)
		}
	}
	st.Close()
	if _, err := m.Export(ctx, "ws", "", ""); err == nil {
		t.Fatal("export on a closed store")
	}
	if _, err := m.Create(ctx, "ws", objOf("config", "x", nil), Opts{}); err == nil {
		t.Fatal("create on a closed store")
	}
	if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("job", "x", nil)}, Opts{}); err == nil {
		t.Fatal("apply on a closed store")
	}
}
