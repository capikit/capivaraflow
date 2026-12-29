package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/nodes"
)

// ctxInternal marks a request the server makes to its own API (the
// manifests folder, a workflow's step that applies files): it acts as the
// given user and never crossed the network, so no token or cookie is
// checked. Only code in this process can set a context value; nothing from
// a client can.
type internalCaller struct {
	user domain.User
	via  string
	run  *Run // the workflow run that asks, if one does
}

// Run is a workflow run that changes things through the API, with the
// rights of the person it acts as and no more: what it applies was written
// by whoever writes its files.
type Run struct {
	WorkflowID  string
	ExecutionID string
	Step        string   // the name of the step that asks
	Callers     []string // the workflows that called this one, running too
	// Secrets are the ones it may change or hand to programs, when the
	// person it acts as manages secrets.
	Secrets []string
	// Assistant: the assistant started the run. It hands over no secret and
	// publishes nothing, which it never decides.
	Assistant bool
}

const ctxInternal ctxKey = 100

// InProcess returns a transport that serves requests with this server's own
// router, acting as user; via names the caller in the audit log. Like an API
// key, it cannot reach routes that need a person signed in to the panel.
func (s *Server) InProcess(user domain.User, via string) http.RoundTripper {
	return s.inProcess(internalCaller{user: user, via: via})
}

// InProcessRun is InProcess for a step of a running workflow.
func (s *Server) InProcessRun(user domain.User, run Run) http.RoundTripper {
	return s.inProcess(internalCaller{user: user, via: "workflow", run: &run})
}

func (s *Server) inProcess(c internalCaller) http.RoundTripper {
	return roundTrip(func(req *http.Request) (*http.Response, error) {
		ctx := context.WithValue(req.Context(), chi.RouteCtxKey, nil)
		ctx = context.WithValue(ctx, ctxInternal, c)
		in := req.Clone(ctx)
		in.RequestURI = req.URL.RequestURI()
		in.RemoteAddr = "127.0.0.1:0"
		in.Header.Del("Authorization")
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, in)
		res := rec.Result()
		res.Request = req
		return res, nil
	})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func internalFrom(r *http.Request) (internalCaller, bool) {
	c, ok := r.Context().Value(ctxInternal).(internalCaller)
	return c, ok
}

// runFrom is the workflow run a request comes from, nil for any other.
func runFrom(r *http.Request) *Run {
	c, _ := internalFrom(r)
	return c.run
}

// sign says in the activity which run of which workflow made a change, as
// for what its other steps do. The person it acted as stays in the event.
func (run *Run) sign(ev *domain.AuditEvent) {
	ev.Actor, ev.WorkflowID, ev.ExecutionID, ev.IP = domain.ActorWorkflow, run.WorkflowID, run.ExecutionID, ""
	details := map[string]any{"node": run.Step}
	maps.Copy(details, ev.Details)
	ev.Details = details
}

// allowSecrets lets the run's files hand over the secrets its step names.
func (run *Run) allowSecrets(ctx context.Context) context.Context {
	if run.Assistant {
		return infra.AllowOnlySecrets(ctx, nil, "the assistant started this run, and then no file may use a secret (%s): run it yourself")
	}
	return infra.AllowOnlySecrets(ctx, run.Secrets,
		"the step does not let its files use the secret %s: name it there, in “Secrets the files may use” (secrets: in a workflow file)")
}

// mayChange refuses the files of a run a workflow they may not change: one
// that is running this step, or any that applies files. Otherwise a
// workflow could go on changing itself, or two of them each other, and
// whoever writes the files could say what files may do. A person applies
// those.
func (run *Run) mayChange(existing *domain.Workflow, name string, next domain.Graph) error {
	const byHand = "a person applies its file (capi apply -f FILE --publish)"
	why := ""
	switch {
	case run.Assistant:
		why = "would change, and a run the assistant started publishes no workflow: run it yourself"
	case existing != nil && (existing.ID == run.WorkflowID || slices.Contains(run.Callers, existing.ID)):
		why = "is running this step, and a workflow does not change itself: " + byHand
	case appliesFiles(next) || existing != nil && appliesFiles(existing.Graph):
		why = "applies files too, and files do not change a workflow that does: " + byHand
	default:
		return nil
	}
	return domain.Invalid("", fmt.Sprintf("the workflow %q %s", name, why))
}

func appliesFiles(g domain.Graph) bool {
	return slices.ContainsFunc(g.Nodes, func(n domain.Node) bool { return n.Type == nodes.ApplyFiles })
}
