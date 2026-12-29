package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// SetErrorWorkflow names the workflow called when a run of this one fails.
func (s *Store) SetErrorWorkflow(ctx context.Context, id, errorWorkflowID string) error {
	_, err := s.db.NewUpdate().Model((*workflowRow)(nil)).Set("error_workflow_id = ?", errorWorkflowID).
		Set("updated_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}

type workflowRow struct {
	bun.BaseModel      `bun:"table:workflows"`
	ID                 string       `bun:",pk,type:varchar(64)"`
	WorkspaceID        string       `bun:",notnull,type:varchar(64)"`
	ProjectID          string       `bun:",notnull,default:'',type:varchar(64)"`
	FolderID           string       `bun:",notnull,default:'',type:varchar(64)"`
	Name               string       `bun:",notnull,type:varchar(200)"`
	Description        string       `bun:",notnull,type:text"`
	Graph              domain.Graph `bun:",type:json"`
	Revision           int          `bun:",notnull,default:0"`
	Active             bool         `bun:",notnull,default:false"`
	PublishedVersionID *string      `bun:",type:varchar(64)"`
	PublishedRevision  int          `bun:",notnull,default:0"`
	ErrorWorkflowID    string       `bun:",notnull,default:'',type:varchar(64)"`
	CreatedBy          string       `bun:",notnull,type:varchar(64)"`
	CreatedAt          time.Time    `bun:",notnull"`
	UpdatedAt          time.Time    `bun:",notnull"`
}

type versionRow struct {
	bun.BaseModel `bun:"table:workflow_versions"`
	ID            string       `bun:",pk,type:varchar(64)"`
	WorkflowID    string       `bun:",notnull,type:varchar(64)"`
	Number        int          `bun:",notnull"`
	Graph         domain.Graph `bun:",type:json"`
	Message       string       `bun:",notnull,type:text"`
	CreatedBy     string       `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time    `bun:",notnull"`
}

func (r *workflowRow) toDomain() domain.Workflow {
	g := r.Graph
	if g.Nodes == nil {
		g.Nodes = []domain.Node{}
	}
	if g.Edges == nil {
		g.Edges = []domain.Edge{}
	}
	return domain.Workflow{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, FolderID: r.FolderID, Name: r.Name, Description: r.Description,
		Graph: g, Revision: r.Revision, Active: r.Active, PublishedVersionID: r.PublishedVersionID, PublishedRevision: r.PublishedRevision, ErrorWorkflowID: r.ErrorWorkflowID,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// WorkflowSummary is the list view of a workflow.
type WorkflowSummary struct {
	ID                 string     `json:"id"`
	ProjectID          string     `json:"projectId"`
	FolderID           string     `json:"folderId"`
	Name               string     `json:"name"`
	Description        string     `json:"description"`
	Active             bool       `json:"active"`
	PublishedVersionID *string    `json:"publishedVersionId"`
	NodeCount          int        `json:"nodeCount"`
	NodeTypes          []string   `json:"nodeTypes"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	LastStatus         string     `json:"lastStatus,omitempty"`
	LastRunAt          *time.Time `json:"lastRunAt,omitempty"`
	// Failing is set while the published version keeps failing.
	Failing *Failing `json:"failing,omitempty"`
}

// CreateWorkflow inserts a workflow.
func (s *Store) CreateWorkflow(ctx context.Context, w *domain.Workflow) error {
	if err := domain.NoSecretValues(w.Graph); err != nil {
		return err
	}
	w.ID = domain.NewID()
	w.CreatedAt, w.UpdatedAt = now(), now()
	if w.Graph.Nodes == nil {
		w.Graph = domain.Graph{Nodes: []domain.Node{}, Edges: []domain.Edge{}}
	}
	_, err := s.db.NewInsert().Model(&workflowRow{ID: w.ID, WorkspaceID: w.WorkspaceID, ProjectID: w.ProjectID, FolderID: w.FolderID, Name: w.Name,
		Description: w.Description, Graph: w.Graph, ErrorWorkflowID: w.ErrorWorkflowID, CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}).Exec(ctx)
	return err
}

// Workflow loads a workflow of a workspace.
func (s *Store) Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error) {
	var r workflowRow
	q := s.rd.NewSelect().Model(&r).Where("id = ?", id)
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	err := q.Scan(ctx)
	return r.toDomain(), notFound(err)
}

// WorkflowNames are the names of a workspace's workflows.
func (s *Store) WorkflowNames(ctx context.Context, workspaceID string) (domain.Names, error) {
	return workflowNames(ctx, s.rd, workspaceID)
}

func workflowNames(ctx context.Context, db bun.IDB, workspaceID string) (domain.Names, error) {
	var rows []workflowRow
	names := domain.Names{What: "workflow"}
	err := db.NewSelect().Model(&rows).Column("id", "name").Where("workspace_id = ?", workspaceID).Scan(ctx)
	for _, r := range rows {
		names.Add(r.ID, r.Name)
	}
	return names, err
}

// ListWorkflows returns workflows of a workspace with their last run.
// A non-empty projectID limits the list to that project.
func (s *Store) ListWorkflows(ctx context.Context, workspaceID, projectID string) ([]WorkflowSummary, error) {
	var rows []workflowRow
	q := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID)
	if projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	if err := q.Order("updated_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]WorkflowSummary, 0, len(rows))
	for _, r := range rows {
		sum := WorkflowSummary{ID: r.ID, ProjectID: r.ProjectID, FolderID: r.FolderID, Name: r.Name, Description: r.Description, Active: r.Active,
			PublishedVersionID: r.PublishedVersionID, NodeCount: len(r.Graph.Nodes), UpdatedAt: r.UpdatedAt, NodeTypes: []string{}}
		// What starts it comes first: that says what may call it.
		triggers, steps := []string{}, []string{}
		for _, n := range r.Graph.Nodes {
			if list := &steps; !slices.Contains(append(triggers, steps...), n.Type) {
				if strings.HasPrefix(n.Type, "trigger.") {
					list = &triggers
				}
				*list = append(*list, n.Type)
			}
		}
		sum.NodeTypes = append(triggers, steps...)
		sum.NodeTypes = sum.NodeTypes[:min(len(sum.NodeTypes), 6)]
		var last executionRow
		if err := s.rd.NewSelect().Model(&last).Column("status", "created_at").Where("workflow_id = ?", r.ID).
			Order("created_at DESC").Limit(1).Scan(ctx); err == nil {
			sum.LastStatus = last.Status
			t := last.CreatedAt
			sum.LastRunAt = &t
		}
		if sum.LastStatus != string(domain.StatusSuccess) {
			sum.Failing = s.FailingOf(ctx, r.ID, r.Active, r.PublishedVersionID)
		}
		out = append(out, sum)
	}
	return out, nil
}

// SaveWorkflowGraph stores a new draft graph using optimistic locking on
// revision. It returns the new revision.
func (s *Store) SaveWorkflowGraph(ctx context.Context, id string, expectedRev int, g domain.Graph) (int, error) {
	if err := domain.NoSecretValues(g); err != nil {
		return 0, err
	}
	res, err := s.db.NewUpdate().Model((*workflowRow)(nil)).
		Set("graph = ?", g).Set("revision = revision + 1").Set("updated_at = ?", now()).
		Where("id = ? AND revision = ?", id, expectedRev).Exec(ctx)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, domain.ErrConflict
	}
	return expectedRev + 1, nil
}

