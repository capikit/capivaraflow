package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// The verbs every kind takes: list, show, create, edit, delete, apply and
// diff, the same whoever asks (the REST API, which the CLI, the web
// interface, MCP and the assistant use). Each kind's own code (kind_*.go)
// only converts between its spec and what runs it.

// Opts are the options of a change.
type Opts struct {
	// DryRun checks the change and says what it would do, changing nothing.
	DryRun bool
	// UserID is who asks (kept as the creator of what is created).
	UserID string
	// Workflow is the workflow applying the change (a managed resource
	// may only be changed by its own workflow).
	Workflow string
	// Admin: an instance administrator asks (removing images, which every
	// workspace shares).
	Admin bool
}

// Outcome is what a change did (or, in a dry run, would do).
type Outcome struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Action  string            `json:"action"` // created | updated | unchanged | deleted
	DryRun  bool              `json:"dryRun,omitempty"`
	Changes []resource.Change `json:"changes,omitempty"`
	Message string            `json:"message"`
	Object  *resource.Object  `json:"object,omitempty"`
}

// Outcome actions.
const (
	ActCreated   = "created"
	ActUpdated   = "updated"
	ActUnchanged = "unchanged"
	ActDeleted   = "deleted"
)

// kindOps is one kind's part.
type kindOps interface {
	// list returns the workspace's objects of the kind, with status.
	list(ctx context.Context, ws string) ([]resource.Object, error)
	// get returns one, with status; domain.ErrNotFound when it is not there.
	get(ctx context.Context, ws, name string) (resource.Object, error)
	// save checks obj (the whole desired spec) and, unless dry, stores it
	// and makes it so. cur is the object as it is (nil when new).
	save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error
	// remove deletes it and what it owns.
	remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error
}

// comparer lets a kind compare by something else than its spec (a secret
// compares by fingerprints of its values).
type comparer interface {
	comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error)
}

// actor is a kind with actions.
type actor interface {
	act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error)
}

func (m *Manager) ops(kind string) (kindOps, *resource.Kind, error) {
	k := resource.KindOf(kind)
	if k == nil {
		return nil, nil, domain.Invalid("kind", fmt.Sprintf("unknown kind %q; use one of %s", kind, strings.Join(resource.KindNames(), ", ")))
	}
	switch k.Name {
	case "pod":
		return podKind{m}, k, nil
	case "deployment":
		return deploymentKind{m}, k, nil
	case "service":
		return serviceKind{m}, k, nil
	case "route":
		return routeKind{m}, k, nil
	case "job":
		return jobKind{m}, k, nil
	case "volume":
		return volumeKind{m}, k, nil
	case "secret":
		return secretKind{m}, k, nil
	case "config":
		return configKind{m}, k, nil
	case "network":
		return networkKind{m}, k, nil
	case "addresses":
		return addressesKind{m}, k, nil
	case "firewall":
		return firewallKind{m}, k, nil
	case "domain":
		return domainKind{m}, k, nil
	case "image":
		return imageKind{m}, k, nil
	case "build":
		return buildKind{m}, k, nil
	}
	return nil, nil, fmt.Errorf("kind %q has no implementation", k.Name)
}

// NoProject, as List's project, keeps what is in no project.
const NoProject = "none"

