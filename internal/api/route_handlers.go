package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"llmflow/internal/domain"
	"llmflow/internal/infra"
)

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Routes(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Infra.RouteViews(list))
}

// getRoute returns one route, by id or name.
func (s *Server) getRoute(w http.ResponseWriter, r *http.Request) {
	rt, err := s.Infra.Route(r.Context(), wsID(r), chi.URLParam(r, "rid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

// saveRoute creates a route (POST) or replaces one (PUT /routes/{rid}).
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
		rt.Name, action = cur.Name, "route.update"
	} else if _, err := s.Store.Route(r.Context(), wsID(r), rt.Name); err == nil {
		s.fail(w, r, domain.Invalid("name", "a route with this name exists"))
		return
	}
	rt.WorkspaceID, rt.CreatedBy = wsID(r), userFrom(r).ID
	out, err := s.Infra.SaveRoute(r.Context(), rt)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: action, Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"host": out.Host, "path": out.Path, "service": out.Service, "app": out.App, "tls": out.TLS}})
	writeJSON(w, http.StatusOK, s.Infra.RouteViews([]domain.Route{out})[0])
}

func (s *Server) deleteRoute(w http.ResponseWriter, r *http.Request) {
	rt, err := s.Store.Route(r.Context(), wsID(r), chi.URLParam(r, "rid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Infra.DeleteRoute(r.Context(), rt.WorkspaceID, rt.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "route.delete", Target: rt.Name, TargetName: rt.Name, ProjectID: rt.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

// checkRoute sends a test GET through a route, as a visitor would
// (?path= below the route's prefix), and returns the answer.
func (s *Server) checkRoute(w http.ResponseWriter, r *http.Request) {
	rt, err := s.Store.Route(r.Context(), wsID(r), chi.URLParam(r, "rid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.Infra.CheckRoute(r.Context(), rt.WorkspaceID, rt.Name, r.URL.Query().Get("path"))
	if errors.Is(err, infra.ErrUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}
