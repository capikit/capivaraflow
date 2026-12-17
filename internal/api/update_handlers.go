package api

import (
	"net/http"

	"capivaraflow/internal/domain"
)

// updateStatus tells instance administrators whether a newer release exists.
// ?refresh=1 looks it up again now.
func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators manage updates")
		return
	}
	if s.Updates == nil {
		writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "disabled": true})
		return
	}
	writeJSON(w, http.StatusOK, s.Updates.Status(r.Context(), r.URL.Query().Get("refresh") == "1"))
}

// requestUpdate asks the system updater to install a release the
// administrator approved. capivaraflow restarts when it is installed.
func (s *Server) requestUpdate(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators manage updates")
		return
	}
	var in struct {
		Version string `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.Updates == nil {
		s.fail(w, r, domain.Invalid("version", "update checks are turned off on this server"))
		return
	}
	// A copy of everything first: a release may change the database, and the
	// backup is the way back to the data as it was.
	backupName := ""
	if s.Backups != nil && s.Updates.CanRequest(in.Version) == nil {
		info, err := s.Backups.Create(r.Context(), "update")
		if err != nil {
			s.fail(w, r, domain.Invalid("version", "the backup before updating failed, so nothing was installed: "+err.Error()))
			return
		}
		backupName = info.Name
	}
	if err := s.Updates.Request(in.Version); err != nil {
		s.fail(w, r, domain.Invalid("version", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.update", Target: in.Version, TargetName: in.Version,
		Details: map[string]any{"from": s.Version, "backup": backupName}})
	writeJSON(w, http.StatusAccepted, map[string]any{"requested": in.Version, "backup": backupName})
}

// updateReleases lists the releases this server can install, newest first,
// with the one it runs. ?refresh=1 looks them up again now.
func (s *Server) updateReleases(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators manage updates")
		return
	}
	if s.Updates == nil {
		writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "disabled": true, "releases": []any{}})
		return
	}
	list, err := s.Updates.Releases(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, http.StatusBadGateway, "releases", "the releases could not be listed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "releases": list})
}