// List lists a workspace's objects of a kind; project filters by project
// id ("" lists them all, NoProject what is in none).
func (m *Manager) List(ctx context.Context, ws, kind, project string) ([]resource.Object, error) {
	ops, k, err := m.ops(kind)
	if err != nil {
		return nil, err
	}
	list, err := ops.list(ctx, ws)
	if err != nil {
		return nil, err
	}
	pname := ""
	if project != "" && project != NoProject {
		if pname = m.ProjectName(ctx, ws, project); pname == "" {
			return nil, domain.Invalid("project", "unknown project")
		}
	}
	out := list[:0]
	for _, o := range list {
		if (pname != "" && o.Project != pname) || (project == NoProject && o.Project != "") {
			continue
		}
		out = append(out, m.withMeta(ctx, ws, *k, o))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get shows one object.
func (m *Manager) Get(ctx context.Context, ws, kind, name string) (resource.Object, error) {
	ops, k, err := m.ops(kind)
	if err != nil {
		return resource.Object{}, err
	}
	o, err := ops.get(ctx, ws, name)
	if err != nil {
		return o, err
	}
	return m.withMeta(ctx, ws, *k, o), nil
}

// withMeta adds the labels and owner kept in the generic table, and hides
// what is only written.
func (m *Manager) withMeta(ctx context.Context, ws string, k resource.Kind, o resource.Object) resource.Object {
	o.Kind = k.Name
	if o.Meta == nil {
		o.Meta = &resource.Meta{}
	}
	if !ownTable(k.Name) {
		if r, err := m.Store.InfraResource(ctx, ws, k.Name, o.Name); err == nil {
			applyRow(&o, r)
		}
	}
	for _, f := range k.Fields {
		if f.WriteOnly {
			delete(o.Spec, f.Name)
		}
	}
	if mb := o.Meta.ManagedBy; mb != nil && mb.WorkflowName == "" {
		mb.WorkflowName = m.workflowName(ctx, ws, mb.Workflow)
	}
	return o
}

func applyRow(o *resource.Object, r store.InfraResource) {
	if len(r.Labels) > 0 {
		o.Labels = r.Labels
	}
	if r.Owner != "" {
		o.Meta.Owner = r.Owner
	}
	if r.ManagedWorkflow != "" {
		o.Meta.ManagedBy = &resource.Managed{Workflow: r.ManagedWorkflow, Node: r.ManagedNode}
	}
	o.Meta.ReleasedFrom = r.ReleasedFrom
}

// ownTable reports whether the kind is kept in the generic table itself
// (its labels come with it).
func ownTable(kind string) bool {
	switch kind {
	case "volume", "secret", "config", "network", "domain", "service":
		return true
	}
	return false
}

// Create makes a new object; one that exists is refused (edit or apply
// change it).
func (m *Manager) Create(ctx context.Context, ws string, obj resource.Object, opt Opts) (Outcome, error) {
	ops, k, err := m.ops(obj.Kind)
	if err != nil {
		return Outcome{}, err
	}
	if !k.Create {
		return Outcome{}, domain.Invalid("kind", fmt.Sprintf("a %s is not created by hand: %s", k.Name, k.Help))
	}
	obj.Kind = k.Name
	obj.Status, obj.Meta = nil, nil // the server's to say
	if err := checkObject(*k, &obj); err != nil {
		return Outcome{}, err
	}
	if _, err := ops.get(ctx, ws, obj.Name); err == nil {
		return Outcome{}, fmt.Errorf("%w: %s %q exists; change it with edit or apply", domain.ErrConflict, k.Name, obj.Name)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return Outcome{}, err
	}
	return m.write(ctx, ws, ops, *k, obj, nil, opt)
}

// Edit changes some fields of an object: change holds them (spec fields,
// labels, project); a field set to null goes back to its default; a field
// left out keeps its value.
func (m *Manager) Edit(ctx context.Context, ws, kind, name string, change resource.Object, opt Opts) (Outcome, error) {
	ops, k, err := m.ops(kind)
	if err != nil {
		return Outcome{}, err
	}
	cur, err := ops.get(ctx, ws, name)
	if err != nil {
		return Outcome{}, err
	}
	cur = m.withMeta(ctx, ws, *k, cur)
	if !k.Edit {
		return Outcome{}, domain.Invalid("kind", fmt.Sprintf("a %s cannot be changed; delete it and create another", k.Name))
	}
	next := merged(cur, change)
	if err := checkObject(*k, &next); err != nil {
		return Outcome{}, err
	}
	return m.write(ctx, ws, ops, *k, next, &cur, opt)
}

// merged is cur with change merged in.
func merged(cur, change resource.Object) resource.Object {
	next := cur.Clean()
	next.Spec = resource.Merge(cur.Spec, change.Spec)
	// Write-only fields (a secret's data) are never shown, so the current
	// spec lacks them: the change goes as it is (its nulls remove keys)
	// and the kind merges it with what it keeps.
	if k := resource.KindOf(cur.Kind); k != nil {
		for _, f := range k.Fields {
			if v, ok := change.Spec[f.Name]; ok && f.WriteOnly {
				next.Spec[f.Name] = v
			}
		}
	}
	// Labels merge like fields: an empty value removes one.
	if change.Labels != nil {
		labels := map[string]string{}
		for k, v := range cur.Labels {
			labels[k] = v
		}
		for k, v := range change.Labels {
			if v == "" {
				delete(labels, k)
			} else {
				labels[k] = v
			}
		}
		next.Labels = labels
		if len(labels) == 0 {
			next.Labels = nil
		}
	}
	if change.Project != "" {
		next.Project = change.Project
	}
	return next
}

// Apply creates or changes objects as a file describes them: one that
// exists has the file's fields merged in (what the file leaves out keeps
// its value). Objects are applied in the order that lets each find what it
// uses (networks, volumes, secrets and configs before what mounts them,
// routes last); the first error stops.
func (m *Manager) Apply(ctx context.Context, ws string, objs []resource.Object, opt Opts) ([]Outcome, error) {
	sorted := append([]resource.Object{}, objs...)
	sort.SliceStable(sorted, func(i, j int) bool { return applyOrder(sorted[i].Kind) < applyOrder(sorted[j].Kind) })
	var out []Outcome
	var p plan
	if opt.DryRun {
		ctx, p = withPlan(ctx)
	}
	for _, o := range sorted {
		res, err := m.applyOne(ctx, ws, o, opt)
		if err != nil {
			return out, fmt.Errorf("%s/%s: %w", strings.ToLower(o.Kind), o.Name, err)
		}
		if p != nil {
			p.add(o)
		}
		out = append(out, res)
	}
	return out, nil
}

func (m *Manager) applyOne(ctx context.Context, ws string, obj resource.Object, opt Opts) (Outcome, error) {
	ops, k, err := m.ops(obj.Kind)
	if err != nil {
		return Outcome{}, err
	}
	obj.Kind = k.Name
	cur, err := ops.get(ctx, ws, obj.Name)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return m.Create(ctx, ws, obj, opt)
	case err != nil:
		return Outcome{}, err
	}
	cur = m.withMeta(ctx, ws, *k, cur)
	next := merged(cur, obj)
	if err := checkObject(*k, &next); err != nil {
		return Outcome{}, err
	}
	if !k.Edit {
		if m.sameAs(ctx, ws, cur, next) {
			return done(*k, next, ActUnchanged, nil, opt), nil
		}
		return Outcome{}, domain.Invalid("kind", fmt.Sprintf("a %s cannot be changed; delete it and create another", k.Name))
	}
	return m.write(ctx, ws, ops, *k, next, &cur, opt)
}

// Diff says what applying objects would change, changing nothing.
func (m *Manager) Diff(ctx context.Context, ws string, objs []resource.Object) ([]Outcome, error) {
	return m.Apply(ctx, ws, objs, Opts{DryRun: true})
}

func applyOrder(kind string) int {
	switch strings.ToLower(kind) {
	case "network", "volume", "secret", "config", "domain", "addresses":
		return 0
	case "image", "build":
		return 1
	case "pod", "deployment", "job":
		return 2
	case "service":
		return 3
	}
	if strings.EqualFold(kind, "firewall") {
		return 5 // after the routes it names
	}
	return 4 // routes
}

// checkObject checks what every kind shares: the name, labels and the
// spec's fields.
func checkObject(k resource.Kind, o *resource.Object) error {
	o.Name = strings.TrimSpace(o.Name)
	valid := resource.ValidName
	switch {
	case k.ImageNames:
		valid = resource.ValidImageName
	case k.DomainNames:
		o.Name = strings.TrimSuffix(strings.ToLower(o.Name), ".")
		valid = resource.ValidDomainName
	}
	if err := valid(o.Name); err != nil {
		return err
	}
	if err := resource.ValidLabels(o.Labels); err != nil {
		return err
	}
	if o.Spec == nil {
		o.Spec = map[string]any{}
	}
	return resource.DecodeSpec(*o, k.NewSpec())
}

// write stores next (cur is the object before, nil for a new one).
func (m *Manager) write(ctx context.Context, ws string, ops kindOps, k resource.Kind, next resource.Object, cur *resource.Object, opt Opts) (Outcome, error) {
	var changes []resource.Change
	if cur != nil {
		before, err := m.compareSpec(ctx, ws, *cur)
		if err != nil {
			return Outcome{}, err
		}
		after, err := m.compareSpec(ctx, ws, next)
		if err != nil {
			return Outcome{}, err
		}
		changes = hideWriteOnly(k, resource.Diff(before, after))
		if !sameLabels(cur.Labels, next.Labels) {
			changes = append(changes, resource.Change{Field: "labels", Before: cur.Labels, After: next.Labels})
		}
		if cur.Project != next.Project {
			changes = append(changes, resource.Change{Field: "project", Before: cur.Project, After: next.Project})
		}
		if len(changes) == 0 {
			return done(k, next, ActUnchanged, nil, opt), nil
		}
		// A managed secret's values are set by hand: they never sit in
		// the workflow (whose steps are not encrypted).
		if !(k.Name == "secret" && onlyData(changes)) {
			if err := managedCheck(*cur, opt); err != nil {
				return Outcome{}, err
			}
		}
	}
	if err := ops.save(ctx, ws, next, cur, opt); err != nil {
		return Outcome{}, err
	}
	if !opt.DryRun && opt.Workflow == "" && cur != nil && cur.Meta != nil && cur.Meta.ReleasedFrom != "" {
		// Changed by hand: someone has taken it.
		if err := m.Store.SetInfraOwner(ctx, ws, k.Name, next.Name, "", "", ""); err != nil {
			return Outcome{}, err
		}
	}
	if !opt.DryRun && !ownTable(k.Name) {
		if err := m.saveMeta(ctx, ws, k.Name, next, opt); err != nil {
			return Outcome{}, err
		}
	}
	action := ActCreated
	if cur != nil {
		action = ActUpdated
	}
	return done(k, next, action, changes, opt), nil
}

func done(k resource.Kind, o resource.Object, action string, changes []resource.Change, opt Opts) Outcome {
	verb := action
	if opt.DryRun && action != ActUnchanged {
		verb = "would be " + action
	}
	return Outcome{Kind: k.Name, Name: o.Name, Action: action, DryRun: opt.DryRun, Changes: changes,
		Message: fmt.Sprintf("%s %q %s", k.Name, o.Name, verb)}
}

// compareSpec is what changes are measured on: the spec, or what the kind
// compares by.
func (m *Manager) compareSpec(ctx context.Context, ws string, o resource.Object) (map[string]any, error) {
	ops, _, err := m.ops(o.Kind)
	if err != nil {
		return nil, err
	}
	if c, ok := ops.(comparer); ok {
		return c.comparable(ctx, ws, o)
	}
	return o.Spec, nil
}

func (m *Manager) sameAs(ctx context.Context, ws string, a, b resource.Object) bool {
	x, err1 := m.compareSpec(ctx, ws, a)
	y, err2 := m.compareSpec(ctx, ws, b)
	return err1 == nil && err2 == nil && len(resource.Diff(x, y)) == 0 && sameLabels(a.Labels, b.Labels)
}

func sameLabels(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// hideWriteOnly keeps the values of write-only fields (a secret's data)
// out of what a change reports.
func hideWriteOnly(k resource.Kind, changes []resource.Change) []resource.Change {
	for i, c := range changes {
		top, _, _ := strings.Cut(c.Field, ".")
		if f, ok := k.Field(top); ok && f.WriteOnly {
			if c.Before != nil {
				changes[i].Before = "(hidden)"
			}
			if c.After != nil {
				changes[i].After = "(hidden)"
			}
		}
	}
	return changes
}

// onlyData reports whether every change is to a value of data.
func onlyData(changes []resource.Change) bool {
	for _, c := range changes {
		if top, _, _ := strings.Cut(c.Field, "."); top != "data" {
			return false
		}
	}
	return true
}

// managedCheck refuses to change a resource a workflow declares from
// anywhere but that workflow.
func managedCheck(o resource.Object, opt Opts) error {
	if o.Meta == nil || o.Meta.ManagedBy == nil || o.Meta.ManagedBy.Workflow == opt.Workflow {
		return nil
	}
	name := o.Meta.ManagedBy.WorkflowName
	if name == "" {
		name = o.Meta.ManagedBy.Workflow
	}
	return fmt.Errorf("%w: %s %q is managed by the workflow %q: change it there, or detach it first (capi infra %s detach %s)",
		domain.ErrConflict, o.Kind, o.Name, name, o.Kind, o.Name)
}

// saveMeta keeps the labels of a kind with a table of its own.
func (m *Manager) saveMeta(ctx context.Context, ws, kind string, o resource.Object, opt Opts) error {
	cur, err := m.Store.InfraResource(ctx, ws, kind, o.Name)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if err != nil && len(o.Labels) == 0 {
		return nil
	}
	cur.WorkspaceID, cur.Kind, cur.Name, cur.Labels = ws, kind, o.Name, o.Labels
	if cur.CreatedBy == "" {
		cur.CreatedBy = opt.UserID
	}
	_, _, err = m.Store.SaveInfraResource(ctx, cur)
	return err
}

// Delete removes an object and what it owns.
func (m *Manager) Delete(ctx context.Context, ws, kind, name string, opt Opts) (Outcome, error) {
	ops, k, err := m.ops(kind)
	if err != nil {
		return Outcome{}, err
	}
	cur, err := ops.get(ctx, ws, name)
	if err != nil {
		return Outcome{}, err
	}
	cur = m.withMeta(ctx, ws, *k, cur)
	if !k.Delete {
		if cur.Meta.Owner != "" {
			return Outcome{}, domain.Invalid("kind", fmt.Sprintf("%s %q belongs to %s and goes away with it", k.Name, name, cur.Meta.Owner))
		}
		return Outcome{}, domain.Invalid("kind", fmt.Sprintf("a %s is not deleted by hand", k.Name))
	}
	if err := managedCheck(cur, opt); err != nil {
		return Outcome{}, err
	}
	if opt.DryRun {
		// Kinds that refuse while in use say so in a dry run too.
		if c, ok := ops.(checksRemove); ok {
			if err := c.remove(ctx, ws, cur, opt); err != nil {
				return Outcome{}, err
			}
		}
	} else {
		if err := ops.remove(ctx, ws, cur, opt); err != nil {
			return Outcome{}, err
		}
		if !ownTable(k.Name) {
			if err := m.Store.DeleteInfraResource(ctx, ws, k.Name, name); err != nil && !errors.Is(err, domain.ErrNotFound) {
				return Outcome{}, err
			}
		}
	}
	return done(*k, cur, ActDeleted, nil, opt), nil
}

// Act does one of a kind's actions to an object (name is empty for an
// action on the kind as a whole).
func (m *Manager) Act(ctx context.Context, ws, kind, name, action string, args map[string]any, opt Opts) (any, error) {
	ops, k, err := m.ops(kind)
	if err != nil {
		return nil, err
	}
	a, ok := k.Action(action)
	if !ok {
		var names []string
		for _, a := range k.Actions {
			names = append(names, a.Name)
		}
		return nil, domain.Invalid("action", fmt.Sprintf("a %s has no action %q (it has: %s)", k.Name, action, strings.Join(names, ", ")))
	}
	if err := checkArgs(a, args); err != nil {
		return nil, err
	}
	switch action {
	case "attach":
		wf, err := m.findWorkflow(ctx, ws, argString(args, "workflow"))
		if err != nil {
			return nil, err
		}
		step, err := m.Attach(ctx, ws, k.Name, name, wf, opt)
		if err != nil {
			return nil, err
		}
		return map[string]any{"message": fmt.Sprintf("%s %q is managed by the workflow %q now: its step %q is in the draft; publish the workflow to keep it there",
			k.Name, name, m.workflowName(ctx, ws, wf), step)}, nil
	case "detach":
		from, err := m.Detach(ctx, ws, k.Name, name, opt)
		if err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("%s %q is yours to change by hand now", k.Name, name)
		if from != "" {
			msg += fmt.Sprintf("; its step left the workflow %q (publish it to keep it so)", from)
		}
		return map[string]any{"message": msg}, nil
	}
	ac, ok := ops.(actor)
	if !ok {
		return nil, fmt.Errorf("kind %s has no actions", k.Name)
	}
	if a.Scope == resource.ScopeKind {
		return ac.act(ctx, ws, nil, action, args, opt)
	}
	cur, err := ops.get(ctx, ws, name)
	if err != nil {
		return nil, err
	}
	cur = m.withMeta(ctx, ws, *k, cur)
	return ac.act(ctx, ws, &cur, action, args, opt)
}

// findWorkflow finds a workflow of the workspace by id or name.
func (m *Manager) findWorkflow(ctx context.Context, ws, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", domain.Invalid("workflow", "say which workflow (its name or id)")
	}
	if wf, err := m.Store.Workflow(ctx, ws, ref); err == nil {
		return wf.ID, nil
	}
	list, err := m.Store.ListWorkflows(ctx, ws, "")
	if err != nil {
		return "", err
	}
	var found []string
	for _, w := range list {
		if strings.EqualFold(w.Name, ref) {
			found = append(found, w.ID)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%w: no workflow %q", domain.ErrNotFound, ref)
	case 1:
		return found[0], nil
	}
	return "", domain.Invalid("workflow", fmt.Sprintf("%d workflows are called %q: give its id", len(found), ref))
}

// checkArgs refuses arguments the action does not take and missing ones.
func checkArgs(a resource.Action, args map[string]any) error {
	for k := range args {
		found := false
		for _, f := range a.Args {
			if f.Name == k {
				found = true
			}
		}
		if !found {
			var names []string
			for _, f := range a.Args {
				names = append(names, f.Name)
			}
			hint := "it takes none"
			if len(names) > 0 {
				hint = "it takes " + strings.Join(names, ", ")
			}
			return domain.Invalid(k, fmt.Sprintf("%s does not take %s; %s", a.Name, k, hint))
		}
	}
	for _, f := range a.Args {
		if f.Required {
			if v, ok := args[f.Name]; !ok || v == nil || v == "" {
				return domain.Invalid(f.Name, fmt.Sprintf("%s needs %s", a.Name, f.Name))
			}
		}
	}
	return nil
}

// Export writes a workspace's objects (of a kind, or one) as a file to
// apply elsewhere: no status, no secret values, nothing a deployment owns.
func (m *Manager) Export(ctx context.Context, ws, kind, name string) ([]byte, error) {
	var objs []resource.Object
	kinds := resource.KindNames()
	if kind != "" {
		k := resource.KindOf(kind)
		if k == nil {
			return nil, domain.Invalid("kind", "unknown kind "+kind)
		}
		kinds = []string{k.Name}
	}
	for _, kn := range kinds {
		k := resource.KindOf(kn)
		if !k.Create {
			continue // made by something else (services)
		}
		if name != "" {
			o, err := m.Get(ctx, ws, kn, name)
			if err != nil {
				return nil, err
			}
			objs = append(objs, o.Clean())
			continue
		}
		list, err := m.List(ctx, ws, kn, "")
		if err != nil {
			if errors.Is(err, ErrUnavailable) {
				continue
			}
			return nil, err
		}
		for _, o := range list {
			if o.Meta != nil && o.Meta.Owner != "" {
				continue
			}
			objs = append(objs, o.Clean())
		}
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("%w: nothing to export", domain.ErrNotFound)
	}
	return resource.EncodeYAML(objs...)
}

// argString reads a text argument.
func argString(args map[string]any, k string) string {
	switch v := args[k].(type) {
	case string:
		return v
	case nil:
		return ""
	case json.Number:
		return v.String()
	}
	return fmt.Sprint(args[k])
}

// argInt reads a number argument.
func argInt(args map[string]any, k string) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		var n int
		_, _ = fmt.Sscan(v, &n)
		return n
	}
	return 0
}

// argBool reads a true/false argument.
func argBool(args map[string]any, k string) bool {
	switch v := args[k].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1" || v == "yes"
	}
	return false
}

// checksRemove is a kind whose remove, in a dry run, only checks that
// nothing uses the resource (and changes nothing).
type checksRemove interface {
	kindOps
	dryRemove()
}

func (volumeKind) dryRemove()  {}
func (secretKind) dryRemove()  {}
func (configKind) dryRemove()  {}
func (networkKind) dryRemove() {}
func (serviceKind) dryRemove() {}
func (domainKind) dryRemove()  {}
