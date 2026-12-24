package infra

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Managed resources: a workflow declares infrastructure with one step per
// resource ("infra.container", "infra.domain"...). Publishing the workflow
// makes the workspace match: what its steps declare is created or updated,
// and what it declared before and no longer does is let go: it keeps
// running with no owner until a person deletes it. A managed resource changes only through its workflow; attach
// hands an existing resource to a workflow (adding its step to the draft)
// and detach takes it back (removing the step).

// DeclarableKinds are the kinds a workflow step can declare.
func DeclarableKinds() []string {
	var out []string
	for _, k := range resource.Kinds() {
		if k.Declarable {
			out = append(out, k.Name)
		}
	}
	return out
}

func declarableKind(kind string) bool {
	k := resource.KindOf(kind)
	return k != nil && k.Declarable
}

// NodePrefix starts the type of the steps that declare a resource.
const NodePrefix = "infra."

// NodeParam is the step parameter that holds the resource as YAML.
const NodeParam = "resource"

// keptKinds hold data and are never deleted with their workflow.
func keptKind(kind string) bool { return kind == "volume" || kind == "secret" }

// ActReleased: a workflow stopped declaring a resource, which stays.
const ActReleased = "released"

// WorkflowRef names the workflow that declares resources.
type WorkflowRef struct {
	ID   string
	Name string
}

// Declared is a resource a workflow step declares.
type Declared struct {
	Node   string
	Object resource.Object
}

// Declarations reads the resources a graph's steps declare (disabled steps
// declare nothing).
func Declarations(g domain.Graph) ([]Declared, error) {
	var out []Declared
	seen := map[string]string{}
	for _, n := range g.Nodes {
		o, ok, err := declaredBy(n)
		if err != nil {
			return nil, domain.Invalid("graph", fmt.Sprintf("step %q %v", n.Name, err))
		}
		if !ok {
			continue
		}
		ref := o.Kind + "/" + o.Name
		if other, dup := seen[ref]; dup {
			return nil, domain.Invalid("graph", fmt.Sprintf("steps %q and %q both declare %s", other, n.Name, ref))
		}
		seen[ref] = n.Name
		out = append(out, Declared{Node: n.Name, Object: o})
	}
	return out, nil
}

// declaredBy reads the resource a step declares; false when it declares
// none. Its error completes the sentence "step X …".
func declaredBy(n domain.Node) (resource.Object, bool, error) {
	kind, ok := strings.CutPrefix(n.Type, NodePrefix)
	if !ok || n.Disabled || !declarableKind(kind) {
		return resource.Object{}, false, nil
	}
	text, _ := n.Params[NodeParam].(string)
	if strings.TrimSpace(text) == "" {
		return resource.Object{}, false, fmt.Errorf("declares no %s: write it in YAML (name: …)", kind)
	}
	objs, err := resource.DecodeAs([]byte(text), kind)
	if err != nil {
		return resource.Object{}, false, fmt.Errorf("has a %s that cannot be read: %w", kind, err)
	}
	if len(objs) != 1 || objs[0].Kind != kind {
		return resource.Object{}, false, fmt.Errorf("declares exactly one %s", kind)
	}
	o := objs[0]
	if k := resource.KindOf(kind); k != nil {
		o.Name = k.CleanName(o.Name)
	}
	// Values only written (a secret's) never live in a workflow: its
	// graph, versions and exports are read by every member.
	if k := resource.KindOf(kind); k != nil {
		for _, f := range k.Fields {
			if _, ok := o.Spec[f.Name]; ok && f.WriteOnly {
				return resource.Object{}, false, fmt.Errorf("holds a %s's %s, which is never written in a workflow; set it with %s edit %s or on the Infrastructure page", kind, f.Name, resource.Command(kind), o.Name)
			}
		}
	}
	return o, true, nil
}

// Doubt is something in a step's resource that publishing would refuse.
type Doubt struct {
	Step    string
	Field   string // "" when it is about the whole resource
	Message string
}

// Doubts reads what the steps of a graph declare the way publishing does,
// down to every field's name and type, without asking the workspace.
func Doubts(g domain.Graph) []Doubt {
	var out []Doubt
	for _, n := range g.Nodes {
		o, ok, err := declaredBy(n)
		if err != nil {
			out = append(out, Doubt{Step: n.Name, Message: err.Error()})
			continue
		}
		if !ok {
			continue
		}
		err = resource.DecodeSpec(o, resource.KindOf(o.Kind).NewSpec())
		var bad *domain.ValidationError
		if errors.As(err, &bad) {
			out = append(out, Doubt{Step: n.Name, Field: bad.Field, Message: bad.Field + ": " + bad.Message})
		} else if err != nil {
			out = append(out, Doubt{Step: n.Name, Message: err.Error()})
		}
	}
	return out
}

