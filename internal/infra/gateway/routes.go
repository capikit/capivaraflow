package gateway

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
)

// SaveRoute creates or replaces a route (by name) after checking that its
// target exists in the workspace, then reloads the router.
func (g *Desk) SaveRoute(ctx context.Context, rt domain.Route) (domain.Route, error) {
	switch {
	case rt.Panel:
		if rt.WorkspaceID != domain.SystemWorkspaceID {
			return rt, domain.Invalid("panel", "only the system workspace has the route of capivaraflow's panel")
		}
	case len(rt.Backends()) > 0:
		if err := g.routeBackends(ctx, &rt); err != nil {
			return rt, err
		}
	case rt.App != "":
		if _, err := g.app(ctx, rt.WorkspaceID, rt.App); err != nil {
			return rt, domain.Invalid("app", "no app "+rt.App+" in this workspace")
		}
	}
	if err := g.routeFree(ctx, rt); err != nil {
		return rt, err
	}
	cur, getErr := g.store.Route(ctx, rt.WorkspaceID, rt.Name)
	if getErr == nil {
		rt.CreatedBy = cur.CreatedBy
	}
	pid, err := g.records.PlaceNew(ctx, rt.WorkspaceID, rt.ProjectID, getErr == nil)
	if err != nil {
		return rt, err
	}
	rt.ID, rt.ProjectID = "", pid
	out, err := g.store.SaveRoute(ctx, rt)
	if err == nil && !out.TCP() {
		// Its first route claims the domain for the workspace.
		err = g.routeDomain(ctx, out, false)
	}
	if err == nil {
		err = g.Reload(ctx)
	}
	return out, err
}

// routeFree refuses an address another workspace already answers (a domain
// belongs to the first workspace that routed it; the answer never says whose
// it is) and the addresses of capivaraflow itself.
func (g *Desk) routeFree(ctx context.Context, rt domain.Route) error {
	if err := rt.Normalize(); err != nil {
		return err
	}
	if rt.TCP() {
		return g.tcpPortFree(ctx, rt)
	}
	if rt.WorkspaceID != domain.SystemWorkspaceID && g.router != nil && g.router.PanelHost(rt.Host) {
		msg := rt.Host + " is an address of capivaraflow itself; use a domain of your own"
		if !routing.OwnHost(rt.Host) {
			msg += ", or a name under it like shop." + rt.Host
		}
		return domain.Invalid("host", msg)
	}
	all, err := g.store.Routes(ctx, "")
	if err != nil {
		return err
	}
	for _, o := range all {
		if o.WorkspaceID != rt.WorkspaceID && o.Host == rt.Host {
			return domain.Invalid("host", "the domain "+rt.Host+" is already in use on this server")
		}
	}
	// The domain is this workspace's, or nobody's yet.
	return g.routeDomain(ctx, rt, true)
}

// Route returns a route by id or name.
func (g *Desk) Route(ctx context.Context, ws, ref string) (domain.Route, error) {
	return g.store.Route(ctx, ws, ref)
}

// DeleteRoute removes a route and reloads the router.
func (g *Desk) DeleteRoute(ctx context.Context, ws, id string) error {
	rt, getErr := g.store.Route(ctx, ws, id)
	if err := g.store.DeleteRoute(ctx, ws, id); err != nil {
		return err
	}
	if getErr == nil {
		// Its log goes with it: a new route of the same name starts afresh.
		if err := g.store.DeleteRouteAccess(ctx, ws, rt.Name); err != nil {
			return err
		}
	}
	return g.Reload(ctx)
}

// Reload makes route changes take effect.
func (g *Desk) Reload(ctx context.Context) error {
	if g.router == nil {
		return nil
	}
	return g.router.Reload(ctx)
}

