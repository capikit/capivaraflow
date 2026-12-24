package infra

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
)

type routeKind struct{ m *Manager }
type jobKind struct{ m *Manager }

func (m *Manager) routeObject(ctx context.Context, rt domain.Route) resource.Object {
	spec := resource.RouteSpec{Host: rt.Host, StripPath: rt.StripPath, TLS: rt.TLS, Protocol: rt.Protocol, ListenPort: rt.ListenPort,
		To: resource.RouteTarget{Service: rt.Service, Port: rt.Port, App: rt.App, Panel: rt.Panel}}
	for _, b := range rt.Split {
		spec.To.Split = append(spec.To.Split, resource.SplitTarget{Service: b.Service, Port: b.Port, Weight: b.Weight})
	}
	if rt.Path != "/" && !rt.TCP() {
		spec.Path = rt.Path
	}
	if rt.TCP() {
		return m.tcpRouteObject(ctx, rt, spec)
	}
	addr := rt.Host
	if addr == "" {
		addr = "*"
	}
	status := &resource.Status{State: resource.StateReady, Summary: addr + rt.Path}
	switch {
	case len(rt.Backends()) > 0 && m.Orch != nil:
		m.backendStatus(ctx, rt, status)
	case rt.App != "":
		if _, err := m.Store.App(ctx, rt.WorkspaceID, rt.App); err != nil {
			status.State, status.Reason, status.Message = resource.StateFailed, "NoApp", "there is no app "+rt.App
		}
	}
	if v := m.RouteViews([]domain.Route{rt}); len(v) == 1 && v[0].TLSStatus != nil {
		status.Details = map[string]any{"tls": v[0].TLSStatus}
		if v[0].TLSStatus.State == "error" && status.State == resource.StateReady {
			status.State, status.Reason, status.Message = resource.StateFailed, "CertificateError", v[0].TLSStatus.Error
		}
	}
	return resource.Object{Kind: "route", Name: rt.Name, Project: m.ProjectName(ctx, rt.WorkspaceID, rt.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status,
		Meta: &resource.Meta{CreatedAt: rt.CreatedAt, UpdatedAt: rt.UpdatedAt, CreatedBy: rt.CreatedBy}}
}

// routeBackends checks the services a route goes to and fills in their
// ports.
func (m *Manager) routeBackends(ctx context.Context, rt *domain.Route) error {
	if rt.Service != "" {
		p, err := m.servicePort(ctx, rt.WorkspaceID, rt.Service, rt.Port)
		if err != nil {
			return err
		}
		rt.Port = p
	}
	for i := range rt.Split {
		b := &rt.Split[i]
		if b.Service == "" {
			continue // Normalize says so
		}
		p, err := m.servicePort(ctx, rt.WorkspaceID, b.Service, b.Port)
		if err != nil {
			return err
		}
		b.Port = p
	}
	return nil
}

// backendStatus: a route is ready when each service it sends traffic to
// has a ready pod.
func (m *Manager) backendStatus(ctx context.Context, rt domain.Route, status *resource.Status) {
	for _, b := range rt.Backends() {
		if b.Weight == 0 && len(rt.Split) > 0 {
			continue
		}
		ready := 0
		if s, err := m.Orch.Get(ctx, rt.WorkspaceID, b.Service); err == nil {
			st := m.Orch.Status(s)
			if ready = st.Ready; st.Asleep {
				ready = 1 // asleep is not broken: a request wakes it
			}
		} else if _, spec, ok := m.labelService(ctx, rt.WorkspaceID, b.Service); ok {
			list, _ := m.matching(ctx, rt.WorkspaceID, spec.Match)
			for _, s := range list {
				ready += m.Orch.Status(s).Ready
			}
		} else {
			status.State, status.Reason, status.Message = resource.StateFailed, "NoService", "there is no service "+b.Service
			return
		}
		if ready == 0 {
			status.State, status.Reason, status.Message = resource.StateProgressing, "NoReadyPods", "no pod of "+b.Service+" is ready to answer"
			return
		}
	}
}

func (k routeKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.m.Store.Routes(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(list))
	for _, rt := range list {
		out = append(out, k.m.routeObject(ctx, rt))
	}
	return out, nil
}

func (k routeKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	rt, err := k.m.Store.Route(ctx, ws, name)
	if err != nil || rt.Name != name {
		return resource.Object{}, fmt.Errorf("%w: route %q", domain.ErrNotFound, name)
	}
	return k.m.routeObject(ctx, rt), nil
}

func (k routeKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.RouteSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	rt := domain.Route{WorkspaceID: ws, Name: obj.Name, Host: spec.Host, Path: spec.Path, Service: spec.To.Service, Port: spec.To.Port,
		App: spec.To.App, Panel: spec.To.Panel, StripPath: spec.StripPath, TLS: spec.TLS, CreatedBy: opt.UserID,
		Protocol: spec.Protocol, ListenPort: spec.ListenPort}
	for _, b := range spec.To.Split {
		rt.Split = append(rt.Split, domain.RouteBackend{Service: b.Service, Port: b.Port, Weight: b.Weight})
	}
	targets := 0
	for _, set := range []bool{rt.Service != "", rt.App != "", rt.Panel, len(rt.Split) > 0} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return domain.Invalid("to", "a route goes to one thing: {service, port}, {split: [...]} or {app}")
	}
	var err error
	if rt.ProjectID, err = k.m.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	if err := k.m.routeBackends(ctx, &rt); err != nil {
		return err
	}
	if opt.DryRun {
		if rt.App != "" {
			if _, err := k.m.Store.App(ctx, ws, rt.App); err != nil {
				return domain.Invalid("to", "there is no app "+rt.App)
			}
		}
		if rt.Panel && ws != domain.SystemWorkspaceID {
			return domain.Invalid("to", "only the system workspace has the route of capivaraflow's panel")
		}
		return k.m.routeFree(ctx, rt)
	}
	_, err = k.m.SaveRoute(ctx, rt)
	return err
}

