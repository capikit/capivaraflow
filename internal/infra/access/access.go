// Package access keeps who may come in: a workspace's firewalls and the
// addresses lists they name. It keeps only its own records; whether a domain
// or a container exists, and what a domain says of its visitors, it asks.
package access

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Firewalls and the addresses lists they name (internal/firewall). Both are
// rows of the generic table; after every change the guard is loaded again
// from all of them, the way routes are.

type addressesKind struct{ d *Desk }
type firewallKind struct{ d *Desk }

// Kinds are the kinds this part keeps.
var Kinds = []string{"addresses", "firewall"}

// Desk answers for the firewalls and the addresses lists.
type Desk struct {
	records desk.Records
	// guard decides, for the ways in (nil: firewalls are stored and do nothing).
	guard *firewall.Guard
	doors Doors
}

// Doors is what this part asks about the ways in from outside.
type Doors struct {
	// Paths are those of a domain, as the file being applied leaves it; ok
	// is false when the workspace has no such domain. HasContainer says
	// whether it has a container of that name.
	Paths        func(ctx context.Context, ws, name string) (paths []string, ok bool, err error)
	HasContainer func(ctx context.Context, ws, name string) bool
	// Rules are who may come in as the domains themselves say it.
	Rules func(ctx context.Context) ([]firewall.Rule, error)
}

// New builds the desk.
func New(st *store.Store, guard *firewall.Guard, doors Doors) *Desk {
	return &Desk{records: desk.NewRecords(st, Kinds...), guard: guard, doors: doors}
}

// Addresses answers for the kind addresses.
func (d *Desk) Addresses() desk.Ops { return addressesKind{d} }

// Firewalls answers for the kind firewall.
func (d *Desk) Firewalls() desk.Ops { return firewallKind{d} }

// Reload gives the guard every workspace's firewalls and lists. What was
// just stored must not be served by the rules of before: when they cannot be
// read, everybody is refused until they can.
func (d *Desk) Reload(ctx context.Context) error {
	err := d.read(ctx)
	if err == nil {
		return nil
	}
	if again := d.guard.Rescue(); again != nil {
		return again()
	}
	return err
}

func (d *Desk) read(ctx context.Context) error {
	if d.guard == nil {
		return nil
	}
	return d.guard.Update(func() ([]firewall.Rule, []firewall.List, error) {
		lrows, err := d.records.Everywhere(ctx, "addresses")
		if err != nil {
			return nil, nil, err
		}
		frows, err := d.records.Everywhere(ctx, "firewall")
		if err != nil {
			return nil, nil, err
		}
		lists := make([]firewall.List, 0, len(lrows))
		for _, r := range lrows {
			lists = append(lists, listOf(r))
		}
		rules, err := d.doors.Rules(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range frows {
			var s resource.FirewallSpec
			_ = json.Unmarshal(r.Spec, &s)
			rules = append(rules, firewall.Rule{Workspace: r.WorkspaceID, Name: r.Name, Doors: doorsOf(s),
				Through: s.Through, Allow: s.Allow, Deny: s.Deny, Mode: s.Mode})
		}
		return rules, lists, nil
	})
}

func doorsOf(s resource.FirewallSpec) []string {
	out := append([]string{}, s.Domains...)
	for _, c := range s.Containers {
		out = append(out, "container/"+c)
	}
	return out
}

// Load is Reload for the start of the server: when the
// declared firewalls cannot be read everything is refused, not served
// without them, and the reading is tried again until it works. The
// management port is never a route, so the panel stays reachable.
func (d *Desk) Load(ctx context.Context, retry time.Duration, failed func(error)) {
	if d.guard == nil {
		return
	}
	again := func() error { return d.load(ctx, retry, failed) }
	d.guard.SetRescue(again)
	_ = again()
}

func (d *Desk) load(ctx context.Context, retry time.Duration, failed func(error)) error {
	err := d.read(ctx)
	if err == nil {
		return nil
	}
	d.guard.Shut()
	failed(err)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
			if err := d.read(ctx); err == nil {
				return
			}
		}
	}()
	return err
}

func listOf(r store.InfraResource) firewall.List {
	var s resource.AddressesSpec
	_ = json.Unmarshal(r.Spec, &s)
	return firewall.List{Workspace: r.WorkspaceID, Name: r.Name, CIDRs: s.CIDRs, Hosts: s.Hostnames, URLs: s.URLs, RefreshMin: s.RefreshMin}
}

// --- addresses --------------------------------------------------------------

// listUsers names the firewalls and the domains of the workspace that use
// a list.
func (d *Desk) listUsers(ctx context.Context, ws, name string) ([]string, error) {
	rows, err := d.records.Rows(ctx, ws, "firewall")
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
	rules, err := d.doors.Rules(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		if r.Workspace == ws && slices.Contains(append(append([]string{}, r.Allow...), r.Deny...), name) {
			out = append(out, r.Name)
		}
	}
	return out, nil
}

