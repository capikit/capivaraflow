package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Projects organise everything a workspace holds: workflows, apps and the
// infrastructure (applications, routes, jobs, volumes, image definitions).
// Names stay unique per workspace whatever the project, so moving a resource
// changes nothing that refers to it by name.

// placed are the kinds of resource kept in capivaraflow's database that sit
// in a project, by their name in the API, with their table and key column.
var placed = map[string]struct {
	model any
	key   string
}{
	"app":         {(*appRow)(nil), "id"},
	"application": {(*serviceRow)(nil), "id"},
	"route":       {(*routeRow)(nil), "id"},
	"job":         {(*jobRow)(nil), "id"},
	"volume":      {(*volumeRow)(nil), "name"},
	"image":       {(*imageBuildRow)(nil), "id"},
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
	Apps         int `json:"apps"`
	Applications int `json:"applications"`
	Routes       int `json:"routes"`
	Jobs         int `json:"jobs"`
	Volumes      int `json:"volumes"`
	Images       int `json:"images"`
}

// Infra is the number of infrastructure resources.
func (c ProjectCounts) Infra() int { return c.Applications + c.Routes + c.Jobs + c.Volumes + c.Images }

// CountInProject counts the apps and infrastructure of a workspace placed in
// a project.
func (s *Store) CountInProject(ctx context.Context, workspaceID, projectID string) (ProjectCounts, error) {
	return countInProject(ctx, s.db, workspaceID, projectID)
}

func countInProject(ctx context.Context, db bun.IDB, workspaceID, projectID string) (ProjectCounts, error) {
	var c ProjectCounts
	for kind, to := range map[string]*int{"app": &c.Apps, "application": &c.Applications, "route": &c.Routes,
		"job": &c.Jobs, "volume": &c.Volumes, "image": &c.Images} {
		n, err := db.NewSelect().Model(placed[kind].model).Where("workspace_id = ? AND project_id = ?", workspaceID, projectID).Count(ctx)
		if err != nil {
			return c, err
		}
		*to = int(n)
	}
	return c, nil
}