func (g *Desk) routeObject(ctx context.Context, rt domain.Route) resource.Object {
	spec := resource.RouteSpec{Host: rt.Host, StripPath: rt.StripPath, TLS: rt.TLS, Protocol: rt.Protocol, ListenPort: rt.ListenPort,
		To: resource.RouteTarget{Service: rt.Service, Port: rt.Port, App: rt.App, Panel: rt.Panel}}
	for _, b := range rt.Split {
		spec.To.Split = append(spec.To.Split, resource.SplitTarget{Service: b.Service, Port: b.Port, Weight: b.Weight})
	}
	if rt.Path != "/" && !rt.TCP() {
		spec.Path = rt.Path
	}
	if rt.TCP() {
		return g.tcpRouteObject(ctx, rt, spec)
	}
	addr := rt.Host
	if addr == "" {
		addr = "*"
	}
	status := &resource.Status{State: resource.StateReady, Summary: addr + rt.Path}
	switch {
	case len(rt.Backends()) > 0 && g.services != nil:
		g.backendStatus(ctx, rt, status)
	case rt.App != "":
		if _, err := g.app(ctx, rt.WorkspaceID, rt.App); err != nil {
			status.State, status.Reason, status.Message = resource.StateFailed, "NoApp", "there is no app "+rt.App
		}
	}
	if v := Views(g.router, []domain.Route{rt}); len(v) == 1 && v[0].TLSStatus != nil {
		status.Details = map[string]any{"tls": v[0].TLSStatus}
		if v[0].TLSStatus.State == "error" && status.State == resource.StateReady {
			status.State, status.Reason, status.Message = resource.StateFailed, "CertificateError", v[0].TLSStatus.Error
		}
	}
	return resource.Object{Kind: "route", Name: rt.Name, Project: g.records.ProjectName(ctx, rt.WorkspaceID, rt.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status,
		Meta: &resource.Meta{CreatedAt: rt.CreatedAt, UpdatedAt: rt.UpdatedAt, CreatedBy: rt.CreatedBy}}
}

// routeBackends checks the services a route goes to and fills in their
// ports.
func (g *Desk) routeBackends(ctx context.Context, rt *domain.Route) error {
	if rt.Service != "" {
		p, err := g.servicePort(ctx, rt.WorkspaceID, rt.Service, rt.Port)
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
		p, err := g.servicePort(ctx, rt.WorkspaceID, b.Service, b.Port)
		if err != nil {
			return err
		}
		b.Port = p
	}
	return nil
}

// backendStatus: a route is ready when each service it sends traffic to
// has a ready copy.
func (g *Desk) backendStatus(ctx context.Context, rt domain.Route, status *resource.Status) {
	for _, b := range rt.Backends() {
		if b.Weight == 0 && len(rt.Split) > 0 {
			continue
		}
		ready, found := g.services.Answering(ctx, rt.WorkspaceID, b.Service)
		if !found {
			status.State, status.Reason, status.Message = resource.StateFailed, "NoService", "there is no service "+b.Service
			return
		}
		if ready == 0 {
			status.State, status.Reason, status.Message = resource.StateProgressing, "NoReadyCopies", "no copy of "+b.Service+" is ready to answer"
			return
		}
	}
}

func (k routeKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.d.store.Routes(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(list))
	for _, rt := range list {
		out = append(out, k.d.routeObject(ctx, rt))
	}
	return out, nil
}

func (k routeKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	rt, err := k.d.store.Route(ctx, ws, name)
	if err != nil || rt.Name != name {
		return resource.Object{}, fmt.Errorf("%w: route %q", domain.ErrNotFound, name)
	}
	return k.d.routeObject(ctx, rt), nil
}

func (k routeKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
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
	if rt.ProjectID, err = k.d.records.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	if err := k.d.routeBackends(ctx, &rt); err != nil {
		return err
	}
	if opt.DryRun {
		if rt.App != "" {
			if _, err := k.d.app(ctx, ws, rt.App); err != nil {
				return domain.Invalid("to", "there is no app "+rt.App)
			}
		}
		if rt.Panel && ws != domain.SystemWorkspaceID {
			return domain.Invalid("to", "only the system workspace has the route of capivaraflow's panel")
		}
		return k.d.routeFree(ctx, rt)
	}
	_, err = k.d.SaveRoute(ctx, rt)
	return err
}

func (k routeKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	rt, err := k.d.store.Route(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	return k.d.DeleteRoute(ctx, ws, rt.ID)
}

func (k routeKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	switch action {
	case "check":
		return k.d.CheckRoute(ctx, ws, obj.Name, desk.ArgString(args, "path"))
	case "events":
		return k.d.events(ctx, ws, domain.EventKindRoute, obj.Name, domain.InfraEventQuery{Limit: 50})
	case "logs":
		since, err := sinceArg(args, 0)
		if err != nil {
			return nil, err
		}
		return k.d.store.RouteAccess(ctx, ws, domain.RouteAccessQuery{Route: obj.Name, Since: since,
			Status: desk.ArgString(args, "status"), Path: desk.ArgString(args, "path"), Limit: desk.ArgInt(args, "limit")})
	case "usage":
		since, err := sinceArg(args, 24*time.Hour)
		if err != nil {
			return nil, err
		}
		return k.d.store.RouteUsage(ctx, ws, since)
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

// sinceArg reads "since" (15m, 1h, 7d) as the time that far back; def when
// it is missing (0: no limit).
func sinceArg(args map[string]any, def time.Duration) (time.Time, error) {
	text := strings.TrimSpace(desk.ArgString(args, "since"))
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

// Views adds each route's HTTPS certificate status.
func Views(router *routing.Router, list []domain.Route) []domain.RouteView {
	out := make([]domain.RouteView, len(list))
	for i, rt := range list {
		out[i] = domain.RouteView{Route: rt}
		if router != nil {
			out[i].TLSStatus = router.TLSStatus(rt)
		}
	}
	return out
}
