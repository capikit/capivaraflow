// Package infra is the one place that changes infrastructure resources
// (containers, domains, jobs): the REST API, YAML files, the MCP endpoint
// and the assistant all go through it, so the checks and side effects
// (default project, what a domain leads to, schedules and reloads) are the same.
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
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = desk.ErrUnavailable

// Manager changes infrastructure resources. Orch and Jobs are nil when
// containers are unavailable; domains that lead to apps still work then.
type Manager struct {
	Store  *store.Store
	Orch   *orchestrator.Orchestrator
	Jobs   *jobs.Runner
	Routes *routing.Router
	// Firewall is the guard of the ways in (nil: firewalls are stored and do nothing).
	Firewall *firewall.Guard
	// TCPPorts are the server ports containers may publish (none: no port).
	TCPPorts routing.TCPPorts
	// Builder builds images; nil when the server cannot build them.
	Builder supply.ImageBuilder
	// Config checks the secrets and configs copies and jobs read, and the
	// registry logins; nil refuses every reference.
	Config *runconfig.Resolver
	// Vault seals secrets; nil refuses them.
	Vault Vault

	// Recorder keeps the event history of applications, jobs and domains;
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
	// Templates are the ready structures containers are made from
	// (templates.go); nil: none.
	Templates TemplateFiles
	// LookupHost asks the internet's names for a domain (nil: this
	// machine's resolver).
	LookupHost func(ctx context.Context, host string) ([]string, error)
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

// AllowOnlySecrets is AllowSecrets for the secrets named and no other (see
// workload.AllowOnlySecrets).
func AllowOnlySecrets(ctx context.Context, names []string, why string) context.Context {
	return workload.AllowOnlySecrets(ctx, names, why)
}

// SecretsAllowed reports whether ctx carries that mark, for every secret.
func SecretsAllowed(ctx context.Context) bool { return workload.SecretsAllowed(ctx) }

// NeedSecrets refuses the secrets that ctx carries no mark for.
func NeedSecrets(ctx context.Context, names ...string) error {
	return workload.NeedSecrets(ctx, names...)
}

// SecretsNeeded is the refusal of a change that reads new secrets.
type SecretsNeeded = workload.SecretsNeeded

// UsageReport is what a workspace's running containers use now.
type UsageReport = workload.UsageReport

// QuotaView is a workspace's quota and what its applications use of it.
type QuotaView = workload.QuotaView

// Vault seals a secret's values.
type Vault = workload.Vault

// gateway is the part that receives visitors: the domains, and the ports
// containers publish.
func (m *Manager) gateway() *gateway.Desk {
	c := gateway.Config{Store: m.Store, Router: m.Routes, TCPPorts: m.TCPPorts, App: m.Store.App, Events: m.ObjectEvents,
		CheckAddresses: func(ctx context.Context, ws, field string, entries []string) error {
			return m.access().CheckEntries(ctx, ws, field, entries)
		},
		GuardChanged: func(ctx context.Context) error { return m.access().Reload(ctx) },
		Named: func(ctx context.Context, ws, name string) (map[string]string, error) {
			return m.access().Named(ctx, ws, name)
		},
		Guarded: func(ws, name string) any {
			if m.Firewall != nil {
				if st, ok := m.Firewall.Stats(ws, "domain/"+name); ok {
					return st
				}
			}
			return nil
		}}
	if m.Orch != nil {
		c.Services = m.Workloads()
	}
	return gateway.New(m.Store, c)
}

// AllDomains lists the domains of every workspace, with the workspace's id.
func (m *Manager) AllDomains(ctx context.Context) ([]resource.Object, []string, error) {
	return m.gateway().Everywhere(ctx)
}

// WaysIn lists everything that answers from outside: each path of each
// domain and each published port. The router reads it (routing.Source).
func (m *Manager) WaysIn() routing.Source { return waysIn{m} }

type waysIn struct{ m *Manager }

func (w waysIn) Routes(ctx context.Context, ws string) ([]domain.Route, error) {
	return w.m.gateway().Routes(ctx, ws)
}

// access is the part that keeps who may come in.
func (m *Manager) access() *access.Desk {
	return access.New(m.Store, m.Firewall, access.Doors{
		Paths: func(ctx context.Context, ws, name string) ([]string, bool, error) {
			return m.gateway().Paths(ctx, ws, name)
		},
		HasContainer: func(ctx context.Context, ws, name string) bool {
			return m.Workloads().ServiceKind(ctx, ws, name) == "container"
		},
		Rules: func(ctx context.Context) ([]firewall.Rule, error) {
			list, err := m.gateway().Rules(ctx)
			out := make([]firewall.Rule, 0, len(list))
			for _, r := range list {
				out = append(out, firewall.Rule{Workspace: r.Workspace, Name: "domain/" + r.Domain, Doors: []string{r.Domain}, Allow: r.Allow, Deny: r.Deny})
			}
			return out, err
		}})
}

// LoadFirewall gives the guard what is declared, at the start of the server
// (see access.Desk.Load).
func (m *Manager) LoadFirewall(ctx context.Context, retry time.Duration, failed func(error)) {
	m.access().Load(ctx, retry, failed)
}
