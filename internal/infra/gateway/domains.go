package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

// Domains. The first workspace that uses a domain owns it and every name
// under it: shop.example.com makes example.com that workspace's. Only
// capivaraflow's own domain (the panel's) and the names of this computer
// (.localhost) are shared, name by name. The panel's own address is
// nobody's to take.

// claims serializes the saving of domains across workspaces, so two cannot
// take the same one at once.
var claims sync.Mutex

// under reports whether name is d or a name under it.
func under(name, d string) bool {
	return name == d || strings.HasSuffix(name, "."+d)
}

// baseName is the name a domain stands for: a wildcard's own.
func baseName(name string) string { return strings.TrimPrefix(name, "*.") }

// registered is the domain somebody registers and pays for: example.com for
// shop.example.com ("" for a name that is nobody's, like com).
func registered(name string) string {
	if strings.HasSuffix(name, ".localhost") {
		return name
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(name)
	if err != nil {
		return ""
	}
	return d
}

// panelNames are the addresses capivaraflow's own pages answer at.
func (g *Desk) panelNames() []string {
	if g.router == nil {
		return nil
	}
	return g.router.PanelNames()
}

// shared reports whether a registered domain is divided between workspaces
// name by name: capivaraflow's own.
func (g *Desk) shared(reg string) bool {
	if strings.HasSuffix(reg, ".localhost") {
		return true
	}
	for _, h := range g.panelNames() {
		if registered(h) == reg {
			return true
		}
	}
	return false
}

// mayUse says why ws may not use the name (nil when it may).
func (g *Desk) mayUse(ctx context.Context, ws, name string) error {
	base := baseName(name)
	if routing.OwnHost(base) {
		return domain.Invalid("name", base+" is a name of this server itself; use a domain of your own")
	}
	reg := registered(base)
	if reg == "" {
		return domain.Invalid("name", base+" is shared by many owners (a public suffix); use a name under it")
	}
	if ws != domain.SystemWorkspaceID {
		for _, p := range g.panelNames() {
			if under(p, base) {
				return domain.Invalid("name", fmt.Sprintf("%s is, or holds, an address of capivaraflow itself; use a domain of your own, or a name under it like shop.%s", name, p))
			}
		}
	}
	rows, err := g.records.Everywhere(ctx, "domain")
	if err != nil {
		return err
	}
	// Who has the longest domain that covers the name has the name.
	owner, best := "", ""
	taken := false
	for _, r := range rows {
		if specOf(r).panel() {
			if r.Name == name && r.WorkspaceID != ws {
				taken = true
			}
			continue
		}
		b := baseName(r.Name)
		if under(base, b) && (len(b) > len(best) || (len(b) == len(best) && r.WorkspaceID == ws)) {
			owner, best = r.WorkspaceID, b
		}
	}
	switch {
	case taken:
	case best != "" && owner == ws:
		return nil
	case best != "":
		taken = true
	default:
		for _, r := range rows {
			if r.WorkspaceID == ws || specOf(r).panel() {
				continue
			}
			b := baseName(r.Name)
			// Nobody covers it: it is still not free when it holds another
			// workspace's name, or is part of a domain another one uses.
			if under(b, base) || (!g.shared(reg) && registered(b) == reg) {
				taken = true
			}
		}
	}
	if taken {
		return domain.Invalid("name", fmt.Sprintf("%s is already used by another workspace of this server", name))
	}
	return nil
}

type domainSpec resource.DomainSpec

func specOf(r store.InfraResource) domainSpec {
	var s domainSpec
	_ = json.Unmarshal(r.Spec, &s)
	return s
}

func (s domainSpec) panel() bool {
	return len(s.To) == 1 && len(s.To[0].Targets) == 1 && s.To[0].Targets[0].Kind == resource.TargetPanel
}

// resolve says which kind of thing each target is, so a container and an
// app that later get the same name change nothing. before is where the
// domain led: what did not change is not looked for again (it may be gone,
// and the rest can still be changed).
func (g *Desk) resolve(ctx context.Context, ws string, to, before resource.DomainTo) (resource.DomainTo, error) {
	had := map[string]bool{}
	for _, p := range before {
		for _, t := range p.Targets {
			had[t.String()] = true
		}
	}
	out := make(resource.DomainTo, len(to))
	for i, p := range to {
		out[i] = p
		out[i].Targets = make([]resource.Target, len(p.Targets))
		for j, t := range p.Targets {
			if !had[t.String()] {
				var err error
				if t, err = g.target(ctx, ws, t); err != nil {
					return nil, err
				}
			}
			out[i].Targets[j] = t
		}
	}
	return out, nil
}

// target finds what a name means.
func (g *Desk) target(ctx context.Context, ws string, t resource.Target) (resource.Target, error) {
	if t.Kind == resource.TargetPanel {
		if ws != domain.SystemWorkspaceID {
			return t, domain.Invalid("to", "only the system workspace has the domain of capivaraflow's panel")
		}
		return t, nil
	}
	isApp := false
	if t.Kind == "" || t.Kind == "app" {
		_, isApp = desk.Coming(ctx, "app", t.Name)
		if a, err := g.app(ctx, ws, t.Name); err == nil && a.Slug == t.Name {
			isApp = true
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return t, err
		}
	}
	kind := ""
	if t.Kind != "app" && g.services != nil {
		kind = g.services.ServiceKind(ctx, ws, t.Name)
	}
	switch {
	case t.Kind == "app" && isApp:
		return t, nil
	case t.Kind == "app":
		return t, domain.Invalid("to", fmt.Sprintf("there is no app %q in this workspace", t.Name))
	case t.Kind == "" && isApp && kind != "":
		return t, domain.Invalid("to", fmt.Sprintf("there is an app and a %s named %s: write app/%s or %s/%s", kind, t.Name, t.Name, kind, t.Name))
	case isApp && t.Port != 0:
		return t, domain.Invalid("to", fmt.Sprintf("%s is an app: it has no port", t.Name))
	case isApp:
		t.Kind = "app"
		return t, nil
	case kind == "" && g.services == nil:
		return t, domain.Invalid("to", fmt.Sprintf("there is no app named %q in this workspace, and this server runs no containers", t.Name))
	case kind == "" && t.Kind == "":
		return t, domain.Invalid("to", fmt.Sprintf("there is no container or app named %q in this workspace; make it first, or leave to empty and set it later", t.Name))
	case kind == "":
		return t, domain.Invalid("to", fmt.Sprintf("there is no %s %q in this workspace", t.Kind, t.Name))
	}
	t.Kind = kind
	if _, err := g.services.ServicePort(ctx, ws, t.Name, t.Port); err != nil {
		return t, err
	}
	return t, nil
}

// routesOf are the routes a domain makes, one for each path, or the one that
// sends its visitors to another domain.
func routesOf(r store.InfraResource) ([]domain.Route, error) {
	s := specOf(r)
	all := domain.Route{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Name: r.Name, Host: r.Name, Path: "/",
		TLS: s.TLS, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if s.Redirect != "" {
		if len(s.To) > 0 {
			return nil, domain.Invalid("redirect", "a domain leads somewhere (to) or sends its visitors to another one (redirect), not both: leave one of them empty")
		}
		all.Redirect = s.Redirect
		err := all.Normalize()
		return []domain.Route{all}, err
	}
	out := make([]domain.Route, 0, len(s.To))
	for _, p := range s.To {
		rt := all
		rt.Path, rt.StripPath = p.Path, p.StripPath
		if p.Path != "/" {
			rt.Name += p.Path
		}
		if len(p.Targets) == 1 {
			switch t := p.Targets[0]; t.Kind {
			case resource.TargetPanel:
				rt.Panel = true
			case "app":
				rt.App = t.Name
			default:
				rt.Service, rt.Port = t.Name, t.Port
			}
		} else {
			for _, t := range p.Targets {
				if t.Kind == "app" || t.Kind == resource.TargetPanel {
					return nil, domain.Invalid("to", "traffic is shared between containers, not with an app or the panel")
				}
				rt.Split = append(rt.Split, domain.RouteBackend{Service: t.Name, Port: t.Port, Weight: t.Weight})
			}
		}
		if err := rt.Normalize(); err != nil {
			return nil, err
		}
		out = append(out, rt)
	}
	return out, nil
}

func (k domainKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "domain")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.d.domainObject(ctx, r))
	}
	return out, nil
}

