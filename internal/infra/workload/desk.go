// Package workload keeps containers running as they were asked for: in how
// many copies, the services they are reached by, jobs, and the secrets and
// configs they read. It asks for images, volumes and networks (Supply); of
// domains it only knows who leads to a service of its own.
package workload

import (
	"context"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/infra/supply"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// Vault seals a secret's values.
type Vault interface {
	EncryptJSON(ctx context.Context, ws string, val any) ([]byte, error)
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

// Store keeps the applications, the jobs and their history.
type Store interface {
	Services(ctx context.Context, ws, project string) ([]domain.Service, error)
	Service(ctx context.Context, ws, ref string) (domain.Service, error)
	Jobs(ctx context.Context, ws string) ([]domain.Job, error)
	Job(ctx context.Context, ws, ref string) (domain.Job, error)
	SaveJob(ctx context.Context, j domain.Job) (domain.Job, error)
	DeleteJob(ctx context.Context, ws, id string) error
	JobRuns(ctx context.Context, jobID string, limit int) ([]domain.JobRun, error)
	JobRun(ctx context.Context, jobID, id string) (domain.JobRun, error)
	Quota(ctx context.Context, ws string) (domain.Quota, error)
	// UserByID names who made a version.
	UserByID(ctx context.Context, id string) (domain.User, error)
	SaveQuota(ctx context.Context, ws string, q domain.Quota) (domain.Quota, error)
	ServiceRevisions(ctx context.Context, serviceID string) ([]domain.ServiceRevision, error)
}

// Routes is what this part asks of whoever receives visitors.
type Routes interface {
	// LeadingTo names the domains that lead to a service of one's own
	// ("service") or a container.
	LeadingTo(ctx context.Context, ws, kind, name string) ([]string, error)
	// PortsFree refuses server ports that cannot be published, or are
	// another container's; PortState is how a published one is doing.
	PortsFree(ctx context.Context, ws, name string, ports []domain.PublishedPort) error
	PortState(server int) (open bool, conns int64, problem string)
	// Visits is the log of who came in through a container's published
	// ports ("container/db").
	Visits(ctx context.Context, ws, door string, args map[string]any) ([]domain.RouteAccess, error)
	// Reload makes a changed service reachable.
	Reload(ctx context.Context) error
}

// Config is what this part works with.
type Config struct {
	Store Store
	// Orch and Jobs are nil when containers are unavailable.
	Orch   *orchestrator.Orchestrator
	Jobs   *jobs.Runner
	Engine container.Engine
	// Refs checks the secrets and configs containers and jobs read, and the
	// registry logins; nil refuses every reference.
	Refs *runconfig.Resolver
	// Vault seals secrets; nil refuses them.
	Vault Vault
	// Events keeps the history of what happened; nil keeps none.
	Events *events.Recorder
	Supply func() *supply.Desk
	Routes func() Routes
	// Edit changes a resource the way anybody would (who manages it is
	// checked): stopping and starting are edits.
	Edit func(ctx context.Context, ws, kind, name string, change resource.Object, opt desk.Opts) (desk.Outcome, error)
}

// Desk answers for the containers, services, jobs, secrets and
// configs.
type Desk struct {
	records desk.Records
	store   Store
	orch    *orchestrator.Orchestrator
	jobs    *jobs.Runner
	engine  container.Engine
	refs    *runconfig.Resolver
	vault   Vault
	events  *events.Recorder
	supply  func() *supply.Desk
	routes  func() Routes
	edit    func(ctx context.Context, ws, kind, name string, change resource.Object, opt desk.Opts) (desk.Outcome, error)
}

// Kinds are the kinds this part keeps.
var Kinds = []string{"container", "job", "service", "secret", "config"}

// New builds the desk; st holds the generic table, of which it opens only
// its own kinds.
func New(st *store.Store, c Config) *Desk {
	return &Desk{records: desk.NewRecords(st, Kinds...), store: c.Store, orch: c.Orch, jobs: c.Jobs, engine: c.Engine, refs: c.Refs,
		vault: c.Vault, events: c.Events, supply: c.Supply, routes: c.Routes, edit: c.Edit}
}

// Containers answers for the kind container.
func (m *Desk) Containers() desk.Ops { return containerKind{m} }

// Services answers for the kind service.
func (m *Desk) Services() desk.Ops { return serviceKind{m} }

// Jobs answers for the kind job.
func (m *Desk) Jobs() desk.Ops { return jobKind{m} }

// Secrets answers for the kind secret.
func (m *Desk) Secrets() desk.Ops { return secretKind{m} }

// Configs answers for the kind config.
func (m *Desk) Configs() desk.Ops { return configKind{m} }

// DryRemove: one in use says so in a dry run too.
func (secretKind) DryRemove()  {}
func (configKind) DryRemove()  {}
func (serviceKind) DryRemove() {}

// objectEvents lists what happened to an application or a job, by name.
func (m *Desk) objectEvents(ctx context.Context, ws, kind, name string) ([]domain.InfraEvent, error) {
	var id string
	if kind == domain.EventKindJob {
		j, err := m.store.Job(ctx, ws, name)
		if err != nil {
			return nil, err
		}
		id = j.ID
	} else {
		s, err := m.store.Service(ctx, ws, name)
		if err != nil {
			return nil, err
		}
		id = s.ID
	}
	out, err := m.events.List(ctx, domain.InfraEventQuery{WorkspaceID: ws, Kind: kind, ObjectID: id, Limit: 50})
	if out == nil {
		out = []domain.InfraEvent{}
	}
	return out, err
}
