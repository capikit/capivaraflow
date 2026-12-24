package infra

import (
	"context"

	"capivaraflow/internal/infra/desk"
)

// Projects organise a workspace's infrastructure the way they organise its
// workflows: a container, domain, job, volume or image definition sits in
// one project or in none. Names stay unique per workspace whatever the
// project, so networks, DNS names, domains and volume mounts, which all refer
// to a resource by its name, are the same after a move.

// WithProject makes the resources created with ctx (and named in no project)
// go into projectID: the assistant uses it for the project it works in.
func WithProject(ctx context.Context, projectID string) context.Context {
	return desk.WithProject(ctx, projectID)
}

// ProjectRef finds a project of the workspace by id or name and returns its
// id; "" and "none" mean no project.
func (m *Manager) ProjectRef(ctx context.Context, ws, ref string) (string, error) {
	return m.records().ProjectRef(ctx, ws, ref)
}

// ProjectName is the name of a project of the workspace ("" for none or
// one that is gone).
func (m *Manager) ProjectName(ctx context.Context, ws, id string) string {
	return m.records().ProjectName(ctx, ws, id)
}