func (k routeKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	rt, err := k.m.Store.Route(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	return k.m.DeleteRoute(ctx, ws, rt.ID)
}

func (k routeKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	switch action {
	case "check":
		return k.m.CheckRoute(ctx, ws, obj.Name, argString(args, "path"))
	case "events":
		return k.m.ObjectEvents(ctx, ws, domain.EventKindRoute, obj.Name, domain.InfraEventQuery{Limit: 50})
	case "logs":
		since, err := sinceArg(args, 0)
		if err != nil {
			return nil, err
		}
		return k.m.Store.RouteAccess(ctx, ws, domain.RouteAccessQuery{Route: obj.Name, Since: since,
			Status: argString(args, "status"), Path: argString(args, "path"), Limit: argInt(args, "limit")})
	case "usage":
		since, err := sinceArg(args, 24*time.Hour)
		if err != nil {
			return nil, err
		}
		return k.m.Store.RouteUsage(ctx, ws, since)
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

// sinceArg reads "since" (15m, 1h, 7d) as the time that far back; def when
// it is missing (0: no limit).
func sinceArg(args map[string]any, def time.Duration) (time.Time, error) {
	text := strings.TrimSpace(argString(args, "since"))
	d := def
	if text != "" {
		var err error
		if n, ok := strings.CutSuffix(text, "d"); ok {
			var days int
			days, err = strconv.Atoi(n)
			d = time.Duration(days) * 24 * time.Hour
		} else {
			d, err = time.ParseDuration(text)
		}
		if err != nil || d <= 0 {
			return time.Time{}, domain.Invalid("since", "how far back, like 15m, 1h or 7d")
		}
	}
	if d == 0 {
		return time.Time{}, nil
	}
	return time.Now().Add(-d), nil
}

// Jobs.

func (m *Manager) jobObject(ctx context.Context, j domain.Job, vols map[string]string) resource.Object {
	if vols == nil {
		vols = m.volumeNames(ctx, j.WorkspaceID)
	}
	spec := resource.JobSpec{Container: containerOut(j.Image, j.Registry, j.Command, j.Env, j.SecretEnv, j.Files, j.Volumes, j.Network, j.MemoryMB, j.CPUs, j.Lifecycle, vols),
		Schedule: j.Schedule, Paused: j.Paused, Retries: j.Retries}
	spec.Runtime, spec.Helpers = j.Runtime, helpersOut(j.Helpers, vols)
	if j.TimeoutSec != 3600 {
		spec.TimeoutSec = j.TimeoutSec
	}
	if j.Concurrency != domain.ConcurrencySkip {
		spec.Concurrency = j.Concurrency
	}
	if j.HistoryLimit != domain.DefaultJobHistory {
		spec.HistoryLimit = j.HistoryLimit
	}
	status := &resource.Status{State: resource.StateIdle, Summary: "never ran"}
	details := map[string]any{}
	if m.Jobs != nil {
		if n := m.Jobs.Running(j.ID); n > 0 {
			status.State, status.Summary = resource.StateProgressing, fmt.Sprintf("%d running", n)
			details["running"] = n
		}
		if next := m.Jobs.Next(j.ID); next != nil && !j.Paused {
			details["next"] = next
		}
	}
	if runs, err := m.Store.JobRuns(ctx, j.ID, 1); err == nil && len(runs) == 1 {
		last := runs[0]
		details["last"] = map[string]any{"id": last.ID, "status": last.Status, "exitCode": last.ExitCode, "startedAt": last.StartedAt, "finishedAt": last.FinishedAt}
		if status.State == resource.StateIdle {
			status.Summary = "last run: " + last.Status
			if last.Status == "error" {
				status.State, status.Reason, status.Message = resource.StateFailed, "LastRunFailed", last.Error
				if status.Message == "" {
					status.Message = fmt.Sprintf("the last run ended with exit code %d", last.ExitCode)
				}
			}
		}
	}
	if j.Paused && status.State == resource.StateIdle {
		status.Summary += " (paused)"
	}
	if len(details) > 0 {
		status.Details = details
	}
	return resource.Object{Kind: "job", Name: j.Name, Project: m.ProjectName(ctx, j.WorkspaceID, j.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status, Meta: &resource.Meta{CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, CreatedBy: j.CreatedBy}}
}

func (k jobKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.m.Store.Jobs(ctx, ws)
	if err != nil {
		return nil, err
	}
	vols := k.m.volumeNames(ctx, ws)
	out := make([]resource.Object, 0, len(list))
	for _, j := range list {
		out = append(out, k.m.jobObject(ctx, j, vols))
	}
	return out, nil
}

func (k jobKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	j, err := k.m.Store.Job(ctx, ws, name)
	if err != nil || j.Name != name {
		return resource.Object{}, fmt.Errorf("%w: job %q", domain.ErrNotFound, name)
	}
	return k.m.jobObject(ctx, j, nil), nil
}

func (k jobKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.JobSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	parts, err := k.m.containerIn(ctx, ws, spec.Container)
	if err != nil {
		return err
	}
	j := domain.Job{WorkspaceID: ws, Name: obj.Name, Image: spec.Image, Registry: spec.Registry, Command: spec.Command,
		Env: parts.env, SecretEnv: parts.secretEnv, Files: parts.files, Volumes: parts.vols, Network: parts.network, Lifecycle: parts.lifecycle,
		MemoryMB: spec.MemoryMB, CPUs: spec.CPUs, Schedule: spec.Schedule, Paused: spec.Paused, TimeoutSec: spec.TimeoutSec,
		Retries: spec.Retries, Concurrency: spec.Concurrency, HistoryLimit: spec.HistoryLimit, CreatedBy: opt.UserID, Runtime: spec.Runtime, Helpers: parts.helpers}
	if j.ProjectID, err = k.m.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	if opt.DryRun {
		var before []string
		if c, err := k.m.Store.Job(ctx, ws, j.Name); err == nil {
			before = c.Secrets()
		}
		if err := j.Normalize(); err != nil {
			return err
		}
		if err := k.m.checkSecrets(ctx, ws, before, j.Secrets(), runconfig.OfJob(j)); err != nil {
			return err
		}
		return k.m.checkRegistry(ctx, ws, j.Image, j.Registry)
	}
	_, err = k.m.SaveJob(ctx, j)
	return err
}

func (k jobKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	j, err := k.m.Store.Job(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if k.m.Jobs != nil && k.m.Jobs.Running(j.ID) > 0 {
		_ = k.m.Jobs.Stop(ctx, j.ID, "")
	}
	return k.m.DeleteJob(ctx, ws, j.ID)
}

func (k jobKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	j, err := k.m.Store.Job(ctx, ws, obj.Name)
	if err != nil {
		return nil, err
	}
	switch action {
	case "run":
		if opt.DryRun {
			return map[string]any{"message": "job " + j.Name + " would start a run"}, nil
		}
		return k.m.RunJob(ctx, ws, j.Name)
	case "runs":
		return k.m.Store.JobRuns(ctx, j.ID, 50)
	case "stop":
		if k.m.Jobs == nil {
			return nil, ErrUnavailable
		}
		if opt.DryRun {
			return map[string]any{"message": "job " + j.Name + " would stop"}, nil
		}
		if err := k.m.Jobs.Stop(ctx, j.ID, argString(args, "run")); err != nil {
			return nil, err
		}
		return map[string]any{"message": "stopping"}, nil
	case "logs":
		runs, err := k.m.Store.JobRuns(ctx, j.ID, 200)
		if err != nil {
			return nil, err
		}
		want := argString(args, "run")
		// A run by its id, or by the start of it when only one run has it.
		var picked []domain.JobRun
		for _, r := range runs {
			if want == "" || r.ID == want {
				picked = []domain.JobRun{r}
				break
			}
			if strings.HasPrefix(r.ID, want) {
				picked = append(picked, r)
			}
		}
		if len(picked) > 1 {
			return nil, domain.Invalid("run", fmt.Sprintf("%d runs start with %q: give more of the id", len(picked), want))
		}
		if len(picked) == 1 {
			r := picked[0]
			out := r.Output
			if n := argInt(args, "tail"); n > 0 {
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				if len(lines) > n {
					out = strings.Join(lines[len(lines)-n:], "\n") + "\n"
				}
			}
			return map[string]any{"run": r.ID, "status": r.Status, "output": out}, nil
		}
		if want != "" {
			return nil, fmt.Errorf("%w: job %s has no run %q", domain.ErrNotFound, j.Name, want)
		}
		return nil, fmt.Errorf("%w: job %s has not run yet", domain.ErrNotFound, j.Name)
	case "events":
		return k.m.ObjectEvents(ctx, ws, domain.EventKindJob, j.Name, domain.InfraEventQuery{Limit: 50})
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}
