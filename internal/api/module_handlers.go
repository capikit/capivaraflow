package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/modules"
)

// listModules lists installed node modules. Everyone signed in sees them:
// their steps are in everyone's palette.
func (s *Server) listModules(w http.ResponseWriter, r *http.Request) {
	if s.Modules == nil {
		writeJSON(w, http.StatusOK, []modules.Info{})
		return
	}
	writeJSON(w, http.StatusOK, s.Modules.List())
}

// installModule downloads and installs a module for the whole instance.
func (s *Server) installModule(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators install modules")
		return
	}
	var in struct {
		Source string `json:"source"`
	}
	if !decode(w, r, &in) || s.Modules == nil {
		return
	}
	info, err := s.Modules.Install(r.Context(), in.Source)
	if err != nil {
		s.fail(w, r, domain.Invalid("source", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.install", Target: info.Module, TargetName: info.Name,
		Details: map[string]any{"version": info.Version, "source": in.Source, "hosts": info.Hosts}})
	s.reloadTriggers() // its triggers may be new, or gone
	writeJSON(w, http.StatusOK, info)
}

// removeModule uninstalls a module.
func (s *Server) removeModule(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators remove modules")
		return
	}
	id := chi.URLParam(r, "module")
	if s.Modules == nil {
		return
	}
	if err := s.Modules.Remove(id); err != nil {
		// Refused too while active workflows start with its triggers.
		s.fail(w, r, domain.Invalid("module", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.remove", Target: id, TargetName: id})
	s.reloadTriggers()
	w.WriteHeader(http.StatusNoContent)
}