func (k addressesKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.d.records.Object(ctx, r)
	users, _ := k.d.listUsers(ctx, r.WorkspaceID, r.Name)
	l := listOf(r)
	details := map[string]any{"usedBy": users, "addresses": len(l.CIDRs)}
	o.Status = &resource.Status{State: resource.StateReady, Summary: addressCount(len(l.CIDRs)), Details: details}
	if k.d.guard != nil {
		if st, ok := k.d.guard.Keeper.State(r.WorkspaceID, r.Name); ok {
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

func (k addressesKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "addresses")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k addressesKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.d.records.Row(ctx, ws, "addresses", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k addressesKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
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
		_, err := k.d.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.d.records.Save(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	return k.d.Reload(ctx)
}

func (k addressesKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	by, err := k.d.listUsers(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return desk.InUse("addresses", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	if err := k.d.records.Delete(ctx, ws, "addresses", obj.Name); err != nil {
		return err
	}
	return k.d.Reload(ctx)
}

func (k addressesKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	switch action {
	case "refresh":
	default:
		return nil, domain.Invalid("action", "unknown action "+action)
	}
	if opt.DryRun || k.d.guard == nil {
		return map[string]any{"refreshed": false}, nil
	}
	// Only this list: the action of one workspace reads nobody else's.
	k.d.guard.Keeper.RefreshOne(ctx, ws, obj.Name)
	st, _ := k.d.guard.Keeper.State(ws, obj.Name)
	return st, nil
}

// --- firewall ---------------------------------------------------------------

func (k firewallKind) object(ctx context.Context, r store.InfraResource) resource.Object {
	o := k.d.records.Object(ctx, r)
	var s resource.FirewallSpec
	_ = json.Unmarshal(r.Spec, &s)
	covers := "everything that comes in"
	if doors := doorsOf(s); len(doors) > 0 {
		covers = strings.Join(doors, ", ")
	}
	o.Status = &resource.Status{State: resource.StateReady, Summary: "guards " + covers}
	if s.Mode == firewall.ModeObserve {
		o.Status.State, o.Status.Reason, o.Status.Summary = resource.StateIdle, "Observing", "observes "+covers+" (refuses nothing)"
	}
	// One it names that is gone (deleted after the firewall was made): it
	// guards nothing there, and says so instead of looking ready.
	gone := k.d.missing(ctx, r.WorkspaceID, s)
	if len(gone) > 0 {
		o.Status.State, o.Status.Reason = resource.StateFailed, "MissingDoors"
		o.Status.Message = "there is no " + strings.Join(gone, ", no ") + ": take it out of the firewall, or make it again"
	}
	if k.d.guard == nil {
		return o
	}
	st, ok := k.d.guard.Stats(r.WorkspaceID, r.Name)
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

// missing are what a firewall names and the workspace does not have.
func (d *Desk) missing(ctx context.Context, ws string, s resource.FirewallSpec) []string {
	var out []string
	for _, name := range s.Domains {
		if d.checkDomain(ctx, ws, name) != nil {
			out = append(out, "domain "+name)
		}
	}
	for _, name := range s.Containers {
		if !d.doors.HasContainer(ctx, ws, name) {
			out = append(out, "container "+name)
		}
	}
	return out
}

// checkDomain says what is wrong with a domain, or one path of it, that a
// firewall names (nil: nothing). A path is covered when the domain has it in
// its to.
func (d *Desk) checkDomain(ctx context.Context, ws, name string) error {
	host, path, onlyPath := strings.Cut(name, "/")
	paths, ok, err := d.doors.Paths(ctx, ws, host)
	switch {
	case err != nil:
		return err
	case !ok:
		return domain.Invalid("domains", fmt.Sprintf("there is no domain %q in this workspace", host))
	case !onlyPath || slices.Contains(paths, "/"+path):
		return nil
	}
	has := ""
	if len(paths) > 0 {
		has = " (it has " + strings.Join(paths, ", ") + ")"
	}
	return domain.Invalid("domains", fmt.Sprintf("the domain %s has no path /%s of its own%s: write it in the to of the domain, with where it leads", host, path, has))
}

// Named are the paths of a domain that firewalls name, each with the name of
// one that does; in a dry run, as it would have left the firewalls.
func (d *Desk) Named(ctx context.Context, ws, host string) (map[string]string, error) {
	rows, err := d.records.Rows(ctx, ws, "firewall")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		var s resource.FirewallSpec
		_ = json.Unmarshal(r.Spec, &s)
		if o, ok := desk.Planned(ctx, "firewall", r.Name); ok {
			if _, says := o.Spec["domains"]; says {
				s = resource.FirewallSpec{}
				_ = resource.DecodeSpec(o, &s)
			}
		}
		for _, name := range s.Domains {
			if h, path, onlyPath := strings.Cut(name, "/"); onlyPath && h == host && !desk.Dropped(ctx, "firewall/"+r.Name) {
				out["/"+path] = r.Name
			}
		}
	}
	return out, nil
}

// CheckEntries checks what a rule lets in or refuses. A name that is neither
// an address nor a list would refuse everyone (allow) or nobody (deny)
// without a word: it is said when it is saved.
func (d *Desk) CheckEntries(ctx context.Context, ws, field string, entries []string) error {
	if len(entries) > 200 {
		return domain.Invalid(field, "at most 200 entries; put more in an addresses list")
	}
	for _, e := range entries {
		if _, ok := firewall.ParseEntry(e); ok {
			continue
		}
		if _, err := d.records.Row(ctx, ws, "addresses", e); err != nil && !desk.IsPlanned(ctx, "addresses", e) {
			return domain.Invalid(field, fmt.Sprintf("%q is not an address, a range or the name of an addresses list of this workspace", e))
		}
	}
	return nil
}

func (k firewallKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	rows, err := k.d.records.Rows(ctx, ws, "firewall")
	if err != nil {
		return nil, err
	}
	out := make([]resource.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, k.object(ctx, r))
	}
	return out, nil
}

func (k firewallKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	r, err := k.d.records.Row(ctx, ws, "firewall", name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.object(ctx, r), nil
}

func (k firewallKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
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
	for field, entries := range map[string][]string{"through": spec.Through, "allow": spec.Allow, "deny": spec.Deny} {
		if err := k.d.CheckEntries(ctx, ws, field, entries); err != nil {
			return err
		}
	}
	sort.Strings(spec.Domains)
	sort.Strings(spec.Containers)
	for _, name := range spec.Domains {
		if err := k.d.checkDomain(ctx, ws, name); err != nil {
			return err
		}
	}
	for _, name := range spec.Containers {
		if _, coming := desk.Coming(ctx, "container", name); !coming && !k.d.doors.HasContainer(ctx, ws, name) {
			return domain.Invalid("containers", fmt.Sprintf("there is no container %q in this workspace", name))
		}
	}
	if opt.DryRun {
		_, err := k.d.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	if _, err := k.d.records.Save(ctx, ws, obj, spec, nil, "", opt); err != nil {
		return err
	}
	return k.d.Reload(ctx)
}

func (k firewallKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	if opt.DryRun {
		return nil
	}
	if err := k.d.records.Delete(ctx, ws, "firewall", obj.Name); err != nil {
		return err
	}
	return k.d.Reload(ctx)
}

// Empty is a rule that lets nobody in, and the list with no address that
// makes it so.
type Empty struct{ Rule, List string }

// Cover is what limits who comes in at a door: the names of the rules, and
// the first that lets nobody in for the lists it allows being empty.
type Cover struct {
	Names []string
	Empty Empty
}

// Covering says what limits each of the doors: a domain with the path of it
// that answers (shop.example.com for "/", shop.example.com/admin), or
// container/NAME for the ports it publishes.
func (d *Desk) Covering(ctx context.Context, ws string, doors ...string) []Cover {
	out := make([]Cover, len(doors))
	rules, err := d.doors.Rules(ctx)
	if err != nil {
		return out
	}
	rows, err := d.records.Rows(ctx, ws, "firewall")
	if err != nil {
		return out
	}
	for _, r := range rows {
		var s resource.FirewallSpec
		_ = json.Unmarshal(r.Spec, &s)
		rules = append(rules, firewall.Rule{Workspace: ws, Name: "firewall/" + r.Name, Doors: doorsOf(s), Through: s.Through, Allow: s.Allow, Deny: s.Deny, Mode: s.Mode})
	}
	for i, door := range doors {
		c := &out[i]
		for _, r := range rules {
			if r.Workspace != ws || r.Mode == firewall.ModeObserve || !r.Covers(door) {
				continue
			}
			c.Names = append(c.Names, r.Name)
			if c.Empty.List == "" {
				c.Empty = Empty{r.Name, d.emptyList(ws, r.Allow)}
			}
			if c.Empty.List == "" {
				c.Empty = Empty{r.Name, d.emptyList(ws, r.Through)}
			}
		}
	}
	return out
}

// emptyList is the first of the lists, when none of the entries has any
// address ("": there is one, or nothing is asked).
func (d *Desk) emptyList(ws string, entries []string) string {
	first := ""
	for _, e := range entries {
		if d.guard == nil {
			return ""
		}
		st, ok := d.guard.Keeper.State(ws, e)
		if !ok || st.Count > 0 {
			return "" // an address, or a list with some
		}
		if first == "" {
			first = e
		}
	}
	return first
}
