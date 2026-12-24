// Package infra is the one place that changes infrastructure resources
// (applications, routes, jobs): the REST API, YAML files, the MCP endpoint
// and the assistant all go through it, so the checks and side effects
// (default project, route targets, schedule and route reloads) are the same.
package infra

import (
	"capivaraflow/internal/infra/supply"
	"capivaraflow/internal/infra/workload"
	"context"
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
	// Config checks the secrets and configs copies and jobs read, and the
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
	return supply.New(m.Store, supply.Config{Store: m.Store, Users: m.Workloads(), Engine: m.Engine, Builder: m.Builder, Logins: m.Config, Events: m.Recorder,
		GC: m.ImageGC, VolumeUploadMax: m.VolumeUploadMax, BuildContextMax: m.BuildContextMax, State: &m.supplied})
}

// Workloads is the part that keeps the containers running: copies,
// containers, services, jobs and the secrets and configs they read. The
// parts it asks are given as functions: they ask it too.
func (m *Manager) Workloads() *workload.Desk {
	return workload.New(m.Store, workload.Config{Store: m.Store, Orch: m.Orch, Jobs: m.Jobs, Engine: m.Engine, Refs: m.Config, Vault: m.Vault, Events: m.Recorder,
		Supply: m.Supply, Routes: func() workload.Routes { return m.gateway() }, Edit: m.Edit})
}

// records opens the generic table for no kind: projects only.
func (m *Manager) records() desk.Records { return desk.NewRecords(m.Store) }

// AllowSecrets marks ctx as coming from someone who may manage the
// workspace's secrets (see workload.AllowSecrets).
func AllowSecrets(ctx context.Context) context.Context { return workload.AllowSecrets(ctx) }

// SecretsAllowed reports whether ctx carries that mark.
func SecretsAllowed(ctx context.Context) bool { return workload.SecretsAllowed(ctx) }

// SecretsNeeded is the refusal of a change that reads new secrets.
type SecretsNeeded = workload.SecretsNeeded

// UsageReport is what a workspace's running containers use now.
type UsageReport = workload.UsageReport

// QuotaView is a workspace's quota and what its applications use of it.
type QuotaView = workload.QuotaView

// Vault seals a secret's values.
type Vault = workload.Vault

// gateway is the part that receives visitors: domains and routes.
func (m *Manager) gateway() *gateway.Desk {
	w := m.Workloads()
	c := gateway.Config{Store: m.Store, Router: m.Routes, TCPPorts: m.TCPPorts, WakeTimeout: orchestrator.WakeTimeout,
		App: m.Store.App, Events: m.ObjectEvents}
	if m.Orch != nil {
		c.Services = w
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
