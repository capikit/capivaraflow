// Package infra is the one place that changes infrastructure resources
// (applications, routes, jobs): the REST API, YAML files, the MCP endpoint
// and the assistant all go through it, so the checks and side effects
// (default project, route targets, schedule and route reloads) are the same.
package infra

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/access"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("applications and jobs need containers, which are unavailable on this server")

// Manager changes infrastructure resources. Orch and Jobs are nil when
// containers are unavailable; routes to apps still work then.
type Manager struct {
	Store  *store.Store
	Orch   *orchestrator.Orchestrator
	Jobs   *jobs.Runner
	Routes *routing.Router
	// Firewall is the guard of the routes (nil: firewalls are stored and do nothing).
	Firewall *firewall.Guard
	// TCPPorts are the server ports tcp routes may take (none: no tcp
	// routes).
	TCPPorts routing.TCPPorts
	// Builder builds images; nil when the server cannot build them.
	Builder ImageBuilder
	// Config checks the secrets and configs pods and jobs read, and the
	// registry logins; nil refuses every reference.
	Config *runconfig.Resolver
	// Vault seals secrets; nil refuses them.
	Vault Vault

	builds builds

	// Recorder keeps the event history of applications, jobs and routes;
	// nil lists none.
	Recorder *events.Recorder

	// Engine runs the containers (usage, image collection); nil when
	// containers are unavailable.
	Engine container.Engine
	// ImageGC is the automatic image collection policy.
	ImageGC ImageGC
	// VolumeUploadMax is the largest file one upload writes into a volume
	// (bytes; 0 means DefaultVolumeUploadMax).
	VolumeUploadMax int64
	// BuildContextMax caps an uploaded build context, sent and unpacked
	// (bytes; 0 means DefaultBuildContextMax).
	BuildContextMax int64
	imageGC         imageGCState
}

// access is the part that keeps who may come in.
func (m *Manager) access() *access.Desk {
	return access.New(m.Store, m.Firewall, func(ctx context.Context, ws, name string) bool {
		_, err := m.Store.Route(ctx, ws, name)
		return err == nil
	})
}

// LoadFirewall gives the guard what is declared, at the start of the server
// (see access.Desk.Load).
func (m *Manager) LoadFirewall(ctx context.Context, retry time.Duration, failed func(error)) {
	m.access().Load(ctx, retry, failed)
}

// SaveService creates an application or replaces its desired state (by
// name); changed is false when nothing differs.
func (m *Manager) SaveService(ctx context.Context, svc domain.Service) (domain.Service, bool, error) {
	if m.Orch == nil {
		return svc, false, ErrUnavailable
	}
	var before []string
	cur, getErr := m.Orch.Get(ctx, svc.WorkspaceID, svc.Name)
	if getErr == nil {
		if svc.ProjectID == "" {
			svc.ProjectID = cur.ProjectID
		}
		svc.CreatedBy, svc.WorkflowID = cur.CreatedBy, cur.WorkflowID
		if !domain.IsRollback(ctx) { // a rollback brings back the revision's restart as it was
			keepRestart(&svc, cur)
		}
		before = cur.Secrets()
	}
	if err := svc.Normalize(); err != nil {
		return svc, false, err
	}
	if err := m.checkSecrets(ctx, svc.WorkspaceID, before, svc.Secrets(), runconfig.Of(svc)); err != nil {
		return svc, false, err
	}
	if err := m.checkRegistry(ctx, svc.WorkspaceID, svc.Image, svc.Registry); err != nil {
		return svc, false, err
	}
	pid, err := m.placeNew(ctx, svc.WorkspaceID, svc.ProjectID, getErr == nil)
	if err != nil {
		return svc, false, err
	}
	svc.ID, svc.ProjectID = "", pid
	return m.Orch.Apply(ctx, svc)
}

// keepRestart carries the last restart over to a definition that does not
// say (a file or form never does): it is part of the spec hash, so losing
// it would replace every copy again and make an unchanged file "updated".
func keepRestart(svc *domain.Service, cur domain.Service) {
	if svc.RestartedAt == nil {
		svc.RestartedAt = cur.RestartedAt
	}
}

