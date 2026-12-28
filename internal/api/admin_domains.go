package api

import (
	"net/http"

	"capivaraflow/internal/infra/resource"
)

// domainEverywhere is a domain in the list of every workspace.
type domainEverywhere struct {
	Workspace   string          `json:"workspace"` // its name
	WorkspaceID string          `json:"workspaceId"`
	Domain      resource.Object `json:"domain"`
}

// listAllDomains lists the domains of every workspace, the system one
// included, for instance administrators.
func (s *Server) listAllDomains(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server see every workspace")
		return
	}
	list, in, err := s.Infra.AllDomains(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.Store.WorkspaceNames(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]domainEverywhere, len(list))
	for i, o := range list {
		out[i] = domainEverywhere{Domain: o, Workspace: names[in[i]], WorkspaceID: in[i]}
	}
	writeJSON(w, http.StatusOK, out)
}