func (k domainKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.d.records.Row(ctx, ws, "domain", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.d.domainObject(ctx, r), nil
}

// Comparable: site and container/site are the same when they mean the same.
func (k domainKind) Comparable(ctx context.Context, ws string, obj resource.Object) (map[string]any, error) {
	var spec resource.DomainSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return nil, err
	}
	for i, p := range spec.To {
		for j, t := range p.Targets {
			if found, err := k.d.target(ctx, ws, t); err == nil {
				spec.To[i].Targets[j] = found // one that is not there is told when it is saved
			}
		}
	}
	spec.Redirect = domain.CleanHost(spec.Redirect)
	return resource.EncodeSpec(spec), nil
}

func (k domainKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	g := k.d
	var spec, before resource.DomainSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if cur != nil {
		_ = resource.DecodeSpec(*cur, &before)
	}
	claims.Lock()
	defer claims.Unlock()
	// Looked at again now that nobody else can: it may have been made, or
	// deleted and taken, since cur was read.
	_, err := g.records.Row(ctx, ws, "domain", obj.Name)
	switch {
	case err == nil && cur == nil:
		return fmt.Errorf("%w: domain %q was made meanwhile; look at it and try again", domain.ErrConflict, obj.Name)
	case errors.Is(err, domain.ErrNotFound):
		if err := g.mayUse(ctx, ws, obj.Name); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	if spec.To, err = g.resolve(ctx, ws, spec.To, before.To); err != nil {
		return err
	}
	spec.Redirect = domain.CleanHost(spec.Redirect)
	b, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if _, err := routesOf(store.InfraResource{WorkspaceID: ws, Name: obj.Name, Spec: b}); err != nil {
		return err
	}
	if g.checkAddresses != nil {
		for field, list := range map[string][]string{"allow": spec.Allow, "deny": spec.Deny} {
			if err := g.checkAddresses(ctx, ws, field, list); err != nil {
				return err
			}
		}
	}
	if err := g.keepsNamed(ctx, ws, obj.Name, before.To, spec.To); err != nil {
		return err
	}
	if err := g.arrives(ctx, obj.Name, spec.Redirect); err != nil {
		return err
	}
	if opt.DryRun {
		_, err := g.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := g.records.Save(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	// Who may come in is known before anybody can.
	if g.guardChanged != nil {
		if err := g.guardChanged(ctx); err != nil {
			return err
		}
	}
	return g.Reload(ctx)
}

// arrives refuses to send the visitors of a domain round in circles: to one
// that sends them back, itself or through others.
func (g *Desk) arrives(ctx context.Context, name, to string) error {
	if to == "" {
		return nil
	}
	sends, err := g.redirects(ctx)
	if err != nil {
		return err
	}
	sends[name] = to
	way, at := name, name
	for range sends { // each once: more is a circle this domain is not in
		host := sends[at]
		if host == "" {
			return nil
		}
		way, at = way+" to "+host, host
		if _, own := sends[host]; !own {
			_, rest, _ := strings.Cut(host, ".")
			at = "*." + rest // a wildcard may answer for it
		}
		if at == name {
			if host != name {
				way += ", which has no domain of its own (make it first)"
			}
			return domain.Invalid("redirect", "visitors would go round in circles: "+way)
		}
	}
	return nil
}

// redirects are the domains of the server with where each sends its visitors
// ("": to no other), as the file being applied leaves them.
func (g *Desk) redirects(ctx context.Context) (map[string]string, error) {
	rows, err := g.records.Everywhere(ctx, "domain")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Name] = specOf(r).Redirect
	}
	for _, o := range desk.AllComing(ctx, "domain") {
		// One that says nothing of where it leads stays as it is.
		if _, says := o.Spec["redirect"]; says || !resource.Empty(o.Spec["to"]) {
			out[o.Name] = domain.CleanHost(desk.ArgString(o.Spec, "redirect"))
		} else if _, there := out[o.Name]; !there {
			out[o.Name] = ""
		}
	}
	return out, nil
}

// keepsNamed refuses to take a path out of a domain while a firewall names
// it and the domain still leads somewhere: the firewall is about that path.
func (g *Desk) keepsNamed(ctx context.Context, ws, name string, before, to resource.DomainTo) error {
	if g.named == nil || len(to) == 0 {
		return nil
	}
	has := func(to resource.DomainTo, path string) bool {
		return slices.ContainsFunc(to, func(p resource.DomainPath) bool { return p.Path == path })
	}
	if !slices.ContainsFunc(before, func(p resource.DomainPath) bool { return !has(to, p.Path) }) {
		return nil
	}
	named, err := g.named(ctx, ws, name)
	if err != nil {
		return err
	}
	for _, p := range before {
		if by := named[p.Path]; by != "" && !has(to, p.Path) {
			return domain.Invalid("to", fmt.Sprintf("the firewall %s names the path %s of this domain: keep the path, or take it out of the firewall first", by, p.Path))
		}
	}
	return nil
}

func (k domainKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	if opt.DryRun {
		return nil
	}
	if err := k.d.records.Delete(ctx, ws, "domain", obj.Name); err != nil {
		return err
	}
	// Its log goes with it: a new one of the same name starts afresh.
	if err := k.d.store.DeleteRouteAccess(ctx, ws, domain.AccessKey(obj.Name)); err != nil {
		return err
	}
	if err := k.d.Reload(ctx); err != nil {
		return err
	}
	if k.d.guardChanged == nil {
		return nil
	}
	return k.d.guardChanged(ctx)
}

func (k domainKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	switch action {
	case "check":
		return k.d.CheckDomain(ctx, ws, obj.Name, desk.ArgString(args, "path"))
	case "events":
		return k.d.events(ctx, ws, domain.EventKindDomain, obj.Name, domain.InfraEventQuery{Limit: 50})
	case "logs":
		return k.d.Visits(ctx, ws, obj.Name, args)
	case "usage":
		since, err := sinceArg(args, 24*time.Hour)
		if err != nil {
			return nil, err
		}
		list, err := k.d.store.RouteUsage(ctx, ws, since)
		if err != nil {
			return nil, err
		}
		routes, err := k.d.Routes(ctx, ws)
		if err != nil {
			return nil, err
		}
		for i := range list { // a long name is kept short in the log
			for _, rt := range routes {
				if domain.AccessKey(rt.Door()) == list[i].Route {
					list[i].Route = rt.Door()
				}
			}
		}
		return list, nil
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

// Visits is the log of who came in through a domain, or through the
// published ports of a container ("container/db").
func (g *Desk) Visits(ctx context.Context, ws, door string, args map[string]any) ([]domain.RouteAccess, error) {
	since, err := sinceArg(args, 0)
	if err != nil {
		return nil, err
	}
	return g.store.RouteAccess(ctx, ws, domain.RouteAccessQuery{Route: domain.AccessKey(door), Since: since,
		Status: desk.ArgString(args, "status"), Path: desk.ArgString(args, "path"), Limit: desk.ArgInt(args, "limit")})
}
