package api

import (
	"context"
	"net/http"
	"strings"

	"capivaraflow/internal/domain"
)

// revisionCtx says who changes an application and from where, so the
// revision the change makes records it: the CLI (capi infra/ctl), an
// external agent over MCP, another API client, or else the page's form.
// source overrides that guess when set (restart, rollback, file).
func revisionCtx(ctx context.Context, r *http.Request, source string) context.Context {
	if source == "" {
		switch {
		case r.Header.Get("User-Agent") == "capivaraflow-ctl":
			source = domain.RevisionCLI
		case viaMCP(r):
			source = domain.RevisionMCP
		case strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "):
			source = domain.RevisionAPI
		default:
			source = domain.RevisionForm
		}
	}
	return domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: source, Actor: userFrom(r).ID})
}

// serviceRevisions lists an application's kept revisions, newest first,
// with the names of who made them.
func (s *Server) serviceRevisions(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	list, err := s.Infra.Revisions(r.Context(), svc.WorkspaceID, svc.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := map[string]string{}
	for i := range list {
		a := list[i].Actor
		if a == "" || a == domain.ActorSystem {
			continue
		}
		if _, seen := names[a]; !seen {
			names[a] = ""
			if u, err := s.Store.UserByID(r.Context(), a); err == nil {
				names[a] = u.Name
				if names[a] == "" {
					names[a] = u.Email
				}
			}
		}
		list[i].ActorName = names[a]
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

// rollbackService brings back an older revision of an application
// ({"revision": N}; 0 or no body: the one before the current).
func (s *Server) rollbackService(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	var body struct {
		Revision int `json:"revision"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	ctx := revisionCtx(secretsCtx(r), r, domain.RevisionRollback)
	out, target, err := s.Infra.Rollback(ctx, svc.WorkspaceID, svc.ID, body.Revision)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.service.rolled-back", Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"from": svc.Revision, "to": target.Number, "revision": out.Revision, "image": out.Image}})
	writeJSON(w, http.StatusOK, serviceView{out, s.Orchestrator.Status(out)})
}
