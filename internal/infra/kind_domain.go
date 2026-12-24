package infra

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
)

// Domains. A workspace owns the domains it claims: its routes may use them
// and every name under them, and no other workspace can. A route's first
// save claims its registrable domain (shop.example.com claims example.com),
// or only its own name when the domain is capivaraflow's (the panel's
// domain is shared: each workspace gets the names it uses under it) or
// already partly someone else's. The panel's own address is nobody's.

type domainKind struct{ m *Manager }

// claims serializes claims across workspaces, so two cannot take the same
// domain at once.
var claims sync.Mutex

// under reports whether name is d or a name under it.
func under(name, d string) bool {
	return name == d || strings.HasSuffix(name, "."+d)
}

// routeName is the name a route's host stands for: a wildcard's domain.
func routeName(host string) string { return strings.TrimPrefix(host, "*.") }

// panelNames are the addresses capivaraflow's own pages answer at.
func (m *Manager) panelNames() []string {
	if m.Routes == nil {
		return nil
	}
	return m.Routes.PanelNames()
}

// panelDomains are the registrable domains of the panel's addresses: shared
// between workspaces name by name.
func (m *Manager) panelDomains() []string {
	var out []string
	for _, h := range m.panelNames() {
		if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// checkClaim says why ws may not own d (nil when it may).
func (m *Manager) checkClaim(ctx context.Context, ws, d string) error {
	if routing.OwnHost(d) {
		return domain.Invalid("name", d+" is a name of this server itself")
	}
	if !strings.HasSuffix(d, ".localhost") {
		if suffix, _ := publicsuffix.PublicSuffix(d); suffix == d {
			return domain.Invalid("name", d+" is shared by many owners (a public suffix); claim a name under it")
		}
	}
	if ws != domain.SystemWorkspaceID {
		for _, p := range m.panelNames() {
			if under(p, d) {
				return domain.Invalid("name", fmt.Sprintf("%s holds %s, capivaraflow's own address; claim a name under it, like shop.%s", d, p, p))
			}
		}
		for _, p := range m.panelDomains() {
			if p == d {
				return domain.Invalid("name", fmt.Sprintf("%s is capivaraflow's domain, shared name by name; claim a name under it, like shop.%s", d, d))
			}
		}
	}
	others, err := m.Store.InfraResourcesOfKind(ctx, "domain")
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.WorkspaceID != ws && (under(d, o.Name) || under(o.Name, d)) {
			return domain.Invalid("name", fmt.Sprintf("%s overlaps %s, which another workspace owns", d, o.Name))
		}
	}
	routes, err := m.Store.Routes(ctx, "")
	if err != nil {
		return err
	}
	for _, rt := range routes {
		if rt.WorkspaceID != ws && !rt.Panel && under(routeName(rt.Host), d) {
			return domain.Invalid("name", fmt.Sprintf("another workspace has a route at %s", rt.Host))
		}
	}
	return nil
}

// owner finds the claim that covers name: the workspace and the domain.
func (m *Manager) owner(ctx context.Context, name string) (string, string, error) {
	list, err := m.Store.InfraResourcesOfKind(ctx, "domain")
	if err != nil {
		return "", "", err
	}
	ws, best := "", ""
	for _, o := range list {
		if under(name, o.Name) && len(o.Name) > len(best) {
			ws, best = o.WorkspaceID, o.Name
		}
	}
	return ws, best, nil
}

// claimFor is the domain a route's first save claims: the registrable
// domain, or the route's own name under capivaraflow's domain or under
// .localhost.
func (m *Manager) claimFor(host string) string {
	name := routeName(host)
	if strings.HasSuffix(name, ".localhost") {
		return name
	}
	reg, err := publicsuffix.EffectiveTLDPlusOne(name)
	if err != nil {
		return name
	}
	for _, p := range m.panelDomains() {
		if reg == p {
			return name
		}
	}
	return reg
}

// routeDomain checks that a route of ws may use its host, and claims the
// domain when nobody has (unless dryRun).
func (m *Manager) routeDomain(ctx context.Context, rt domain.Route, dryRun bool) error {
	if rt.Panel || rt.Host == "" {
		return nil
	}
	claims.Lock()
	defer claims.Unlock()
	name := routeName(rt.Host)
	ws, d, err := m.owner(ctx, name)
	if err != nil {
		return err
	}
	if d != "" {
		if ws != rt.WorkspaceID {
			return domain.Invalid("host", fmt.Sprintf("%s belongs to another workspace", d))
		}
		return nil
	}
	// Nobody owns it: the registrable domain, or the name alone when
	// part of the domain is someone else's.
	want := m.claimFor(rt.Host)
	if err := m.checkClaim(ctx, rt.WorkspaceID, want); err != nil {
		if want == name {
			return domain.Invalid("host", strings.TrimPrefix(err.Error(), "invalid name: "))
		}
		want = name
		if err := m.checkClaim(ctx, rt.WorkspaceID, want); err != nil {
			return domain.Invalid("host", strings.TrimPrefix(err.Error(), "invalid name: "))
		}
	}
	if dryRun {
		return nil
	}
	_, err = m.saveRow(ctx, rt.WorkspaceID, resource.Object{Kind: "domain", Name: want}, resource.DomainSpec{}, nil, "", Opts{UserID: rt.CreatedBy})
	return err
}

// domainRoutes are the routes of ws under d.
func (m *Manager) domainRoutes(ctx context.Context, ws, d string) ([]domain.Route, error) {
	list, err := m.Store.Routes(ctx, ws)
	if err != nil {
		return nil, err
	}
	var out []domain.Route
	for _, rt := range list {
		if !rt.Panel && under(routeName(rt.Host), d) {
			out = append(out, rt)
		}
	}
	return out, nil
}

func (k domainKind) object(ctx context.Context, ws string, o resource.Object) resource.Object {
	routes, _ := k.m.domainRoutes(ctx, ws, o.Name)
	names := make([]string, 0, len(routes))
	for _, rt := range routes {
		names = append(names, rt.Host+rt.Path)
	}
	sort.Strings(names)
	summary := fmt.Sprintf("%d routes", len(names))
	if len(names) == 1 {
		summary = "1 route"
	}
	o.Status = &resource.Status{State: resource.StateReady, Summary: summary, Details: map[string]any{"routes": names}}
	return o
}

func (k domainKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "domain")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, ws, k.m.rowObject(ctx, r)))
	}
	return out, nil
}

func (k domainKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "domain", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, ws, k.m.rowObject(ctx, r)), nil
}

func (k domainKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	claims.Lock()
	defer claims.Unlock()
	if err := k.m.checkClaim(ctx, ws, obj.Name); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err := k.m.saveRow(ctx, ws, obj, resource.DomainSpec{}, nil, "", opt)
	return err
}

func (k domainKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	routes, err := k.m.domainRoutes(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	// A route under it keeps it unless another claim of the workspace
	// covers the route too.
	rows, err := k.m.rows(ctx, ws, "domain")
	if err != nil {
		return err
	}
	var by []string
	for _, rt := range routes {
		covered := false
		for _, r := range rows {
			covered = covered || (r.Name != obj.Name && under(routeName(rt.Host), r.Name))
		}
		if !covered {
			by = append(by, "route/"+rt.Name)
		}
	}
	if len(by) > 0 {
		return desk.InUse("domain", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.Store.DeleteInfraResource(ctx, ws, "domain", obj.Name)
}
