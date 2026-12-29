package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Projects organise everything a workspace holds: workflows, apps and the
// infrastructure (containers, domains, jobs, volumes, image definitions).
// Names stay unique per workspace whatever the project, so moving a resource
// changes nothing that refers to it by name.

// placed are the kinds of resource kept in capivaraflow's database that sit
// in a project, by their name in the API, with their table and key column.
var placed = map[string]struct {
	model any
	key   string
}{
	"app":       {(*appRow)(nil), "id"},
	"container": {(*serviceRow)(nil), "id"},
	"domain":    {(*infraResourceRow)(nil), "id"},
	"job":       {(*jobRow)(nil), "id"},
	"volume":    {(*volumeRow)(nil), "name"},
	"image":     {(*imageBuildRow)(nil), "id"},
}

// SetProject moves one resource of a workspace (kind as in placed, key its
// id, or its name for a volume) into a project, or out of any with "". The
// caller checks that the project belongs to the workspace.
func (s *Store) SetProject(ctx context.Context, kind, workspaceID, key, projectID string) error {
	p, ok := placed[kind]
	if !ok {
		return fmt.Errorf("unknown kind %q", kind)
	}
	q := s.db.NewUpdate().Model(p.model).Where("workspace_id = ? AND ? = ?", workspaceID, bun.Ident(p.key), key)
	if kind == "volume" && projectID == "" {
		q = q.Set("project_id = NULL")
	} else {
		q = q.Set("project_id = ?", projectID)
	}
	if kind != "volume" {
		q = q.Set("updated_at = ?", now())
	}
	res, err := q.Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ProjectCounts is how many of each kind a project holds.
type ProjectCounts struct {
	Apps       int `json:"apps"`
	Containers int `json:"containers"`
	Domains    int `json:"domains"`
	Jobs       int `json:"jobs"`
	Volumes    int `json:"volumes"`
	Images     int `json:"images"`
	// Other counts secrets, configs, networks, firewalls and builds.
	Other int `json:"other"`
}

// Infra is the number of infrastructure resources.
func (c ProjectCounts) Infra() int {
	return c.Containers + c.Domains + c.Jobs + c.Volumes + c.Images + c.Other
}

// CountInProject counts the apps and infrastructure of a workspace placed in
// a project.
func (s *Store) CountInProject(ctx context.Context, workspaceID, projectID string) (ProjectCounts, error) {
	return countInProject(ctx, s.db, workspaceID, projectID)
}

func countInProject(ctx context.Context, db bun.IDB, workspaceID, projectID string) (ProjectCounts, error) {
	var c ProjectCounts
	for kind, to := range map[string]*int{"app": &c.Apps, "container": &c.Containers,
		"job": &c.Jobs, "image": &c.Images} {
		n, err := db.NewSelect().Model(placed[kind].model).Where("workspace_id = ? AND project_id = ?", workspaceID, projectID).Count(ctx)
		if err != nil {
			return c, err
		}
		*to = int(n)
	}
	// Volumes, domains, secrets, configs, networks and builds are resource rows.
	var rows []struct {
		Kind string
		N    int
	}
	if err := db.NewSelect().Model((*infraResourceRow)(nil)).Column("kind").ColumnExpr("COUNT(*) AS n").
		Where("workspace_id = ? AND project_id = ?", workspaceID, projectID).Group("kind").Scan(ctx, &rows); err != nil {
		return c, err
	}
	for _, r := range rows {
		switch r.Kind {
		case "volume":
			c.Volumes += r.N
		case "domain":
			c.Domains += r.N
		default:
			c.Other += r.N
		}
	}
	return c, nil
}

type projectRow struct {
	bun.BaseModel `bun:"table:projects"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Description   string    `bun:",notnull,type:text"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}

type folderRow struct {
	bun.BaseModel `bun:"table:folders"`
	ID            string    `bun:",pk,type:varchar(64)"`
	ProjectID     string    `bun:",notnull,type:varchar(64)"`
	ParentID      string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}

func (r *projectRow) toDomain() domain.Project {
	return domain.Project{ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Description: r.Description, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (r *folderRow) toDomain() domain.Folder {
	return domain.Folder{ID: r.ID, ProjectID: r.ProjectID, ParentID: r.ParentID, Name: r.Name, CreatedAt: r.CreatedAt}
}

// ProjectSummary is a project with item counts. Tables live in the users'
// own data, so the API fills Tables.
type ProjectSummary struct {
	domain.Project
	Workflows int `json:"workflows"`
	Folders   int `json:"folders"`
	Tables    int `json:"tables"`
	ProjectCounts
	// InfraTotal is every infrastructure resource of the project.
	InfraTotal int `json:"infra"`
}

// ListProjects lists the projects of a workspace, oldest first.
func (s *Store) ListProjects(ctx context.Context, workspaceID string) ([]ProjectSummary, error) {
	var rows []projectRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]ProjectSummary, len(rows))
	for i := range rows {
		out[i].Project = rows[i].toDomain()
		w, _ := s.rd.NewSelect().Model((*workflowRow)(nil)).Where("project_id = ?", rows[i].ID).Count(ctx)
		f, _ := s.rd.NewSelect().Model((*folderRow)(nil)).Where("project_id = ?", rows[i].ID).Count(ctx)
		out[i].Workflows, out[i].Folders = int(w), int(f)
		c, err := s.CountInProject(ctx, workspaceID, rows[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].ProjectCounts, out[i].InfraTotal = c, c.Infra()
	}
	return out, nil
}

// Project loads a project of a workspace.
func (s *Store) Project(ctx context.Context, workspaceID, id string) (domain.Project, error) {
	var r projectRow
	err := s.rd.NewSelect().Model(&r).Where("id = ? AND workspace_id = ?", id, workspaceID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// DefaultProject returns the oldest project of a workspace, creating the
// default one when the workspace has none.
func (s *Store) DefaultProject(ctx context.Context, workspaceID string) (domain.Project, error) {
	var r projectRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		locale, err := ownerLocale(ctx, s.rd, workspaceID)
		if err != nil {
			return domain.Project{}, err
		}
		p := domain.Project{WorkspaceID: workspaceID, Name: domain.FirstProjectName(locale)}
		return p, s.CreateProject(ctx, &p)
	}
	return r.toDomain(), err
}

// CreateProject inserts a project.
func (s *Store) CreateProject(ctx context.Context, p *domain.Project) error {
	return createProject(ctx, s.db, p)
}

func createProject(ctx context.Context, db bun.IDB, p *domain.Project) error {
	p.ID = domain.NewID()
	p.CreatedAt, p.UpdatedAt = now(), now()
	_, err := db.NewInsert().Model(&projectRow{ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Description: p.Description,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}).Exec(ctx)
	return err
}

// UpdateProject renames or re-describes a project.
func (s *Store) UpdateProject(ctx context.Context, p domain.Project) error {
	_, err := s.db.NewUpdate().Model((*projectRow)(nil)).Set("name = ?", p.Name).Set("description = ?", p.Description).
		Set("updated_at = ?", now()).Where("id = ? AND workspace_id = ?", p.ID, p.WorkspaceID).Exec(ctx)
	return err
}

// DeleteProject removes an empty project (no workflows, apps or
// infrastructure); its folders go with it.
func (s *Store) DeleteProject(ctx context.Context, workspaceID, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		n, err := tx.NewSelect().Model((*workflowRow)(nil)).Where("project_id = ?", id).Count(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.Invalid("project", "move or delete its workflows first")
		}
		c, err := countInProject(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		if c.Apps > 0 {
			return domain.Invalid("project", "move or delete its apps first")
		}
		if c.Infra() > 0 {
			return domain.Invalid("project", "move or delete its infrastructure (containers, domains, jobs, volumes, images) first")
		}
		if _, err := tx.NewDelete().Model((*folderRow)(nil)).Where("project_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		_, err = tx.NewDelete().Model((*projectRow)(nil)).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
		return err
	})
}

// ListFolders lists the folders of a project.
func (s *Store) ListFolders(ctx context.Context, projectID string) ([]domain.Folder, error) {
	var rows []folderRow
	if err := s.rd.NewSelect().Model(&rows).Where("project_id = ?", projectID).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Folder, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// Folder loads a folder of a project.
func (s *Store) Folder(ctx context.Context, projectID, id string) (domain.Folder, error) {
	var r folderRow
	err := s.rd.NewSelect().Model(&r).Where("id = ? AND project_id = ?", id, projectID).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// CreateFolder inserts a folder.
func (s *Store) CreateFolder(ctx context.Context, f *domain.Folder) error {
	f.ID = domain.NewID()
	f.CreatedAt = now()
	_, err := s.db.NewInsert().Model(&folderRow{ID: f.ID, ProjectID: f.ProjectID, ParentID: f.ParentID, Name: f.Name, CreatedAt: f.CreatedAt}).Exec(ctx)
	return err
}

// UpdateFolder renames or moves a folder inside its project.
func (s *Store) UpdateFolder(ctx context.Context, f domain.Folder) error {
	_, err := s.db.NewUpdate().Model((*folderRow)(nil)).Set("name = ?", f.Name).Set("parent_id = ?", f.ParentID).
		Where("id = ? AND project_id = ?", f.ID, f.ProjectID).Exec(ctx)
	return err
}

// DeleteFolder removes an empty folder.
func (s *Store) DeleteFolder(ctx context.Context, projectID, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		sub, err := tx.NewSelect().Model((*folderRow)(nil)).Where("parent_id = ?", id).Count(ctx)
		if err != nil {
			return err
		}
		wf, err := tx.NewSelect().Model((*workflowRow)(nil)).Where("folder_id = ?", id).Count(ctx)
		if err != nil {
			return err
		}
		if sub+wf > 0 {
			return domain.Invalid("folder", "the folder is not empty")
		}
		return deleteOne(ctx, tx.NewDelete().Model((*folderRow)(nil)).Where("id = ? AND project_id = ?", id, projectID))
	})
}

// MoveWorkflow places a workflow in a project and folder ("" = project root).
func (s *Store) MoveWorkflow(ctx context.Context, workspaceID, id, projectID, folderID string) error {
	_, err := s.db.NewUpdate().Model((*workflowRow)(nil)).Set("project_id = ?", projectID).Set("folder_id = ?", folderID).
		Set("updated_at = ?", now()).Where("id = ? AND workspace_id = ?", id, workspaceID).Exec(ctx)
	return err
}
