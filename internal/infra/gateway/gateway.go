// Package gateway receives visitors: the domains a workspace owns and the
// routes under them. It keeps only its own records; which copies of a service
// answer it asks (Services), and it knows nothing of how one runs.
package gateway

import (
	"context"
	"net"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

type domainKind struct{ d *Desk }
type routeKind struct{ d *Desk }

// Store keeps the routes and the log of their requests.
type Store interface {
	Routes(ctx context.Context, ws string) ([]domain.Route, error)
	Route(ctx context.Context, ws, ref string) (domain.Route, error)
	SaveRoute(ctx context.Context, rt domain.Route) (domain.Route, error)
	DeleteRoute(ctx context.Context, ws, id string) error
	DeleteRouteAccess(ctx context.Context, ws, name string) error
	RouteAccess(ctx context.Context, ws string, q domain.RouteAccessQuery) ([]domain.RouteAccess, error)
	RouteUsage(ctx context.Context, ws string, since time.Time) ([]domain.RouteUsage, error)
}

// Services is what the gateway asks of whoever keeps the services running.
type Services interface {
	// ServicePort is the port a service is reached on: the one given,
	// checked, or its first.
	ServicePort(ctx context.Context, ws, name string, port int) (int, error)
	// Answering is how many copies of a service can take a request (one
	// asleep counts: a request wakes it), and whether there is such a service.
	Answering(ctx context.Context, ws, name string) (int, bool)
	// DialService connects to a copy that answers.
	DialService(ctx context.Context, ws, name string, port int) (net.Conn, error)
}

// Config is what the gateway works with.
type Config struct {
	Store  Store
	Router *routing.Router // nil: routes are stored and serve nothing
	// TCPPorts are the server ports tcp routes may take (none: no tcp routes).
	TCPPorts routing.TCPPorts
	// Services is nil when the server runs no containers.
	Services    Services
	WakeTimeout time.Duration // how long a service asleep may take to answer
	// App finds a low-code app of the workspace.
	App func(ctx context.Context, ws, ref string) (domain.App, error)
	// Events reads what happened to a route.
	Events func(ctx context.Context, ws, kind, name string, q domain.InfraEventQuery) ([]domain.InfraEvent, error)
}

// Desk answers for the domains and the routes.
type Desk struct {
	records     desk.Records
	store       Store
	router      *routing.Router
	tcpPorts    routing.TCPPorts
	services    Services
	wakeTimeout time.Duration
	app         func(ctx context.Context, ws, ref string) (domain.App, error)
	events      func(ctx context.Context, ws, kind, name string, q domain.InfraEventQuery) ([]domain.InfraEvent, error)
}

// New builds the desk; st holds the generic table, of which it opens only
// its own kind.
func New(st *store.Store, c Config) *Desk {
	return &Desk{records: desk.NewRecords(st, "domain"), store: c.Store, router: c.Router, tcpPorts: c.TCPPorts,
		services: c.Services, wakeTimeout: c.WakeTimeout, app: c.App, events: c.Events}
}

// Routes answers for the kind route.
func (g *Desk) Routes() desk.Ops { return routeKind{g} }

// Domains answers for the kind domain.
func (g *Desk) Domains() desk.Ops { return domainKind{g} }

// DryRemove: a domain in use says so in a dry run too.
func (domainKind) DryRemove() {}

// HasRoute says whether the workspace has a route of that name.
func (g *Desk) HasRoute(ctx context.Context, ws, name string) bool {
	_, err := g.store.Route(ctx, ws, name)
	return err == nil
}

// RoutesTo names the routes of a workspace that lead to a service.
func (g *Desk) RoutesTo(ctx context.Context, ws, service string) ([]string, error) {
	routes, err := g.store.Routes(ctx, ws)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rt := range routes {
		for _, b := range rt.Backends() {
			if b.Service == service {
				out = append(out, rt.Name)
				break
			}
		}
	}
	return out, nil
}

func (g *Desk) servicePort(ctx context.Context, ws, name string, port int) (int, error) {
	if g.services == nil {
		return 0, desk.ErrUnavailable
	}
	return g.services.ServicePort(ctx, ws, name, port)
}
