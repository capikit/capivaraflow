package api

import "net/http"

// listAllRoutes lists the routes of every workspace, the system one
// included, for instance administrators (capi infra routes -A).
func (s *Server) listAllRoutes(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only instance administrators see every workspace")
		return
	}
	list, err := s.Store.Routes(r.Context(), "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.Store.WorkspaceNames(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := s.Infra.RouteViews(list)
	for i := range views {
		views[i].Workspace = names[views[i].WorkspaceID]
	}
	writeJSON(w, http.StatusOK, views)
}
