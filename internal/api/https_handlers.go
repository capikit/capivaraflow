package api

import (
	"net/http"

	"capivaraflow/internal/dnscert"
	"capivaraflow/internal/domain"
)

// HTTPS on a private network (a certificate proved through DNS) belongs to
// instance administrators: it changes how the whole server is reached.
func (s *Server) httpsAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server change the server's HTTPS")
		return false
	}
	if s.HTTPS == nil {
		writeError(w, http.StatusNotFound, "not_found", "HTTPS through DNS is not available on this server")
		return false
	}
	return true
}

func (s *Server) getHTTPS(w http.ResponseWriter, r *http.Request) {
	if !s.httpsAdmin(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.HTTPS.Status())
}

func (s *Server) saveHTTPS(w http.ResponseWriter, r *http.Request) {
	if !s.httpsAdmin(w, r) {
		return
	}
	var in dnscert.Settings
	if !decode(w, r, &in) {
		return
	}
	if err := s.HTTPS.Configure(r.Context(), in); err != nil {
		s.fail(w, r, err)
		return
	}
	st := s.HTTPS.Status()
	s.auditEvent(r, domain.AuditEvent{Action: "instance.https.settings",
		Details: map[string]any{"provider": st.Provider, "domain": st.Domain}})
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) disableHTTPS(w http.ResponseWriter, r *http.Request) {
	if !s.httpsAdmin(w, r) {
		return
	}
	was := s.HTTPS.Status()
	if err := s.HTTPS.Disable(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if was.Enabled {
		s.auditEvent(r, domain.AuditEvent{Action: "instance.https.off", Details: map[string]any{"domain": was.Domain}})
	}
	writeJSON(w, http.StatusOK, s.HTTPS.Status())
}

func (s *Server) renewHTTPS(w http.ResponseWriter, r *http.Request) {
	if !s.httpsAdmin(w, r) {
		return
	}
	if err := s.HTTPS.Renew(); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.HTTPS.Status())
}
