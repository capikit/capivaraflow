package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Firewalls and the addresses lists they name (internal/firewall). Both are
// rows of the generic table; after every change the guard is loaded again
// from all of them, the way routes are.

type addressesKind struct{ m *Manager }
type firewallKind struct{ m *Manager }

// ReloadFirewall gives the guard every workspace's firewalls and lists.
func (m *Manager) ReloadFirewall(ctx context.Context) error {
	if m.Firewall == nil {
		return nil
	}
	// One at a time, read and load together: two saves at once must not
	// leave the older reading loaded last.
	m.fwMu.Lock()
	defer m.fwMu.Unlock()
	lrows, err := m.Store.InfraResourcesOfKind(ctx, "addresses")
	if err != nil {
		return err
	}
	frows, err := m.Store.InfraResourcesOfKind(ctx, "firewall")
	if err != nil {
		return err
	}
	lists := make([]firewall.List, 0, len(lrows))
	for _, r := range lrows {
		lists = append(lists, listOf(r))
	}
	rules := make([]firewall.Rule, 0, len(frows))
	for _, r := range frows {
		var s resource.FirewallSpec
		_ = json.Unmarshal(r.Spec, &s)
		rules = append(rules, firewall.Rule{Workspace: r.WorkspaceID, Name: r.Name, Routes: s.Routes,
			Through: s.Through, Allow: s.Allow, Deny: s.Deny, Mode: s.Mode})
	}
	m.Firewall.Load(rules, lists)
	return nil
}

// LoadFirewall is ReloadFirewall for the start of the server: when the
// declared firewalls cannot be read the routes are refused, not served
// without them, and the reading is tried again until it works. The
// management port is never a route, so the panel stays reachable.
func (m *Manager) LoadFirewall(ctx context.Context, retry time.Duration, failed func(error)) {
	err := m.ReloadFirewall(ctx)
	if err == nil || m.Firewall == nil {
		return
	}
	m.Firewall.Shut()
	failed(err)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
			if err := m.ReloadFirewall(ctx); err == nil {
				return
			}
		}
	}()
}

func listOf(r store.InfraResource) firewall.List {
	var s resource.AddressesSpec
	_ = json.Unmarshal(r.Spec, &s)
	return firewall.List{Workspace: r.WorkspaceID, Name: r.Name, CIDRs: s.CIDRs, Hosts: s.Hostnames, URLs: s.URLs, RefreshMin: s.RefreshMin}
}

// --- addresses --------------------------------------------------------------

// listUsers names the firewalls of the workspace that use a list.
func (m *Manager) listUsers(ctx context.Context, ws, name string) ([]string, error) {
	rows, err := m.rows(ctx, ws, "firewall")
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range rows {
		var s resource.FirewallSpec
		_ = json.Unmarshal(r.Spec, &s)
		for _, e := range append(append(append([]string{}, s.Through...), s.Allow...), s.Deny...) {
			if e == name {
				out = append(out, "firewall/"+r.Name)
				break
			}
		}
	}
	return out, nil
}

func (k addressesKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.m.rowObject(ctx, r)
	users, _ := k.m.listUsers(ctx, r.WorkspaceID, r.Name)
	l := listOf(r)
	details := map[string]any{"usedBy": users, "addresses": len(l.CIDRs)}
	o.Status = &resource.Status{State: resource.StateReady, Summary: addressCount(len(l.CIDRs)), Details: details}
	if k.m.Firewall != nil {
		if st, ok := k.m.Firewall.Keeper.State(r.WorkspaceID, r.Name); ok {
			details["addresses"] = st.Count
			o.Status.Summary = addressCount(st.Count)
			if !st.Refreshed.IsZero() {
				details["refreshedAt"] = st.Refreshed
			}
			switch {
			case st.Problem != "":
				// It keeps what it had: degraded, not broken.
				o.Status.State, o.Status.Reason, o.Status.Message = resource.StateProgressing, "RefreshFailed", st.Problem
			case len(l.Hosts)+len(l.URLs) > 0 && st.Refreshed.IsZero():
				o.Status.State, o.Status.Reason = resource.StateProgressing, "Reading"
			}
		}
	}
	return o
}

func addressCount(n int) string {
	if n == 1 {
		return "1 address or range"
	}
	return fmt.Sprintf("%d addresses or ranges", n)
}

