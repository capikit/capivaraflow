// Package desk is what the parts of the infrastructure share to answer for
// their kinds of resource: the verbs a kind implements, the records it keeps
// and the plan of a dry run. It decides nothing about any kind.
package desk

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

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
	// Apps are made together with the resources of a dry run: a domain may
	// lead to one that is not there yet.
	Apps []string
}

// Ops is one kind's part.
type Ops interface {
	// List returns the workspace's objects of the kind, with status.
	List(ctx context.Context, ws string) ([]resource.Object, error)
	// Get returns one, with status; domain.ErrNotFound when it is not there.
	Get(ctx context.Context, ws, name string) (resource.Object, error)
	// Save checks obj (the whole desired spec) and, unless dry, stores it
	// and makes it so. cur is the object as it is (nil when new).
	Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error
	// Remove deletes it and what it owns.
	Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error
}

// Comparer lets a kind compare by something else than its spec (a secret
// compares by fingerprints of its values).
type Comparer interface {
	Comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error)
}

// Actor is a kind with actions.
type Actor interface {
	Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error)
}

// ChecksRemove is a kind whose Remove, in a dry run, only checks that
// nothing uses the resource (and changes nothing).
type ChecksRemove interface {
	Ops
	DryRemove()
}

// InUse is the refusal to delete what others use.
func InUse(kind, name string, by []string) error {
	return fmt.Errorf("%w: %s %q is used by %s; remove it from them first", domain.ErrConflict, kind, name, strings.Join(by, ", "))
}

// Records is the generic table as one part sees it: only the kinds that are
// its own. Another part's are asked of that part, never read here.
type Records struct {
	store *store.Store
	kinds []string
}

// NewRecords opens the table for some kinds.
func NewRecords(st *store.Store, kinds ...string) Records { return Records{store: st, kinds: kinds} }

func (r Records) own(kind string) error {
	if slices.Contains(r.kinds, kind) {
		return nil
	}
	return fmt.Errorf("the records of %s belong to another part (this one keeps %s)", kind, strings.Join(r.kinds, ", "))
}

// Rows lists a workspace's records of a kind.
func (r Records) Rows(ctx context.Context, ws, kind string) ([]store.InfraResource, error) {
	if err := r.own(kind); err != nil {
		return nil, err
	}
	return r.store.InfraResources(ctx, ws, kind)
}

// Everywhere lists the records of a kind in every workspace.
func (r Records) Everywhere(ctx context.Context, kind string) ([]store.InfraResource, error) {
	if err := r.own(kind); err != nil {
		return nil, err
	}
	return r.store.InfraResourcesOfKind(ctx, kind)
}

// Row is one record.
func (r Records) Row(ctx context.Context, ws, kind, name string) (store.InfraResource, error) {
	if err := r.own(kind); err != nil {
		return store.InfraResource{}, err
	}
	return r.store.InfraResource(ctx, ws, kind, name)
}

// ByRef finds a record by what it refers to (the engine's name of a volume).
func (r Records) ByRef(ctx context.Context, kind, ref string) (store.InfraResource, error) {
	if err := r.own(kind); err != nil {
		return store.InfraResource{}, err
	}
	return r.store.InfraResourceByRef(ctx, kind, ref)
}

// Delete removes one record.
func (r Records) Delete(ctx context.Context, ws, kind, name string) error {
	if err := r.own(kind); err != nil {
		return err
	}
	return r.store.DeleteInfraResource(ctx, ws, kind, name)
}

// Save stores the generic part of an object. data (sealed values) stays as
// it was when nil.
func (r Records) Save(ctx context.Context, ws string, obj resource.Object, spec any, data []byte, ref string, opt Opts) (store.InfraResource, error) {
	if err := r.own(obj.Kind); err != nil {
		return store.InfraResource{}, err
	}
	pid, err := r.ProjectRef(ctx, ws, obj.Project)
	if err != nil {
		return store.InfraResource{}, err
	}
	cur, getErr := r.Row(ctx, ws, obj.Kind, obj.Name)
	exists := getErr == nil
	if pid, err = r.PlaceNew(ctx, ws, pid, exists); err != nil {
		return store.InfraResource{}, err
	}
	b, err := json.Marshal(spec)
	if err != nil {
		return store.InfraResource{}, err
	}
	row := store.InfraResource{WorkspaceID: ws, ProjectID: pid, Kind: obj.Kind, Name: obj.Name, Spec: b, Data: data, Ref: ref,
		Labels: obj.Labels, CreatedBy: opt.UserID}
	if exists {
		row.Owner, row.ManagedWorkflow, row.ManagedNode = cur.Owner, cur.ManagedWorkflow, cur.ManagedNode
		if data == nil {
			row.Data = cur.Data
		}
	}
	out, _, err := r.store.SaveInfraResource(ctx, row)
	return out, err
}

// Object turns a record into its object.
func (r Records) Object(ctx context.Context, row store.InfraResource) resource.Object {
	o := resource.Object{Kind: row.Kind, Name: row.Name, Project: r.ProjectName(ctx, row.WorkspaceID, row.ProjectID), Spec: map[string]any{},
		Meta: &resource.Meta{CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, CreatedBy: row.CreatedBy}}
	_ = json.Unmarshal(row.Spec, &o.Spec)
	ApplyRow(&o, row)
	return o
}

// ApplyRow adds a record's labels and owner to an object.
func ApplyRow(o *resource.Object, r store.InfraResource) {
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
