// Package gateway receives visitors: the domains, where each leads, and the
// ports containers publish. It keeps only the domains; which copies of a
// container answer, and which ports it publishes, it asks (Services), and it
// knows nothing of how one runs.
package gateway

import (
	"context"
	"fmt"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

type domainKind struct{ d *Desk }

// Store keeps the log of who came in.
type Store interface {
	DeleteRouteAccess(ctx context.Context, ws, name string) error
	RouteAccess(ctx context.Context, ws string, q domain.RouteAccessQuery) ([]domain.RouteAccess, error)
	RouteUsage(ctx context.Context, ws string, since time.Time) ([]domain.RouteUsage, error)
}

// Services is what the gateway asks of whoever keeps the services running.
type Services interface {
	// ServiceKind is what a name others reach means: "container", "service"
	// (one of one's own) or "" when nothing has it.
	ServiceKind(ctx context.Context, ws, name string) string
	// Published are the ports containers publish, as routes ("": of every
	// workspace).
	Published(ctx context.Context, ws string) ([]domain.Route, error)
	// ServicePort is the port a service is reached on: the one given,
	// checked, or its first.
	ServicePort(ctx context.Context, ws, name string, port int) (int, error)
	// Answering is how many copies of a service can take a request (one
	// asleep counts: a request wakes it), and whether there is such a service.
	Answering(ctx context.Context, ws, name string) (int, bool)
}

// Config is what the gateway works with.
type Config struct {
	Store  Store
	Router *routing.Router // nil: domains are stored and serve nothing
	// TCPPorts are the server ports containers may publish (none: no port).
	TCPPorts routing.TCPPorts
	// Services is nil when the server runs no containers.
	Services Services
	// App finds a low-code app of the workspace.
	App func(ctx context.Context, ws, ref string) (domain.App, error)
	// Events reads what happened to a domain.
	Events func(ctx context.Context, ws, kind, name string, q domain.InfraEventQuery) ([]domain.InfraEvent, error)
	// CheckAddresses refuses an entry of allow or deny that is no address
	// and no list; GuardChanged tells whoever keeps the door that a domain's
	// rules changed; Guarded is what those rules did (nil: nothing yet).
	CheckAddresses func(ctx context.Context, ws, field string, entries []string) error
	GuardChanged   func(ctx context.Context) error
	Guarded        func(ws, name string) any
	// Named are the paths of a domain that firewalls name, each with the
	// name of one that does.
	Named func(ctx context.Context, ws, name string) (map[string]string, error)
}

// Desk answers for the domains.
type Desk struct {
	records  desk.Records
	store    Store
	router   *routing.Router
	tcpPorts routing.TCPPorts
	services Services
	app      func(ctx context.Context, ws, ref string) (domain.App, error)
	events   func(ctx context.Context, ws, kind, name string, q domain.InfraEventQuery) ([]domain.InfraEvent, error)

	checkAddresses func(ctx context.Context, ws, field string, entries []string) error
	guardChanged   func(ctx context.Context) error
	guarded        func(ws, name string) any
	named          func(ctx context.Context, ws, name string) (map[string]string, error)
}

// New builds the desk; st holds the generic table, of which it opens only
// its own kind.
func New(st *store.Store, c Config) *Desk {
	return &Desk{records: desk.NewRecords(st, "domain"), store: c.Store, router: c.Router, tcpPorts: c.TCPPorts,
		services: c.Services, app: c.App, events: c.Events,
		checkAddresses: c.CheckAddresses, guardChanged: c.GuardChanged, guarded: c.Guarded, named: c.Named}
}

// Domains answers for the kind domain.
func (g *Desk) Domains() desk.Ops { return domainKind{g} }

// Rule is who may come in at a domain, as the domain says it.
type Rule struct {
	Workspace, Domain string
	Allow, Deny       []string
}

// Rules are the domains that let in or refuse somebody.
func (g *Desk) Rules(ctx context.Context) ([]Rule, error) {
	rows, err := g.records.Everywhere(ctx, "domain")
	if err != nil {
		return nil, err
	}
	var out []Rule
	for _, r := range rows {
		if s := specOf(r); len(s.Allow)+len(s.Deny) > 0 {
			out = append(out, Rule{Workspace: r.WorkspaceID, Domain: r.Name, Allow: s.Allow, Deny: s.Deny})
		}
	}
	return out, nil
}

// Paths are those of a domain of the workspace, as the file being applied
// leaves them when it says where the domain leads; ok is false when there is
// no such domain.
func (g *Desk) Paths(ctx context.Context, ws, name string) (paths []string, ok bool, err error) {
	var spec resource.DomainSpec
	if r, err := g.records.Row(ctx, ws, "domain", name); err == nil {
		spec, ok = resource.DomainSpec(specOf(r)), true
	}
	if o, coming := desk.Coming(ctx, "domain", name); coming {
		_, to := o.Spec["to"]
		if _, redirect := o.Spec["redirect"]; to || redirect || !ok {
			spec = resource.DomainSpec{}
			if err := resource.DecodeSpec(o, &spec); err != nil {
				return nil, true, fmt.Errorf("domain %s: %w", name, err)
			}
		}
		ok = true
	}
	if spec.Redirect != "" {
		return []string{"/"}, ok, nil // whatever they ask for
	}
	for _, p := range spec.To {
		paths = append(paths, p.Path)
	}
	return paths, ok, nil
}

// LeadingTo names the domains of a workspace that lead to a container, a
// service of one's own or an app.
func (g *Desk) LeadingTo(ctx context.Context, ws, kind, name string) ([]string, error) {
	rows, err := g.records.Rows(ctx, ws, "domain")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		found := false
		for _, p := range specOf(r).To {
			for _, t := range p.Targets {
				found = found || (t.Kind == kind && t.Name == name)
			}
		}
		if found {
			out = append(out, r.Name)
		}
	}
	return out, nil
}

// PanelDomain is the domain that leads to capivaraflow's own pages ("":
// none yet).
func (g *Desk) PanelDomain(ctx context.Context) (string, error) {
	rows, err := g.records.Rows(ctx, domain.SystemWorkspaceID, "domain")
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if specOf(r).panel() {
			return r.Name, nil
		}
	}
	return "", nil
}

// SeedPanel makes that domain, from the configuration of a new server.
func (g *Desk) SeedPanel(ctx context.Context, host string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	rows, err := g.records.Everywhere(ctx, "domain")
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Name == host {
			return fmt.Errorf("%w: %s is a domain of a workspace", domain.ErrConflict, host)
		}
	}
	spec := resource.DomainSpec{To: resource.DomainTo{{Path: "/", Targets: []resource.Target{{Kind: resource.TargetPanel}}}}}
	_, err = g.records.Save(ctx, domain.SystemWorkspaceID, resource.Object{Kind: "domain", Name: host}, spec, nil, "", desk.Opts{})
	return err
}

// Everywhere lists the domains of every workspace, with the workspace's id.
func (g *Desk) Everywhere(ctx context.Context) ([]resource.Object, []string, error) {
	rows, err := g.records.Everywhere(ctx, "domain")
	if err != nil {
		return nil, nil, err
	}
	objs, ws := make([]resource.Object, len(rows)), make([]string, len(rows))
	for i, r := range rows {
		objs[i], ws[i] = g.domainObject(ctx, r), r.WorkspaceID
	}
	return objs, ws, nil
}
