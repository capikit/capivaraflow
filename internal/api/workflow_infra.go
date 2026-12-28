package api

import (
	"fmt"
	"net/http"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/resource"
)

// A workflow's infrastructure (see infra/managed.go): the resources its
// steps declare are applied when it is published; the plan says what
// publishing would change; deleting the workflow keeps or deletes them.

func wfRef(wf domain.Workflow) infra.WorkflowRef { return infra.WorkflowRef{ID: wf.ID, Name: wf.Name} }

// declareInfra makes the workspace's infrastructure match the steps of a
// workflow's graph (dry: only say what would change).
func (s *Server) declareInfra(r *http.Request, wf domain.Workflow, dry bool) ([]infra.Outcome, error) {
	decl, err := infra.Declarations(wf.Graph)
	if err != nil {
		return nil, err
	}
	if s.Infra == nil {
		if len(decl) > 0 {
			return nil, fmt.Errorf("%w: infrastructure is unavailable on this server", domain.ErrConflict)
		}
		return nil, nil
	}
	for _, d := range decl { // the files of a run make no secret that their step does not name
		if d.Object.Kind == "secret" && runFrom(r) != nil {
			if why := secretRefusal(r, d.Object.Name); why != "" {
				return nil, domain.Invalid("secrets", why)
			}
		}
	}
	out, err := s.Infra.Declare(infraCtx(r), wsID(r), wfRef(wf), decl, s.infraOpts(r, dry))
	for _, o := range out {
		s.auditOutcome(r, o, "workflow")
	}
	return out, err
}

// infraPlan says what publishing the draft would change in the
// infrastructure.
func (s *Server) infraPlan(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	out, err := s.declareInfra(r, wf, true)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]any{"results": nonNil(out), "error": errorBody(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": nonNil(out)})
}

// workflowInfra lists the resources a workflow manages.
func (s *Server) workflowInfra(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	list := []resource.Object{}
	if s.Infra != nil {
		got, err := s.Infra.Managed(r.Context(), wsID(r), wf.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		list = append(list, got...)
	}
	writeJSON(w, http.StatusOK, list)
}

// releaseInfra deals with a deleted workflow's resources: kept (no owner)
// or deleted ("delete"; volumes and secrets are kept all the same). With
// resources to deal with and no choice, the deletion is refused with the
// list, so the person is asked.
func (s *Server) releaseInfra(w http.ResponseWriter, r *http.Request, wf domain.Workflow) bool {
	if s.Infra == nil {
		return true
	}
	held, err := s.Infra.Managed(r.Context(), wsID(r), wf.ID)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	if len(held) == 0 {
		return true
	}
	choice := r.URL.Query().Get("resources")
	switch choice {
	case "keep", "delete":
	case "":
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "has_resources",
			"message": "this workflow manages infrastructure: say what to do with it (resources=keep or resources=delete; volumes and secrets are always kept)"},
			"resources": held})
		return false
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid", "message": "resources is keep or delete", "field": "resources"}})
		return false
	}
	out, err := s.Infra.Release(infraCtx(r), wsID(r), wfRef(wf), choice == "delete", s.infraOpts(r, false))
	for _, o := range out {
		s.auditOutcome(r, o, "workflow")
	}
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// orphans lists the resources workflows let go that nobody has taken.
func (s *Server) orphans(w http.ResponseWriter, r *http.Request) {
	list := []resource.Object{}
	if s.Infra != nil {
		got, err := s.Infra.Orphans(r.Context(), wsID(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		list = append(list, got...)
	}
	writeJSON(w, http.StatusOK, list)
}