// SaveRoute creates or replaces a route (by name) after checking that its
// target exists in the workspace, then reloads the router.
func (m *Manager) SaveRoute(ctx context.Context, rt domain.Route) (domain.Route, error) {
	switch {
	case rt.Panel:
		if rt.WorkspaceID != domain.SystemWorkspaceID {
			return rt, domain.Invalid("panel", "only the system workspace has the route of capivaraflow's panel")
		}
	case len(rt.Backends()) > 0:
		if err := m.routeBackends(ctx, &rt); err != nil {
			return rt, err
		}
	case rt.App != "":
		if _, err := m.Store.App(ctx, rt.WorkspaceID, rt.App); err != nil {
			return rt, domain.Invalid("app", "no app "+rt.App+" in this workspace")
		}
	}
	if err := m.routeFree(ctx, rt); err != nil {
		return rt, err
	}
	cur, getErr := m.Store.Route(ctx, rt.WorkspaceID, rt.Name)
	if getErr == nil {
		rt.CreatedBy = cur.CreatedBy
	}
	pid, err := m.placeNew(ctx, rt.WorkspaceID, rt.ProjectID, getErr == nil)
	if err != nil {
		return rt, err
	}
	rt.ID, rt.ProjectID = "", pid
	out, err := m.Store.SaveRoute(ctx, rt)
	if err == nil && !out.TCP() {
		// Its first route claims the domain for the workspace.
		err = m.routeDomain(ctx, out, false)
	}
	if err == nil {
		err = m.ReloadRoutes(ctx)
	}
	return out, err
}

// routeFree refuses an address another workspace already answers (a domain
// belongs to the first workspace that routed it; the answer never says whose
// it is) and the addresses of capivaraflow itself.
func (m *Manager) routeFree(ctx context.Context, rt domain.Route) error {
	if err := rt.Normalize(); err != nil {
		return err
	}
	if rt.TCP() {
		return m.tcpPortFree(ctx, rt)
	}
	if rt.WorkspaceID != domain.SystemWorkspaceID && m.Routes != nil && m.Routes.PanelHost(rt.Host) {
		msg := rt.Host + " is an address of capivaraflow itself; use a domain of your own"
		if !routing.OwnHost(rt.Host) {
			msg += ", or a name under it like shop." + rt.Host
		}
		return domain.Invalid("host", msg)
	}
	all, err := m.Store.Routes(ctx, "")
	if err != nil {
		return err
	}
	for _, o := range all {
		if o.WorkspaceID != rt.WorkspaceID && o.Host == rt.Host {
			return domain.Invalid("host", "the domain "+rt.Host+" is already in use on this server")
		}
	}
	// The domain is this workspace's, or nobody's yet.
	return m.routeDomain(ctx, rt, true)
}

// Route returns a route by id or name.
func (m *Manager) Route(ctx context.Context, ws, ref string) (domain.Route, error) {
	return m.Store.Route(ctx, ws, ref)
}

// DeleteRoute removes a route and reloads the router.
func (m *Manager) DeleteRoute(ctx context.Context, ws, id string) error {
	rt, getErr := m.Store.Route(ctx, ws, id)
	if err := m.Store.DeleteRoute(ctx, ws, id); err != nil {
		return err
	}
	if getErr == nil {
		// Its log goes with it: a new route of the same name starts afresh.
		if err := m.Store.DeleteRouteAccess(ctx, ws, rt.Name); err != nil {
			return err
		}
	}
	return m.ReloadRoutes(ctx)
}

// ReloadRoutes makes route changes take effect.
func (m *Manager) ReloadRoutes(ctx context.Context) error {
	if m.Routes == nil {
		return nil
	}
	return m.Routes.Reload(ctx)
}

// SaveJob creates or replaces a job (by name) and updates the schedules.
func (m *Manager) SaveJob(ctx context.Context, j domain.Job) (domain.Job, error) {
	var before []string
	cur, getErr := m.Store.Job(ctx, j.WorkspaceID, j.Name)
	if getErr == nil {
		j.CreatedBy = cur.CreatedBy
		before = cur.Secrets()
	}
	if err := j.Normalize(); err != nil {
		return j, err
	}
	if err := m.checkJobQuota(ctx, j); err != nil {
		return j, err
	}
	if err := m.checkSecrets(ctx, j.WorkspaceID, before, j.Secrets(), runconfig.OfJob(j)); err != nil {
		return j, err
	}
	if err := m.checkRegistry(ctx, j.WorkspaceID, j.Image, j.Registry); err != nil {
		return j, err
	}
	pid, err := m.placeNew(ctx, j.WorkspaceID, j.ProjectID, getErr == nil)
	if err != nil {
		return j, err
	}
	j.ID, j.ProjectID = "", pid
	out, err := m.Store.SaveJob(ctx, j)
	if err == nil {
		m.SyncJobs(ctx)
	}
	return out, err
}

