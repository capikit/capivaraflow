package api

import (
	"context"
	"net/http"
	"strings"

	"capivaraflow/internal/domain"
)

// revisionCtx says who changes an application and from where, so the
// revision the change makes records it: a workflow's step, the CLI (capi
// infra/ctl), an external agent over MCP, another API client, or else the
// page's form.
// source overrides that guess when set (restart, rollback, file).
func revisionCtx(ctx context.Context, r *http.Request, source string) context.Context {
	if source == "" {
		switch {
		case runFrom(r) != nil:
			source = domain.RevisionWorkflow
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
