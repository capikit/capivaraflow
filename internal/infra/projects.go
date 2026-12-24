package infra

import (
	"context"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
)

// Projects organise a workspace's infrastructure the way they organise its
// workflows: an application, route, job, volume or image definition sits in
// one project or in none. Names stay unique per workspace whatever the
// project, so networks, DNS names, routes and volume mounts, which all refer
// to a resource by its name, are the same after a move.

// Kinds is every kind of infrastructure resource that sits in a project.
var Kinds = []string{"application", "route", "job", "volume", "image"}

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

func (m *Manager) placeNew(ctx context.Context, ws, asked string, exists bool) (string, error) {
	return m.records().PlaceNew(ctx, ws, asked, exists)
}

// Moved says what a move did.
type Moved struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	From string `json:"from"` // project ids; "" is no project
	To   string `json:"to"`
}

// Move puts an application, route, job, volume or image definition (by id
// or name) into a project of the workspace, or into none with "". Nothing
// else changes: the resource keeps its name, so whatever reaches it by name
// still does, and running containers are left alone.
func (m *Manager) Move(ctx context.Context, ws, kind, ref, projectID string) (Moved, error) {
	if err := m.records().CheckProject(ctx, ws, projectID); err != nil {
		return Moved{}, err
	}
	mv := Moved{Kind: kind, To: projectID}
	key := ""
	switch kind {
	case "application":
		s, err := m.Store.Service(ctx, ws, ref)
		if err != nil {
			return mv, err
		}
		key, mv.Name, mv.From = s.ID, s.Name, s.ProjectID
	case "route":
		r, err := m.Store.Route(ctx, ws, ref)
		if err != nil {
			return mv, err
		}
		key, mv.Name, mv.From = r.ID, r.Name, r.ProjectID
	case "job":
		j, err := m.Store.Job(ctx, ws, ref)
		if err != nil {
			return mv, err
		}
		key, mv.Name, mv.From = j.ID, j.Name, j.ProjectID
	case "image":
		b, err := m.Store.ImageBuild(ctx, ws, ref)
		if err != nil {
			return mv, err
		}
		key, mv.Name, mv.From = b.ID, b.Name, b.ProjectID
	case "volume":
		list, err := m.Store.VolumeEntries(ctx, ws)
		if err != nil {
			return mv, err
		}
		for _, v := range list {
			if v.Name == ref {
				key, mv.Name, mv.From = v.Name, v.Name, v.ProjectID
			}
		}
		if key == "" {
			return mv, domain.ErrNotFound
		}
	default:
		return mv, domain.Invalid("kind", "unknown kind "+kind+": use "+strings.Join(Kinds, ", "))
	}
	if mv.From == mv.To {
		return mv, nil
	}
	return mv, m.Store.SetProject(ctx, kind, ws, key, projectID)
}