// Declare makes the workspace's infrastructure match what a workflow's
// steps declare (opt.DryRun: say what it would do). What the workflow no
// longer declares is let go: it stays as it is, with no owner, until
// somebody deletes it.
func (m *Manager) Declare(ctx context.Context, ws string, wf WorkflowRef, decl []Declared, opt Opts) ([]Outcome, error) {
	return m.declare(ctx, ws, wf, decl, false, opt)
}

// declare is Declare; deleteGone deletes what is no longer declared (volumes
// and secrets, which hold data, are let go all the same), domains before
// what they lead to.
func (m *Manager) declare(ctx context.Context, ws string, wf WorkflowRef, decl []Declared, deleteGone bool, opt Opts) ([]Outcome, error) {
	opt.Workflow = wf.ID
	if opt.DryRun {
		// What it would delete is gone for the checks that follow.
		ctx, _ = desk.WithPlan(ctx)
	}
	want := map[string]bool{}
	var objs []resource.Object
	node := map[string]string{}
	for _, d := range decl {
		o := d.Object
		if err := m.declarable(ctx, ws, wf, o); err != nil {
			return nil, err
		}
		want[o.Kind+"/"+o.Name] = true
		node[o.Kind+"/"+o.Name] = d.Node
		objs = append(objs, o)
	}
	out, err := m.Apply(ctx, ws, objs, opt)
	if err != nil {
		return out, err
	}
	if !opt.DryRun {
		for _, o := range objs {
			if err := m.Store.SetInfraOwner(ctx, ws, o.Kind, o.Name, wf.ID, node[o.Kind+"/"+o.Name], ""); err != nil {
				return out, err
			}
		}
	}
	held, err := m.Store.ManagedInfra(ctx, ws, wf.ID)
	if err != nil {
		return out, err
	}
	var gone []store.InfraResource
	for _, r := range held {
		if !want[r.Kind+"/"+r.Name] {
			gone = append(gone, r)
		}
	}
	sort.SliceStable(gone, func(i, j int) bool { return applyOrder(gone[i].Kind) > applyOrder(gone[j].Kind) })
	for _, r := range gone {
		o, err := m.letGo(ctx, ws, wf, r, deleteGone, opt)
		if err != nil {
			return out, fmt.Errorf("%s/%s: %w", r.Kind, r.Name, err)
		}
		out = append(out, o)
	}
	return out, nil
}

// declarable refuses to declare a resource someone else has: one made by
// hand (attach it first), another workflow's, or one that belongs to
// another resource.
func (m *Manager) declarable(ctx context.Context, ws string, wf WorkflowRef, o resource.Object) error {
	if !declarableKind(o.Kind) {
		return domain.Invalid("kind", fmt.Sprintf("a workflow does not declare a %s", o.Kind))
	}
	cur, err := m.Get(ctx, ws, o.Kind, o.Name)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case cur.Meta == nil:
		return nil
	case cur.Meta.Owner != "":
		return fmt.Errorf("%w: %s %q comes with %s; declare that instead", domain.ErrConflict, o.Kind, o.Name, cur.Meta.Owner)
	case cur.Meta.ManagedBy == nil && cur.Meta.ReleasedFrom == wf.Name && wf.Name != "":
		return nil // its own step came back
	case cur.Meta.ManagedBy == nil:
		return fmt.Errorf("%w: %s %q already exists and no workflow manages it: attach it to %q first (%s attach %s --workflow %q) or give the step another name",
			domain.ErrConflict, o.Kind, o.Name, wf.Name, resource.Command(o.Kind), o.Name, wf.Name)
	case cur.Meta.ManagedBy.Workflow != wf.ID:
		return fmt.Errorf("%w: %s %q is managed by the workflow %q", domain.ErrConflict, o.Kind, o.Name, m.workflowName(ctx, ws, cur.Meta.ManagedBy.Workflow))
	}
	return nil
}

