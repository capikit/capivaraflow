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
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/manifest"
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
	// Builder builds images; nil when the server cannot build them.
	Builder ImageBuilder
	// Config checks the connections applications and jobs read; nil
	// refuses every reference to a connection.
	Config *runconfig.Resolver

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

// Result says what an apply did.
type Result struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Action  string `json:"action"` // created | updated | unchanged
	DryRun  bool   `json:"dryRun,omitempty"`
	Message string `json:"message"`
	// Secrets names the connections the resource reads (never values).
	Secrets []string `json:"secrets,omitempty"`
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
	case rt.Service != "":
		if _, err := m.Store.Service(ctx, rt.WorkspaceID, rt.Service); err != nil {
			return rt, domain.Invalid("service", "no application named "+rt.Service+" in this workspace")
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
	return nil
}

// Route returns a route by id or name.
func (m *Manager) Route(ctx context.Context, ws, ref string) (domain.Route, error) {
	return m.Store.Route(ctx, ws, ref)
}

// DeleteRoute removes a route and reloads the router.
func (m *Manager) DeleteRoute(ctx context.Context, ws, id string) error {
	if err := m.Store.DeleteRoute(ctx, ws, id); err != nil {
		return err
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

// Apply applies an application, route, job or image file to a workspace.
// Applying the same file twice changes nothing. A file that names a project
// (project:, by name) puts the resource there; one that names none leaves
// it where it is (a new one goes into the project of the context, if any).
func (m *Manager) Apply(ctx context.Context, ws, userID string, data []byte, dryRun bool) (Result, error) {
	kind, err := manifest.Kind(data)
	if err != nil {
		return Result{}, err
	}
	res := Result{Kind: kind, DryRun: dryRun}
	project, err := m.ProjectRef(ctx, ws, manifest.FileProject(data))
	if err != nil {
		return res, err
	}
	if project == "" && manifest.FileProject(data) == "none" {
		return res, domain.Invalid("project", "a file names a project by its name; leave project: out to keep the resource where it is")
	}
	ctx = withSource(ctx, domain.RevisionYAML, userID) // revisions.go
	done := func(exists, same bool) (Result, error) {
		switch {
		case same:
			res.Action = "unchanged"
		case exists:
			res.Action = "updated"
		default:
			res.Action = "created"
		}
		verb := res.Action
		if dryRun && !same {
			verb = "would be " + verb
		}
		res.Message = fmt.Sprintf("%s %q %s", kind, res.Name, verb)
		return res, nil
	}
	// moveOnly handles a file whose resource is unchanged but which names
	// another project: the resource is moved, nothing else happens.
	moveOnly := func() (Result, error) {
		if !dryRun {
			if _, err := m.Move(ctx, ws, kind, res.Name, project); err != nil {
				return res, err
			}
		}
		return done(true, false)
	}
	elsewhere := func(exists bool, curProject string) bool {
		return exists && project != "" && project != curProject
	}
	switch kind {
	case "application":
		svc, err := manifest.ParseApplication(data)
		if err != nil {
			return res, err
		}
		svc.WorkspaceID, svc.CreatedBy, svc.ProjectID, res.Name, res.Secrets = ws, userID, project, svc.Name, svc.Secrets()
		cur, getErr := m.Store.Service(ctx, ws, svc.Name)
		exists := getErr == nil
		if exists {
			keepRestart(&svc, cur)
		}
		same := exists && cur.SameDesired(svc)
		if dryRun && !same {
			if err := m.checkSecrets(ctx, ws, cur.Secrets(), svc.Secrets(), runconfig.Of(svc)); err != nil {
				return res, err
			}
			if err := m.checkRegistry(ctx, ws, svc.Image, svc.Registry); err != nil {
				return res, err
			}
		}
		if same && elsewhere(exists, cur.ProjectID) {
			return moveOnly()
		}
		if same || dryRun {
			return done(exists, same)
		}
		if _, _, err := m.SaveService(ctx, svc); err != nil {
			return res, err
		}
		return done(exists, false)
	case "route":
		rt, err := manifest.ParseRoute(data)
		if err != nil {
			return res, err
		}
		rt.WorkspaceID, rt.CreatedBy, rt.ProjectID, res.Name = ws, userID, project, rt.Name
		cur, getErr := m.Store.Route(ctx, ws, rt.Name)
		exists := getErr == nil
		same := exists && sameExport(manifest.ExportRoute, cur, rt)
		if same && elsewhere(exists, cur.ProjectID) {
			return moveOnly()
		}
		if same || dryRun {
			return done(exists, same)
		}
		if _, err := m.SaveRoute(ctx, rt); err != nil {
			return res, err
		}
		return done(exists, false)
	case "job":
		j, err := manifest.ParseJob(data)
		if err != nil {
			return res, err
		}
		j.WorkspaceID, j.CreatedBy, j.ProjectID, res.Name, res.Secrets = ws, userID, project, j.Name, j.Secrets()
		cur, getErr := m.Store.Job(ctx, ws, j.Name)
		exists := getErr == nil
		same := exists && sameExport(manifest.ExportJob, cur, j)
		if dryRun && !same {
			if err := m.checkSecrets(ctx, ws, cur.Secrets(), j.Secrets(), runconfig.OfJob(j)); err != nil {
				return res, err
			}
			if err := m.checkRegistry(ctx, ws, j.Image, j.Registry); err != nil {
				return res, err
			}
		}
		if same && elsewhere(exists, cur.ProjectID) {
			return moveOnly()
		}
		if same || dryRun {
			return done(exists, same)
		}
		if _, err := m.SaveJob(ctx, j); err != nil {
			return res, err
		}
		return done(exists, false)
	case "image":
		b, err := manifest.ParseImage(data)
		if err != nil {
			return res, err
		}
		b.WorkspaceID, b.CreatedBy, b.ProjectID, res.Name = ws, userID, project, b.Name
		cur, getErr := m.Store.ImageBuild(ctx, ws, b.Name)
		exists := getErr == nil
		same := exists && sameExport(manifest.ExportImage, cur, b)
		if same && elsewhere(exists, cur.ProjectID) {
			return moveOnly()
		}
		if same || dryRun {
			r, err := done(exists, same)
			if same && cur.Status != "ready" {
				r.Message += fmt.Sprintf(" (last build: %s; rebuild it to try again)", cur.Status)
			}
			return r, err
		}
		saved, err := m.SaveImage(ctx, b)
		if err != nil {
			return res, err
		}
		r, err := done(exists, false)
		if saved.Status == "building" {
			r.Message += "; building " + saved.Tag() + " in the background"
		}
		return r, err
	}
	return res, fmt.Errorf("%s files are not infrastructure; use the workflow, app or table tools", kind)
}

func sameExport[T any](export func(T) ([]byte, error), a, b T) bool {
	x, err1 := export(a)
	y, err2 := export(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// Export writes a resource of a workspace as a file, with the project it
// is in (by name).
func (m *Manager) Export(ctx context.Context, ws, kind, name string) ([]byte, error) {
	data, project, err := m.export(ctx, ws, kind, name)
	if err != nil {
		return nil, err
	}
	return manifest.WithProject(data, m.ProjectName(ctx, ws, project)), nil
}

func (m *Manager) export(ctx context.Context, ws, kind, name string) ([]byte, string, error) {
	switch kind {
	case "application":
		s, err := m.Store.Service(ctx, ws, name)
		if err != nil {
			return nil, "", err
		}
		data, err := manifest.ExportApplication(s)
		return data, s.ProjectID, err
	case "route":
		r, err := m.Store.Route(ctx, ws, name)
		if err != nil {
			return nil, "", err
		}
		data, err := manifest.ExportRoute(r)
		return data, r.ProjectID, err
	case "job":
		j, err := m.Store.Job(ctx, ws, name)
		if err != nil {
			return nil, "", err
		}
		data, err := manifest.ExportJob(j)
		return data, j.ProjectID, err
	case "image":
		b, err := m.Store.ImageBuild(ctx, ws, name)
		if err != nil {
			return nil, "", err
		}
		data, err := manifest.ExportImage(b)
		return data, b.ProjectID, err
	}
	return nil, "", fmt.Errorf("unknown kind %q: use application, route, job or image", kind)
}

// Item is one resource in an inventory, summed up.
type Item struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Image  string `json:"image,omitempty"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	// Project is the name of the project it is in; empty for none.
	Project string `json:"project,omitempty"`
}

// Inventory sums up a workspace's applications, routes, jobs and images.
func (m *Manager) Inventory(ctx context.Context, ws string) ([]Item, error) {
	var out []Item
	names := map[string]string{}
	if list, err := m.Store.ListProjects(ctx, ws); err == nil {
		for _, p := range list {
			names[p.ID] = p.Name
		}
	}
	svcs, err := m.Store.Services(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	for _, s := range svcs {
		it := Item{Kind: "application", Name: s.Name, Image: s.Image, State: "stopped", Project: names[s.ProjectID]}
		if !s.Stopped && m.Orch != nil {
			st := m.Orch.Status(s)
			it.State, it.Detail = fmt.Sprintf("%d/%d ready", st.Ready, st.Desired), st.LastError
		}
		out = append(out, it)
	}
	routes, err := m.Store.Routes(ctx, ws)
	if err != nil {
		return nil, err
	}
	for _, r := range routes {
		to := fmt.Sprintf("application %s port %d", r.Service, r.Port)
		if r.App != "" {
			to = "app " + r.App
		}
		if r.Panel {
			to = "capivaraflow's panel"
		}
		out = append(out, Item{Kind: "route", Name: r.Name, State: "active", Detail: r.Host + " " + r.Path + " → " + to, Project: names[r.ProjectID]})
	}
	jobs, err := m.Store.Jobs(ctx, ws)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		it := Item{Kind: "job", Name: j.Name, Image: j.Image, State: "idle", Detail: j.Schedule, Project: names[j.ProjectID]}
		if runs, err := m.Store.JobRuns(ctx, j.ID, 1); err == nil && len(runs) > 0 {
			it.State = "last run " + runs[0].Status
		}
		out = append(out, it)
	}
	images, err := m.Images(ctx, ws)
	if err != nil {
		return nil, err
	}
	for _, b := range images {
		out = append(out, Item{Kind: "image", Name: b.Name, Image: b.Tag(), State: b.Status, Detail: b.Error, Project: names[b.ProjectID]})
	}
	return out, nil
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
	host := rt.Host
	full := strings.TrimSuffix(rt.Path, "/") + "/" + strings.TrimPrefix(path, "/")
	c := Check{URL: "http://" + host + full}
	if rt.Panel {
		c.Status, c.Note = http.StatusOK, "capivaraflow's own panel answers at this address"
		return c, nil
	}
	if rt.App != "" {
		c.Status, c.Note = http.StatusOK, "capivaraflow serves the app "+rt.App+" at this address"
		return c, nil
	}
	if m.Routes == nil {
		return c, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, full, nil)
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
