// Package infra is the one place that changes infrastructure resources
// (applications, routes, jobs): the REST API, YAML files, the MCP endpoint
// and the assistant all go through it, so the checks and side effects
// (default project, route targets, schedule and route reloads) are the same.
package infra

import (
	"capivaraflow/internal/infra/supply"
	"context"
	"fmt"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/access"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = desk.ErrUnavailable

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
	Builder supply.ImageBuilder
	// Config checks the secrets and configs pods and jobs read, and the
	// registry logins; nil refuses every reference.
	Config *runconfig.Resolver
	// Vault seals secrets; nil refuses them.
	Vault Vault

	// Recorder keeps the event history of applications, jobs and routes;
	// nil lists none.
	Recorder *events.Recorder

	// Engine runs the containers (usage, image collection); nil when
	// containers are unavailable.
	Engine container.Engine
	// ImageGC is the automatic image collection policy.
	ImageGC supply.ImageGC
	// VolumeUploadMax is the largest file one upload writes into a volume
	// (bytes; 0 means DefaultVolumeUploadMax).
	VolumeUploadMax int64
	// BuildContextMax caps an uploaded build context, sent and unpacked
	// (bytes; 0 means DefaultBuildContextMax).
	BuildContextMax int64
	supplied        supply.State
}

// Supply is the part that has what containers are made of: images, volumes
// and networks.
func (m *Manager) Supply() *supply.Desk {
	if m == nil { // a server with no infrastructure still has its limits
		return supply.New(nil, supply.Config{})
	}
	return supply.New(m.Store, supply.Config{Store: m.Store, Users: m, Engine: m.Engine, Builder: m.Builder, Logins: m.Config, Events: m.Recorder,
		GC: m.ImageGC, VolumeUploadMax: m.VolumeUploadMax, BuildContextMax: m.BuildContextMax, State: &m.supplied})
}

// gateway is the part that receives visitors: domains and routes.
func (m *Manager) gateway() *gateway.Desk {
	c := gateway.Config{Store: m.Store, Router: m.Routes, TCPPorts: m.TCPPorts, WakeTimeout: orchestrator.WakeTimeout,
		App: m.Store.App, Events: m.ObjectEvents}
	if m.Orch != nil {
		c.Services = m
	}
	return gateway.New(m.Store, c)
}

// RouteViews adds each route's HTTPS certificate status, for the API, the
// CLI and the interface.
func (m *Manager) RouteViews(list []domain.Route) []domain.RouteView {
	if m == nil {
		return gateway.Views(nil, list)
	}
	return gateway.Views(m.Routes, list)
}

// access is the part that keeps who may come in.
func (m *Manager) access() *access.Desk {
	return access.New(m.Store, m.Firewall, m.gateway().HasRoute)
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