// UpdateWorkflowMeta updates name and description.
func (s *Store) UpdateWorkflowMeta(ctx context.Context, id, name, desc string) error {
	_, err := s.db.NewUpdate().Model((*workflowRow)(nil)).Set("name = ?", name).Set("description = ?", desc).
		Set("updated_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}

// SetWorkflowActive toggles whether triggers fire for the published version.
func (s *Store) SetWorkflowActive(ctx context.Context, id string, active bool) error {
	_, err := s.db.NewUpdate().Model((*workflowRow)(nil)).Set("active = ?", active).Where("id = ?", id).Exec(ctx)
	return err
}

// DeleteWorkflow removes a workflow and everything attached to it.
func (s *Store) DeleteWorkflow(ctx context.Context, workspaceID, id string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		var execIDs []string
		if err := tx.NewSelect().Model((*executionRow)(nil)).Column("id").Where("workflow_id = ?", id).Scan(ctx, &execIDs); err != nil {
			return err
		}
		if len(execIDs) > 0 {
			for _, m := range []any{(*nodeRunRow)(nil), (*pausedStepRow)(nil)} {
				if _, err := tx.NewDelete().Model(m).Where("execution_id IN (?)", bun.In(execIDs)).Exec(ctx); err != nil {
					return err
				}
			}
		}
		var convIDs []string
		if err := tx.NewSelect().Model((*conversationRow)(nil)).Column("id").Where("workflow_id = ?", id).Scan(ctx, &convIDs); err != nil {
			return err
		}
		if len(convIDs) > 0 {
			if _, err := tx.NewDelete().Model((*messageRow)(nil)).Where("conversation_id IN (?)", bun.In(convIDs)).Exec(ctx); err != nil {
				return err
			}
			if err := deleteAgentTurns(ctx, tx, convIDs...); err != nil {
				return err
			}
		}
		for _, m := range []any{(*executionRow)(nil), (*conversationRow)(nil), (*versionRow)(nil)} {
			if _, err := tx.NewDelete().Model(m).Where("workflow_id = ?", id).Exec(ctx); err != nil {
				return err
			}
		}
		res, err := tx.NewDelete().Model((*workflowRow)(nil)).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// PublishWorkflow snapshots the current draft as a new version.
func (s *Store) PublishWorkflow(ctx context.Context, wf domain.Workflow, message, userID string) (domain.WorkflowVersion, error) {
	var v domain.WorkflowVersion
	err := s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		var maxNum int
		if err := tx.NewSelect().Model((*versionRow)(nil)).ColumnExpr("COALESCE(MAX(number), 0)").
			Where("workflow_id = ?", wf.ID).Scan(ctx, &maxNum); err != nil {
			return err
		}
		v = domain.WorkflowVersion{ID: domain.NewID(), WorkflowID: wf.ID, Number: maxNum + 1, Graph: wf.Graph,
			Message: message, CreatedBy: userID, CreatedAt: now()}
		if _, err := tx.NewInsert().Model(&versionRow{ID: v.ID, WorkflowID: v.WorkflowID, Number: v.Number,
			Graph: v.Graph, Message: v.Message, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt}).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().Model((*workflowRow)(nil)).Set("published_version_id = ?", v.ID).
			Set("published_revision = ?", wf.Revision).Where("id = ?", wf.ID).Exec(ctx)
		return err
	})
	return v, err
}

// ListVersions lists published versions, newest first.
func (s *Store) ListVersions(ctx context.Context, workflowID string) ([]domain.WorkflowVersion, error) {
	var rows []versionRow
	if err := s.rd.NewSelect().Model(&rows).Where("workflow_id = ?", workflowID).Order("number DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.WorkflowVersion, len(rows))
	for i, r := range rows {
		out[i] = domain.WorkflowVersion{ID: r.ID, WorkflowID: r.WorkflowID, Number: r.Number, Graph: r.Graph,
			Message: r.Message, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// Version loads one version.
func (s *Store) Version(ctx context.Context, id string) (domain.WorkflowVersion, error) {
	var r versionRow
	err := s.rd.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return domain.WorkflowVersion{ID: r.ID, WorkflowID: r.WorkflowID, Number: r.Number, Graph: r.Graph,
		Message: r.Message, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}, notFound(err)
}

// ActiveWorkflow pairs an active workflow with its published graph.
type ActiveWorkflow struct {
	Workflow domain.Workflow
	Version  domain.WorkflowVersion
}

// ActiveWorkflows returns every active workflow with a published version.
func (s *Store) ActiveWorkflows(ctx context.Context) ([]ActiveWorkflow, error) {
	var rows []workflowRow
	if err := s.rd.NewSelect().Model(&rows).Where("active = ?", true).Where("published_version_id IS NOT NULL").Scan(ctx); err != nil {
		return nil, err
	}
	var out []ActiveWorkflow
	for _, r := range rows {
		v, err := s.Version(ctx, *r.PublishedVersionID)
		if err != nil {
			continue
		}
		out = append(out, ActiveWorkflow{Workflow: r.toDomain(), Version: v})
	}
	return out, nil
}

// WorkflowsIn loads the workflows of a workspace with their steps, by name.
func (s *Store) WorkflowsIn(ctx context.Context, workspaceID string) ([]domain.Workflow, error) {
	var rows []workflowRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("name", "id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Workflow, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// AllWorkflows loads every workflow (used to resolve test webhooks on drafts).
func (s *Store) AllWorkflows(ctx context.Context) ([]domain.Workflow, error) {
	var rows []workflowRow
	if err := s.rd.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Workflow, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}