// Job returns a job by id or name.
func (m *Manager) Job(ctx context.Context, ws, ref string) (domain.Job, error) {
	return m.Store.Job(ctx, ws, ref)
}

// DeleteJob removes a job and its schedule.
func (m *Manager) DeleteJob(ctx context.Context, ws, id string) error {
	if err := m.Store.DeleteJob(ctx, ws, id); err != nil {
		return err
	}
	m.SyncJobs(ctx)
	return nil
}

// SyncJobs makes schedule changes take effect.
func (m *Manager) SyncJobs(ctx context.Context) {
	if m.Jobs != nil {
		m.Jobs.Sync(ctx)
	}
}

// RunJob starts a run of a job, found by name.
func (m *Manager) RunJob(ctx context.Context, ws, name string) (domain.JobRun, error) {
	if m.Jobs == nil {
		return domain.JobRun{}, ErrUnavailable
	}
	j, err := m.Store.Job(ctx, ws, name)
	if err != nil {
		return domain.JobRun{}, fmt.Errorf("no job named %q", name)
	}
	return m.Jobs.Launch(ctx, j, "manual", nil)
}

// Runs returns a job's latest runs, found by name.
func (m *Manager) Runs(ctx context.Context, ws, name string, limit int) ([]domain.JobRun, error) {
	j, err := m.Store.Job(ctx, ws, name)
	if err != nil {
		return nil, fmt.Errorf("no job named %q", name)
	}
	return m.Store.JobRuns(ctx, j.ID, limit)
}

// Check is what a route answered to a test request.
type Check struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	Body   string `json:"body"`
	Note   string `json:"note,omitempty"`
}

// CheckRoute sends a GET for path (below the route's prefix) through the
// router, as a visitor would, and returns the answer.
func (m *Manager) CheckRoute(ctx context.Context, ws, name, path string) (Check, error) {
	rt, err := m.Store.Route(ctx, ws, name)
	if err != nil {
		return Check{}, fmt.Errorf("no route named %q", name)
	}
	if rt.TCP() {
		return m.checkTCP(ctx, rt)
	}
	host := rt.Host
	full := strings.TrimSuffix(rt.Path, "/") + "/" + strings.TrimPrefix(path, "/")
	// Built from a parsed address: a path that is not one (a space in it)
	// is refused here, where httptest's request would panic.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://route.invalid"+full, nil)
	if err != nil || strings.ContainsAny(full, " \t\r\n") {
		return Check{}, domain.Invalid("path", "not a path a request can carry")
	}
	c := Check{URL: "http://" + host + full}
	if rt.Panel {
		c.Status, c.Note = http.StatusOK, "capivaraflow's own panel answers at this address"
		return c, nil
	}
	if rt.App != "" {
		a, err := m.Store.App(ctx, ws, rt.App)
		if err != nil {
			c.Status, c.Note = http.StatusNotFound, "the app "+rt.App+" does not exist"
			return c, nil
		}
		// What a visitor who is not signed in gets.
		switch a.Access {
		case domain.AppPublic:
			c.Status, c.Note = http.StatusOK, "capivaraflow serves the app "+rt.App+" at this address, open to anyone"
		case domain.AppRestricted:
			c.Status, c.Note = http.StatusUnauthorized, "capivaraflow serves the app "+rt.App+" at this address, but only members and people with a personal link can open it: set the app's access to public to open it to anyone"
		default:
			c.Status, c.Note = http.StatusUnauthorized, "capivaraflow serves the app "+rt.App+" at this address, but visitors are asked to sign in: set the app's access to public to open it to anyone"
		}
		return c, nil
	}
	if m.Routes == nil {
		return c, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req.RequestURI, req.RemoteAddr = req.URL.RequestURI(), "127.0.0.1:0"
	req = routing.Quiet(req.WithContext(ctx))
	req.Host = host
	rec := httptest.NewRecorder()
	m.Routes.Wrap(http.NotFoundHandler()).ServeHTTP(rec, req)
	body := rec.Body.String()
	if len(body) > 2000 {
		body = body[:2000] + "..."
	}
	c.Status, c.Body = rec.Code, body
	return c, nil
}
