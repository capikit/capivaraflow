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

// moduleTexts answers the translations modules bring for one language.
func (s *Server) moduleTexts(w http.ResponseWriter, r *http.Request) {
	texts := map[string]string{}
	if s.Modules != nil {
		texts = s.Modules.Texts(r.URL.Query().Get("locale"))
	}
	writeJSON(w, http.StatusOK, texts)
}

// moduleIcon serves a module's logo. It comes from whoever wrote the module:
// checked when installed, and here told to run and load nothing even when
// someone opens its address.
func (s *Server) moduleIcon(w http.ResponseWriter, r *http.Request) {
	var b []byte
	if s.Modules != nil {
		b = s.Modules.Logo(chi.URLParam(r, "module"), r.URL.Query().Get("theme") == "dark")
	}
	if b == nil {
		writeError(w, http.StatusNotFound, "not_found", "this module has no logo of its own")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(b)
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
