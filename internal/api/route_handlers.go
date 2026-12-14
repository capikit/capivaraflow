package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"llmflow/internal/domain"
)

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Routes(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

// saveRoute creates a route (POST) or replaces one (PUT /routes/{rid}),
// after checking that its target exists in this workspace.
func (s *Server) saveRoute(w http.ResponseWriter, r *http.Request) {
	var rt domain.Route
	if !decode(w, r, &rt) {
		return
	}
	action := "route.create"
	if rid := chi.URLParam(r, "rid"); rid != "" {
		cur, err := s.Store.Route(r.Context(), wsID(r), rid)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		rt.Name, rt.CreatedBy, action = cur.Name, cur.CreatedBy, "route.update"
	} else {
		rt.CreatedBy = userFrom(r).ID
		if _, err := s.Store.Route(r.Context(), wsID(r), rt.Name); err == nil {
			s.fail(w, r, domain.Invalid("name", "a route with this name exists"))
			return
		}
	}
	rt.ID, rt.WorkspaceID = "", wsID(r)
	switch {
	case rt.Service != "":
		if _, err := s.Store.Service(r.Context(), rt.WorkspaceID, rt.Service); err != nil {
			s.fail(w, r, domain.Invalid("service", "no application named "+rt.Service+" in this workspace"))
			return
		}
	case rt.App != "":
		if _, err := s.Store.App(r.Context(), rt.WorkspaceID, rt.App); err != nil {
			s.fail(w, r, domain.Invalid("app", "no app "+rt.App+" in this workspace"))
			return
		}
	}
	out, err := s.Store.SaveRoute(r.Context(), rt)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.reloadRoutes(r)
	s.auditEvent(r, domain.AuditEvent{Action: action, Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"host": out.Host, "path": out.Path, "service": out.Service, "app": out.App}})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteRoute(w http.ResponseWriter, r *http.Request) {
	rt, err := s.Store.Route(r.Context(), wsID(r), chi.URLParam(r, "rid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.DeleteRoute(r.Context(), rt.WorkspaceID, rt.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.reloadRoutes(r)
	s.auditEvent(r, domain.AuditEvent{Action: "route.delete", Target: rt.Name, TargetName: rt.Name, ProjectID: rt.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reloadRoutes(r *http.Request) {
	if s.Routes != nil {
		if err := s.Routes.Reload(r.Context()); err != nil {
			s.Log.Warn("routes: reload", "error", err)
		}
	}
}