// letGo leaves a resource its workflow no longer declares with no owner, or
// deletes it (never a volume or a secret).
func (m *Manager) letGo(ctx context.Context, ws string, wf WorkflowRef, r store.InfraResource, deleteIt bool, opt Opts) (Outcome, error) {
	k := resource.KindOf(r.Kind)
	if k == nil {
		return Outcome{}, domain.Invalid("kind", "unknown kind "+r.Kind)
	}
	if !deleteIt || keptKind(r.Kind) {
		// A container on a server with no engine cannot be looked at: it stays.
		if _, err := m.Get(ctx, ws, r.Kind, r.Name); errors.Is(err, domain.ErrNotFound) {
			return m.forget(ctx, ws, *k, r.Name, opt), nil
		}
		if !opt.DryRun {
			if err := m.Store.SetInfraOwner(ctx, ws, r.Kind, r.Name, "", "", wf.Name); err != nil {
				return Outcome{}, err
			}
		}
		return released(*k, r.Name, opt), nil
	}
	o, err := m.Delete(ctx, ws, r.Kind, r.Name, opt)
	if err == nil && opt.DryRun {
		desk.Drop(ctx, r.Kind, r.Name)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return m.forget(ctx, ws, *k, r.Name, opt), nil
	}
	return o, err
}

// forget drops what is known of a resource that is gone already.
func (m *Manager) forget(ctx context.Context, ws string, k resource.Kind, name string, opt Opts) Outcome {
	if !opt.DryRun {
		_ = m.Store.DeleteInfraResource(ctx, ws, k.Name, name)
	}
	return desk.Done(k, resource.Object{Kind: k.Name, Name: name}, ActDeleted, nil, opt)
}

func released(k resource.Kind, name string, opt Opts) Outcome {
	verb := "stays as it is, with no owner"
	if opt.DryRun {
		verb = "would stay as it is, with no owner"
	}
	return Outcome{Kind: k.Name, Name: name, Action: ActReleased, DryRun: opt.DryRun,
		Message: fmt.Sprintf("%s %q %s (%s delete %s deletes it)", k.Name, name, verb, resource.Command(k.Name), name)}
}

// Release lets every resource of a deleted workflow go (keep) or deletes
// them, except volumes and secrets, which are always kept.
func (m *Manager) Release(ctx context.Context, ws string, wf WorkflowRef, deleteThem bool, opt Opts) ([]Outcome, error) {
	if !deleteThem {
		held, err := m.Store.ManagedInfra(ctx, ws, wf.ID)
		if err != nil {
			return nil, err
		}
		var out []Outcome
		for _, r := range held {
			k := resource.KindOf(r.Kind)
			if k == nil {
				continue
			}
			if !opt.DryRun {
				if err := m.Store.SetInfraOwner(ctx, ws, r.Kind, r.Name, "", "", wf.Name); err != nil {
					return out, err
				}
			}
			out = append(out, released(*k, r.Name, opt))
		}
		return out, nil
	}
	// Every deletion is checked before the first is made: all or nothing.
	if !opt.DryRun {
		dry := opt
		dry.DryRun = true
		if out, err := m.declare(ctx, ws, wf, nil, true, dry); err != nil {
			return out, err
		}
	}
	return m.declare(ctx, ws, wf, nil, true, opt)
}

// TurnOff stops a container a workflow has let go. It still counts as the
// one nobody has taken since: turning it off came with letting it go.
func (m *Manager) TurnOff(ctx context.Context, ws string, wf WorkflowRef, name string, opt Opts) error {
	if _, err := m.Act(ctx, ws, "container", name, "stop", nil, opt); err != nil {
		return err
	}
	return m.Store.SetInfraOwner(ctx, ws, "container", name, "", "", wf.Name)
}

// Managed lists what a workflow declares.
func (m *Manager) Managed(ctx context.Context, ws, workflowID string) ([]resource.Object, error) {
	held, err := m.Store.ManagedInfra(ctx, ws, workflowID)
	if err != nil {
		return nil, err
	}
	return m.objectsOf(ctx, ws, held), nil
}

// Orphans lists what workflows let go and nobody has taken since.
func (m *Manager) Orphans(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := m.Store.ReleasedInfra(ctx, ws)
	if err != nil {
		return nil, err
	}
	return m.objectsOf(ctx, ws, rows), nil
}

func (m *Manager) objectsOf(ctx context.Context, ws string, rows []store.InfraResource) []resource.Object {
	var out []resource.Object
	for _, r := range rows {
		o, err := m.Get(ctx, ws, r.Kind, r.Name)
		if err != nil {
			continue // gone in the meantime
		}
		out = append(out, o)
	}
	return out
}

