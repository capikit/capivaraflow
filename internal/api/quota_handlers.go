package api

import (
	"net/http"

	"capivaraflow/internal/domain"
)

// A workspace's quota: members see it with its usage; only instance
// administrators change it, so a workspace cannot raise its own cap.
func (s *Server) getQuota(w http.ResponseWriter, r *http.Request) {
	if s.Infra == nil {
		writeJSON(w, http.StatusOK, map[string]any{"quota": domain.Quota{}, "used": domain.Usage{}})
		return
	}
	v, err := s.Infra.Quota(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) setQuota(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators set workspace quotas")
		return
	}
	if s.Infra == nil {
		s.fail(w, r, domain.Invalid("quota", "infrastructure is unavailable on this server"))
		return
	}
	var q domain.Quota
	if !decode(w, r, &q) {
		return
	}
	q.UpdatedAt = nil
	v, err := s.Infra.SetQuota(r.Context(), wsID(r), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "workspace.quota", Target: wsID(r),
		Details: map[string]any{"cpus": q.CPUs, "memoryMb": q.MemoryMB, "replicas": q.Replicas}})
	writeJSON(w, http.StatusOK, v)
}
