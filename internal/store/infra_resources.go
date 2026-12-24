package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// InfraResource is an infrastructure resource kept in the generic table:
// the kinds that have no table of their own (volume, secret, config,
// network), and, for every kind, its labels and owner.
type InfraResource struct {
	ID          string
	WorkspaceID string
	ProjectID   string
	Kind        string
	Name        string
	// Spec is the resource's fields as JSON; Data its sealed values (a
	// secret's), never readable without the vault; Ref what the resource is
	// called elsewhere (a volume's folder).
	Spec    json.RawMessage
	Data    []byte
	Ref     string
	Labels  map[string]string
	Version int
	// Owner is the resource it belongs to ("container/api").
	Owner           string
	ManagedWorkflow string
	ManagedNode     string
	// ReleasedFrom is the workflow that declared it and let it go (it has
	// no owner since).
	ReleasedFrom string
	CreatedBy    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type infraResourceRow struct {
	bun.BaseModel   `bun:"table:infra_resources"`
	ID              string    `bun:",pk,type:varchar(64)"`
	WorkspaceID     string    `bun:",notnull,type:varchar(64)"`
	ProjectID       string    `bun:",notnull,type:varchar(64),default:''"`
	Kind            string    `bun:",notnull,type:varchar(32)"`
	Name            string    `bun:",notnull,type:varchar(128)"`
	Spec            string    `bun:",notnull,type:text"`
	Data            []byte    `bun:",nullzero"`
	Ref             string    `bun:",notnull,type:varchar(255),default:''"`
	Labels          string    `bun:",notnull,type:text"`
	Version         int       `bun:",notnull,default:1"`
	Owner           string    `bun:",notnull,type:varchar(200),default:''"`
	ManagedWorkflow string    `bun:",notnull,type:varchar(64),default:''"`
	ManagedNode     string    `bun:",notnull,type:varchar(128),default:''"`
	ReleasedFrom    string    `bun:",notnull,type:varchar(200)"`
	CreatedBy       string    `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt       time.Time `bun:",notnull"`
	UpdatedAt       time.Time `bun:",notnull"`
}

func (r infraResourceRow) toDomain() InfraResource {
	out := InfraResource{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Kind: r.Kind, Name: r.Name,
		Spec: json.RawMessage(r.Spec), Data: r.Data, Ref: r.Ref, Version: r.Version, Owner: r.Owner,
		ManagedWorkflow: r.ManagedWorkflow, ManagedNode: r.ManagedNode, ReleasedFrom: r.ReleasedFrom, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	_ = json.Unmarshal([]byte(r.Labels), &out.Labels)
	if len(out.Spec) == 0 {
		out.Spec = json.RawMessage("{}")
	}
	return out
}

// InfraResources lists a workspace's resources of a kind (every kind when
// kind is empty), by name.
func (s *Store) InfraResources(ctx context.Context, workspaceID, kind string) ([]InfraResource, error) {
	var rows []infraResourceRow
	q := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("kind ASC", "name ASC")
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]InfraResource, len(rows))
	for i, r := range rows {
		out[i] = r.toDomain()
	}
	return out, nil
}

// InfraResourcesOfKind lists the resources of a kind in every workspace.
func (s *Store) InfraResourcesOfKind(ctx context.Context, kind string) ([]InfraResource, error) {
	var rows []infraResourceRow
	if err := s.rd.NewSelect().Model(&rows).Where("kind = ?", kind).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]InfraResource, len(rows))
	for i, r := range rows {
		out[i] = r.toDomain()
	}
	return out, nil
}

// InfraResource reads one resource; domain.ErrNotFound when there is none.
func (s *Store) InfraResource(ctx context.Context, workspaceID, kind, name string) (InfraResource, error) {
	var r infraResourceRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ? AND kind = ? AND name = ?", workspaceID, kind, name).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return InfraResource{}, fmt.Errorf("%w: %s %q", domain.ErrNotFound, kind, name)
	}
	if err != nil {
		return InfraResource{}, err
	}
	return r.toDomain(), nil
}

// SaveInfraResource creates a resource or replaces it (by workspace, kind
// and name). Version goes up when the spec or data change. It returns the
// stored resource and whether anything changed.
func (s *Store) SaveInfraResource(ctx context.Context, res InfraResource) (InfraResource, bool, error) {
	if res.Labels == nil {
		res.Labels = map[string]string{}
	}
	labels, err := json.Marshal(res.Labels)
	if err != nil {
		return InfraResource{}, false, err
	}
	if len(res.Spec) == 0 {
		res.Spec = json.RawMessage("{}")
	}
	var out InfraResource
	changed := true
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var cur infraResourceRow
		err := tx.NewSelect().Model(&cur).Where("workspace_id = ? AND kind = ? AND name = ?", res.WorkspaceID, res.Kind, res.Name).Scan(ctx)
		t := now()
		row := infraResourceRow{WorkspaceID: res.WorkspaceID, ProjectID: res.ProjectID, Kind: res.Kind, Name: res.Name,
			Spec: string(res.Spec), Data: res.Data, Ref: res.Ref, Labels: string(labels), Owner: res.Owner,
			ManagedWorkflow: res.ManagedWorkflow, ManagedNode: res.ManagedNode, ReleasedFrom: res.ReleasedFrom, CreatedBy: res.CreatedBy, UpdatedAt: t}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			row.ID, row.CreatedAt, row.Version = domain.NewID(), t, 1
			if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
				if isUnique(err) {
					return fmt.Errorf("%w: %s %q exists", domain.ErrConflict, res.Kind, res.Name)
				}
				return err
			}
		case err != nil:
			return err
		default:
			row.ID, row.CreatedAt, row.CreatedBy, row.Version = cur.ID, cur.CreatedAt, cur.CreatedBy, cur.Version
			if row.Ref == "" {
				row.Ref = cur.Ref
			}
			sameData := string(row.Data) == string(cur.Data)
			if row.Spec == cur.Spec && sameData && row.Labels == cur.Labels && row.ProjectID == cur.ProjectID && row.Ref == cur.Ref &&
				row.Owner == cur.Owner && row.ManagedWorkflow == cur.ManagedWorkflow && row.ManagedNode == cur.ManagedNode && row.ReleasedFrom == cur.ReleasedFrom {
				out, changed = cur.toDomain(), false
				return nil
			}
			if row.Spec != cur.Spec || !sameData {
				row.Version++
			}
			if _, err := tx.NewUpdate().Model(&row).WherePK().Exec(ctx); err != nil {
				return err
			}
		}
		out = row.toDomain()
		return nil
	})
	return out, changed, err
}

// SetInfraOwner records which workflow node declares a resource (empty:
// none) and which workflow let it go (empty: none), making the row of a
// kind with a table of its own when there is none yet.
func (s *Store) SetInfraOwner(ctx context.Context, workspaceID, kind, name, workflow, node, releasedFrom string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().TableExpr("infra_resources").
			Set("managed_workflow = ?, managed_node = ?, released_from = ?, updated_at = ?", workflow, node, releasedFrom, now()).
			Where("workspace_id = ? AND kind = ? AND name = ?", workspaceID, kind, name).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 || (workflow == "" && releasedFrom == "") {
			return nil
		}
		t := now()
		row := infraResourceRow{ID: domain.NewID(), WorkspaceID: workspaceID, Kind: kind, Name: name, Spec: "{}", Labels: "{}", Version: 1,
			ManagedWorkflow: workflow, ManagedNode: node, ReleasedFrom: releasedFrom, CreatedAt: t, UpdatedAt: t}
		_, err = tx.NewInsert().Model(&row).Exec(ctx)
		return err
	})
}

// ManagedInfra lists the resources a workflow declares.
func (s *Store) ManagedInfra(ctx context.Context, workspaceID, workflowID string) ([]InfraResource, error) {
	return s.infraWhere(ctx, "workspace_id = ? AND managed_workflow = ?", workspaceID, workflowID)
}

// ReleasedInfra lists the resources that were let go by a workflow and
// have had no owner since.
func (s *Store) ReleasedInfra(ctx context.Context, workspaceID string) ([]InfraResource, error) {
	return s.infraWhere(ctx, "workspace_id = ? AND released_from <> ''", workspaceID)
}

func (s *Store) infraWhere(ctx context.Context, where string, args ...any) ([]InfraResource, error) {
	var rows []infraResourceRow
	if err := s.rd.NewSelect().Model(&rows).Where(where, args...).Order("kind ASC", "name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]InfraResource, len(rows))
	for i, r := range rows {
		out[i] = r.toDomain()
	}
	return out, nil
}

// DeleteInfraResource removes a resource; domain.ErrNotFound when there is
// none.
func (s *Store) DeleteInfraResource(ctx context.Context, workspaceID, kind, name string) error {
	res, err := s.db.NewDelete().Model((*infraResourceRow)(nil)).Where("workspace_id = ? AND kind = ? AND name = ?", workspaceID, kind, name).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s %q", domain.ErrNotFound, kind, name)
	}
	return nil
}

// InfraResourceByRef finds a resource of a kind by what it is called
// elsewhere (a volume by its folder), in any workspace.
func (s *Store) InfraResourceByRef(ctx context.Context, kind, ref string) (InfraResource, error) {
	var r infraResourceRow
	err := s.rd.NewSelect().Model(&r).Where("kind = ? AND ref = ?", kind, ref).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return InfraResource{}, fmt.Errorf("%w: %s %q", domain.ErrNotFound, kind, ref)
	}
	if err != nil {
		return InfraResource{}, err
	}
	return r.toDomain(), nil
}

// EnsureVolumes returns the engine names of a workspace's volumes, by
// name, and creates the ones it lacks (a workflow step that names a volume
// makes it, as the step always did; it then shows with the others).
func (s *Store) EnsureVolumes(ctx context.Context, workspaceID string, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range names {
		if _, ok := out[n]; ok {
			continue
		}
		r, err := s.InfraResource(ctx, workspaceID, "volume", n)
		// MySQL takes "Data" for "data".
		if errors.Is(err, domain.ErrNotFound) || err == nil && r.Name != n {
			if !volumeNameRe.MatchString(n) {
				return nil, domain.Invalid("volume", fmt.Sprintf("%q is not a volume name (lowercase letters, digits and dashes)", n))
			}
			ref, rerr := s.VolumeRef(ctx, workspaceID, n)
			if rerr != nil {
				return nil, rerr
			}
			r, _, err = s.SaveInfraResource(ctx, InfraResource{WorkspaceID: workspaceID, Kind: "volume", Name: n,
				Spec: []byte("{}"), Ref: ref})
		}
		if err != nil {
			return nil, err
		}
		out[n] = r.Ref
	}
	return out, nil
}

var volumeNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