func (k addressesKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "addresses")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k addressesKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "addresses", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k addressesKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.AddressesSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if _, ok := firewall.ParseEntry(obj.Name); ok {
		return domain.Invalid("name", "a list's name cannot be an address")
	}
	l := firewall.List{CIDRs: spec.CIDRs, Hosts: spec.Hostnames, URLs: spec.URLs, RefreshMin: spec.RefreshMin}
	if err := l.Validate(); err != nil {
		field, msg, _ := strings.Cut(err.Error(), ": ")
		return domain.Invalid(field, msg)
	}
	if len(spec.CIDRs)+len(spec.Hostnames)+len(spec.URLs) == 0 {
		return domain.Invalid("cidrs", "a list needs addresses: cidrs, hostnames or urls")
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.m.saveRow(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	return k.m.ReloadFirewall(ctx)
}

func (k addressesKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	by, err := k.m.listUsers(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return inUse("addresses", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	if err := k.m.Store.DeleteInfraResource(ctx, ws, "addresses", obj.Name); err != nil {
		return err
	}
	return k.m.ReloadFirewall(ctx)
}

func (k addressesKind) act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	switch action {
	case "refresh":
	default:
		return nil, domain.Invalid("action", "unknown action "+action)
	}
	if opt.DryRun || k.m.Firewall == nil {
		return map[string]any{"refreshed": false}, nil
	}
	// Only this list: the action of one workspace reads nobody else's.
	k.m.Firewall.Keeper.RefreshOne(ctx, ws, obj.Name)
	st, _ := k.m.Firewall.Keeper.State(ws, obj.Name)
	return st, nil
}

// --- firewall ---------------------------------------------------------------

func (k firewallKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.m.rowObject(ctx, r)
	var s resource.FirewallSpec
	_ = json.Unmarshal(r.Spec, &s)
	covers := "every route"
	if len(s.Routes) > 0 {
		covers = strings.Join(s.Routes, ", ")
	}
	o.Status = &resource.Status{State: resource.StateReady, Summary: "guards " + covers}
	if s.Mode == firewall.ModeObserve {
		o.Status.State, o.Status.Reason, o.Status.Summary = resource.StateIdle, "Observing", "observes "+covers+" (refuses nothing)"
	}
	// A route it names that is gone (deleted after the firewall was made):
	// it guards nothing there, and says so instead of looking ready.
	var gone []string
	for _, name := range s.Routes {
		if _, err := k.m.Store.Route(ctx, r.WorkspaceID, name); err != nil {
			gone = append(gone, name)
		}
	}
	if len(gone) > 0 {
		o.Status.State, o.Status.Reason = resource.StateFailed, "MissingRoutes"
		o.Status.Message = "there is no route named " + strings.Join(gone, ", ") + ": take it out of routes, or make the route again"
	}
	if k.m.Firewall == nil {
		return o
	}
	st, ok := k.m.Firewall.Stats(r.WorkspaceID, r.Name)
	if !ok {
		return o
	}
	o.Status.Details = st
	if len(st.Missing) > 0 {
		o.Status.State, o.Status.Reason = resource.StateFailed, "MissingAddresses"
		o.Status.Message = "there is no addresses list named " + strings.Join(st.Missing, ", ")
	}
	if st.Refused+st.Observed > 0 {
		o.Status.Summary += fmt.Sprintf("; refused %d, would refuse %d", st.Refused, st.Observed)
	}
	// The newest refusals, where every interface shows them.
	if len(st.Missing) == 0 && len(gone) == 0 && len(st.Last) > 0 {
		var last []string
		for _, h := range st.Last[:min(len(st.Last), 3)] {
			verb := "refused"
			if h.Observed {
				verb = "would refuse"
			}
			last = append(last, fmt.Sprintf("%s %s on %s (%s)", verb, h.Address, h.Route, h.Why))
		}
		o.Status.Message = "latest: " + strings.Join(last, "; ")
	}
	return o
}

func (k firewallKind) list(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.m.rows(ctx, ws, "firewall")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k firewallKind) get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.m.row(ctx, ws, "firewall", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k firewallKind) save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.FirewallSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	switch spec.Mode {
	case "", firewall.ModeEnforce:
		spec.Mode = "" // the default is stored as absent
	case firewall.ModeObserve:
	default:
		return domain.Invalid("mode", "enforce or observe")
	}
	if len(spec.Through)+len(spec.Allow)+len(spec.Deny) == 0 {
		return domain.Invalid("allow", "a firewall needs a rule: through, allow or deny")
	}
	// A name that is neither an address nor a list would refuse everyone
	// (allow) or nobody (deny) without a word: say so now.
	for field, entries := range map[string][]string{"through": spec.Through, "allow": spec.Allow, "deny": spec.Deny} {
		if len(entries) > 200 {
			return domain.Invalid(field, "at most 200 entries; put more in an addresses list")
		}
		for _, e := range entries {
			if _, ok := firewall.ParseEntry(e); ok {
				continue
			}
			if _, err := k.m.row(ctx, ws, "addresses", e); err != nil && !isPlanned(ctx, "addresses", e) {
				return domain.Invalid(field, fmt.Sprintf("%q is not an address, a range or the name of an addresses list of this workspace", e))
			}
		}
	}
	sort.Strings(spec.Routes)
	for _, name := range spec.Routes {
		if _, err := k.m.Store.Route(ctx, ws, name); err != nil && !isPlanned(ctx, "route", name) {
			return domain.Invalid("routes", fmt.Sprintf("there is no route named %q", name))
		}
	}
	if opt.DryRun {
		_, err := k.m.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.m.saveRow(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	return k.m.ReloadFirewall(ctx)
}

func (k firewallKind) remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	if opt.DryRun {
		return nil
	}
	if err := k.m.Store.DeleteInfraResource(ctx, ws, "firewall", obj.Name); err != nil {
		return err
	}
	return k.m.ReloadFirewall(ctx)
}