// Attach hands an existing resource to a workflow: the workflow's draft
// gets a step that declares it as it is now, and from then on it changes
// only through that workflow (once published; until then the step is in
// the draft and the resource is already the workflow's).
func (m *Manager) Attach(ctx context.Context, ws, kind, name, workflowID string, opt Opts) (string, error) {
	if !declarableKind(kind) {
		return "", domain.Invalid("kind", fmt.Sprintf("a workflow does not declare a %s", kind))
	}
	wf, err := m.Store.Workflow(ctx, ws, workflowID)
	if err != nil {
		return "", err
	}
	cur, err := m.Get(ctx, ws, kind, name)
	if err != nil {
		return "", err
	}
	if cur.Meta != nil && cur.Meta.Owner != "" {
		return "", fmt.Errorf("%w: %s %q comes with %s; attach that instead", domain.ErrConflict, kind, name, cur.Meta.Owner)
	}
	if cur.Meta != nil && cur.Meta.ManagedBy != nil {
		if cur.Meta.ManagedBy.Workflow == wf.ID {
			return cur.Meta.ManagedBy.Node, nil
		}
		return "", fmt.Errorf("%w: %s %q is managed by the workflow %q; detach it there first", domain.ErrConflict, kind, name, m.workflowName(ctx, ws, cur.Meta.ManagedBy.Workflow))
	}
	text, err := resource.EncodeYAML(withoutKind(cur.Clean()))
	if err != nil {
		return "", err
	}
	g := wf.Graph.Clone()
	step := uniqueStepName(g, titleOf(kind)+" "+name)
	g.Nodes = append(g.Nodes, domain.Node{ID: domain.NewID(), Type: NodePrefix + kind, Name: step,
		Params: map[string]any{NodeParam: string(text)}, Position: freeSpot(g)})
	if opt.DryRun {
		return step, nil
	}
	if _, err := m.Store.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, g); err != nil {
		return "", err
	}
	return step, m.Store.SetInfraOwner(ctx, ws, kind, name, wf.ID, step, "")
}

// Detach takes a resource back from its workflow: it keeps running, made
// by hand from now on, and its step leaves the workflow's draft.
func (m *Manager) Detach(ctx context.Context, ws, kind, name string, opt Opts) (string, error) {
	cur, err := m.Get(ctx, ws, kind, name)
	if err != nil {
		return "", err
	}
	if cur.Meta == nil || cur.Meta.ManagedBy == nil {
		if cur.Meta != nil && cur.Meta.ReleasedFrom != "" {
			// Let go already: taking it is enough.
			if !opt.DryRun {
				return "", m.Store.SetInfraOwner(ctx, ws, kind, name, "", "", "")
			}
			return "", nil
		}
		return "", domain.Invalid("name", fmt.Sprintf("no workflow manages %s %q", kind, name))
	}
	mb := cur.Meta.ManagedBy
	if opt.DryRun {
		return mb.WorkflowName, nil
	}
	if wf, err := m.Store.Workflow(ctx, ws, mb.Workflow); err == nil {
		g := wf.Graph.Clone()
		g.Nodes = slices.DeleteFunc(g.Nodes, func(n domain.Node) bool {
			if n.Type != NodePrefix+kind {
				return false
			}
			text, _ := n.Params[NodeParam].(string)
			objs, err := resource.DecodeAs([]byte(text), kind)
			return err == nil && len(objs) == 1 && objs[0].Name == name
		})
		g.Edges = slices.DeleteFunc(g.Edges, func(e domain.Edge) bool { return !hasNode(g, e.Source) || !hasNode(g, e.Target) })
		if len(g.Nodes) != len(wf.Graph.Nodes) {
			if _, err := m.Store.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, g); err != nil {
				return "", err
			}
		}
	}
	return mb.WorkflowName, m.Store.SetInfraOwner(ctx, ws, kind, name, "", "", "")
}

func hasNode(g domain.Graph, id string) bool {
	return slices.ContainsFunc(g.Nodes, func(n domain.Node) bool { return n.ID == id })
}

func withoutKind(o resource.Object) resource.Object {
	o.Kind = ""
	return o
}

func titleOf(kind string) string {
	if k := resource.KindOf(kind); k != nil && k.Title != "" {
		return k.Title
	}
	return kind
}

func uniqueStepName(g domain.Graph, base string) string {
	name := base
	for i := 2; slices.ContainsFunc(g.Nodes, func(n domain.Node) bool { return n.Name == name }); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

// freeSpot is below the lowest step of the canvas.
func freeSpot(g domain.Graph) domain.Position {
	p := domain.Position{X: 0, Y: 0}
	for i, n := range g.Nodes {
		if i == 0 || n.Position.Y >= p.Y {
			p = domain.Position{X: n.Position.X, Y: n.Position.Y + domain.LayoutRow}
		}
	}
	return p
}

// workflowName names a workflow of the workspace (its id when it is gone).
func (m *Manager) workflowName(ctx context.Context, ws, id string) string {
	if wf, err := m.Store.Workflow(ctx, ws, id); err == nil {
		return wf.Name
	}
	return id
}
