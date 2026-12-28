package api

import (
	"net/http"

	"capivaraflow/internal/domain"
)

// A workspace's quota: members see it with its usage; only instance
// administrators change it, so a workspace cannot raise its own cap.
func (s *Server) getQuota(w http.ResponseWriter, r *http.Request) {
	if !s.quotaWorkspace(w, r, false) {
		return
	}
	if s.Infra == nil {
		writeJSON(w, http.StatusOK, map[string]any{"quota": domain.Quota{}, "used": domain.Usage{}})
		return
	}
	v, err := s.Infra.Workloads().Quota(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) setQuota(w http.ResponseWriter, r *http.Request) {
	if !s.quotaWorkspace(w, r, true) {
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
	v, err := s.Infra.Workloads().SetQuota(r.Context(), wsID(r), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "workspace.quota", Target: wsID(r),
		Details: map[string]any{"cpus": q.CPUs, "memoryMb": q.MemoryMB, "replicas": q.Replicas}})
	writeJSON(w, http.StatusOK, v)
}

// quotaWorkspace checks the workspace in the URL for a quota route: members
// see its quota; instance administrators see and set it whether or not they
// are members. Anyone else gets the 404 of an unknown workspace.
func (s *Server) quotaWorkspace(w http.ResponseWriter, r *http.Request, set bool) bool {
	u := userFrom(r)
	if !keyReaches(r, wsID(r)) {
		writeError(w, http.StatusNotFound, "not_found", "workspace not found")
		return false
	}
	if u.IsAdmin {
		names, err := s.Store.WorkspaceNames(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return false
		}
		if _, ok := names[wsID(r)]; ok || wsID(r) == domain.SystemWorkspaceID {
			return true
		}
		writeError(w, http.StatusNotFound, "not_found", "workspace not found")
		return false
	}
	role, err := s.Store.MemberRole(r.Context(), wsID(r), u.ID)
	if err != nil || !role.Can(domain.ActView) {
		writeError(w, http.StatusNotFound, "not_found", "workspace not found")
		return false
	}
	if set {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server set workspace quotas")
		return false
	}
	return true
}
