package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

// Projects across the workspace: the lists of apps and infrastructure take
// ?project=ID|NAME (or ?project=none for what is in no project), and each
// resource has a move.

// projectFilter reads ?project= (or the older ?projectId=): all is true when
// the list is not filtered, otherwise id is the project kept ("" = none).
func (s *Server) projectFilter(r *http.Request) (id string, all bool, err error) {
	want := strings.TrimSpace(r.URL.Query().Get("project"))
	if want == "" {
		want = strings.TrimSpace(r.URL.Query().Get("projectId"))
	}
	if want == "" {
		return "", true, nil
	}
	if want == "none" {
		return "", false, nil
	}
	p, err := s.projectRef(r.Context(), wsID(r), want)
	return p.ID, false, err
}

// inProject keeps the items of one project.
func inProject[T any](list []T, project string, all bool, of func(T) string) []T {
	if all {
		return nonNil(list)
	}
	out := make([]T, 0, len(list))
	for _, x := range list {
		if of(x) == project {
			out = append(out, x)
		}
	}
	return out
}

// moveInput is the body of a move: the project to put the resource in, or
// "" for no project.
type moveInput struct {
	ProjectID *string `json:"projectId"`
}

func (s *Server) readMove(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in moveInput
	if !decode(w, r, &in) {
		return "", false
	}
	if in.ProjectID == nil {
		s.fail(w, r, domain.Invalid("projectId", `required: a project id, or "" for no project`))
		return "", false
	}
	return strings.TrimSpace(*in.ProjectID), true
}

// moveInfra moves an application, route, job, volume or image definition
// (named by the URL parameter param) into another project.
func (s *Server) moveInfra(kind, param string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		to, ok := s.readMove(w, r)
		if !ok {
			return
		}
		mv, err := s.Infra.Move(r.Context(), wsID(r), kind, chi.URLParam(r, param), to)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if mv.From != mv.To {
			s.auditEvent(r, domain.AuditEvent{Action: "infra." + kind + ".move", Target: mv.Name, TargetName: mv.Name, ProjectID: mv.To,
				Details: map[string]any{"from": mv.From, "to": mv.To}})
		}
		writeJSON(w, http.StatusOK, mv)
	}
}

// moveApp moves an app into another project.
func (s *Server) moveApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	to, ok := s.readMove(w, r)
	if !ok {
		return
	}
	if err := s.checkProjectID(r, to); err != nil {
		s.fail(w, r, err)
		return
	}
	if to != a.ProjectID {
		if err := s.Store.SetProject(r.Context(), "app", a.WorkspaceID, a.ID, to); err != nil {
			s.fail(w, r, err)
			return
		}
		s.auditEvent(r, domain.AuditEvent{Action: "app.move", Target: a.ID, TargetName: a.Name, ProjectID: to,
			Details: map[string]any{"from": a.ProjectID, "to": to}})
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": "app", "name": a.Slug, "from": a.ProjectID, "to": to})
}

// checkProjectID refuses a project id that is not one of the workspace's.
func (s *Server) checkProjectID(r *http.Request, id string) error {
	if id == "" {
		return nil
	}
	if _, err := s.Store.Project(r.Context(), wsID(r), id); err != nil {
		return domain.Invalid("projectId", "unknown project")
	}
	return nil
}
