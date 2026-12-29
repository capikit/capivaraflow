package api

import (
	"net/http"
	"time"

	"capivaraflow/internal/autodeploy"
)

// listManifests reports the manifests folder: where it is and what each
// file did (administrators: the folder is on the server's disk).
func (s *Server) listManifests(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server see the manifests folder")
		return
	}
	if s.Manifests == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "files": []autodeploy.File{}})
		return
	}
	var scanned *time.Time
	if t := s.Manifests.LastScan(); !t.IsZero() {
		scanned = &t
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "dir": s.Manifests.Dir, "files": s.Manifests.Files(), "scannedAt": scanned})
}
