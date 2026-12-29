// Package firewall decides who may come in to what a workspace
// serves.
//
// Nothing here is fixed in code. A firewall is a resource a workspace
// declares (kind: firewall): which of its domains and published ports it covers and which
// addresses may come in. The addresses are literals or the names of lists
// (kind: addresses) that keep themselves current: typed in, resolved from
// host names, or fetched from an address that publishes them.
//
// It works where capivaraflow answers for the domains, not in the system's
// packet filter: it needs no root, cannot clash with rules somebody else
// keeps there, and never covers the management port, so a wrong rule closes
// a site, not the way back in to fix it.
package firewall

import (
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Modes of a firewall.
const (
	ModeEnforce = "enforce" // refuse what the rules refuse
	ModeObserve = "observe" // let everything through and record what would be refused
)

// Rule is one firewall as declared.
type Rule struct {
	Workspace string
	Name      string
	// Doors it covers: a domain (shop.example.com), one of its paths
	// (shop.example.com/admin; shop.example.com/ is what no other path of it
	// answers), or container/NAME for the ports a container publishes;
	// empty: every one of the workspace.
	Doors []string
	// Through: the connection itself must come from one of these (a proxy
	// in front of the server). Empty: from anywhere.
	Through []string
	// Allow: visitors let in. Empty: everyone not denied.
	Allow []string
	// Deny: visitors refused, whatever Allow says.
	Deny []string
	Mode string
}

// Covers reports whether the rule is about a way in: a domain with the path
// of it that answers (shop.example.com/admin; only the domain for the path
// "/"), or container/NAME.
func (r Rule) Covers(route string) bool {
	host, _, _ := strings.Cut(route, "/")
	return len(r.Doors) == 0 || slices.ContainsFunc(r.Doors, func(d string) bool {
		return d == route || d == host || (route == host && d == host+"/")
	})
}

// Entries of Through, Allow and Deny are an address, a range (CIDR) or the
// name of an addresses list of the workspace.

// ParseEntry reads an address or a range; ok is false for a list's name.
func ParseEntry(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

// Set is a group of ranges.
type Set []netip.Prefix

// Has reports whether a is in the set.
func (s Set) Has(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range s {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Verdict is what the firewalls say about one connection.
type Verdict struct {
	// Refused: do not serve it. Firewall and Why say which rule and why.
	Refused  bool
	Firewall string
	Why      string
}

// Hit is one connection a firewall refused or, observing, would have.
type Hit struct {
	At time.Time `json:"at"`
	// Route is what it came in through, as in Rule.Doors.
	Route   string `json:"route"`
	Address string `json:"address"`
	Why     string `json:"why"`
	// Observed: it was let through, the firewall only observes.
	Observed bool `json:"observed,omitempty"`
}

// Stats is what a firewall has seen since the server started.
type Stats struct {
	Passed   int64 `json:"passed"`
	Refused  int64 `json:"refused"`
	Observed int64 `json:"wouldRefuse"`
	// Last are the most recent refusals, newest first.
	Last []Hit `json:"last"`
	// Missing are names in its rules that are no list of the workspace.
	Missing []string `json:"missing,omitempty"`
}

const keepHits = 20

type compiled struct {
	rule                 Rule
	through, allow, deny Set
	// limits say whether the rule has that part at all (an empty set from
	// a list that has no addresses yet still limits).
	limitsThrough, limitsAllow bool
	missing                    []string

	mu    sync.Mutex
	stats Stats
}

// Table is the compiled firewalls of every workspace. The zero value lets
// everything through.
type Table struct {
	mu sync.RWMutex
	by map[string][]*compiled // by workspace
}

// Lists gives the current addresses of a workspace's list; ok is false when
// the workspace has no list of that name.
type Lists func(workspace, name string) (Set, bool)

// Compile replaces the table's rules. Counters of firewalls that stay are
// kept.
func (t *Table) Compile(rules []Rule, lists Lists) {
	t.mu.Lock()
	defer t.mu.Unlock()
	old := map[string]Stats{}
	for _, cs := range t.by {
		for _, c := range cs {
			c.mu.Lock()
			old[c.rule.Workspace+"/"+c.rule.Name] = c.stats
			c.mu.Unlock()
		}
	}
	by := map[string][]*compiled{}
	for _, r := range rules {
		c := &compiled{rule: r, limitsThrough: len(r.Through) > 0, limitsAllow: len(r.Allow) > 0}
		resolve := func(entries []string) Set {
			var out Set
			for _, e := range entries {
				if p, ok := ParseEntry(e); ok {
					out = append(out, p)
					continue
				}
				set, ok := lists(r.Workspace, e)
				if !ok {
					c.missing = append(c.missing, e)
					continue
				}
				out = append(out, set...)
			}
			return out
		}
		c.through, c.allow, c.deny = resolve(r.Through), resolve(r.Allow), resolve(r.Deny)
		sort.Strings(c.missing)
		c.stats = old[r.Workspace+"/"+r.Name]
		c.stats.Missing = c.missing
		by[r.Workspace] = append(by[r.Workspace], c)
	}
	t.by = by
}

// Check asks the workspace's firewalls about a connection to one of its
// routes: visitor is who asks (behind a trusted proxy, the address the proxy
// reports) and peer the other end of the connection itself. An address that
// cannot be read is treated as outside every list.
func (t *Table) Check(workspace, route, visitor, peer string) Verdict {
	t.mu.RLock()
	cs := t.by[workspace]
	t.mu.RUnlock()
	if len(cs) == 0 {
		return Verdict{}
	}
	v, p := parseAddr(visitor), parseAddr(peer)
	var out Verdict
	for _, c := range cs {
		if !c.rule.Covers(route) {
			continue
		}
		why := c.refuses(v, p)
		observe := c.rule.Mode == ModeObserve
		c.mu.Lock()
		switch {
		case why == "":
			c.stats.Passed++
		case observe:
			c.stats.Observed++
		default:
			c.stats.Refused++
		}
		if why != "" {
			addr := visitor
			if v.IsValid() {
				addr = v.String() // without the port
			}
			hit := Hit{At: time.Now().UTC(), Route: route, Address: addr, Why: why, Observed: observe}
			c.stats.Last = append([]Hit{hit}, c.stats.Last...)
			if len(c.stats.Last) > keepHits {
				c.stats.Last = c.stats.Last[:keepHits]
			}
		}
		c.mu.Unlock()
		if why != "" && !observe && !out.Refused {
			out = Verdict{Refused: true, Firewall: c.rule.Name, Why: why}
		}
	}
	return out
}

func parseAddr(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	a, _ := netip.ParseAddr(strings.Trim(s, "[]"))
	return a.Unmap()
}

// refuses says why the rule refuses the connection ("" when it does not).
func (c *compiled) refuses(visitor, peer netip.Addr) string {
	if c.limitsThrough && (!peer.IsValid() || !c.through.Has(peer)) {
		return fmt.Sprintf("it did not come through %s", strings.Join(c.rule.Through, ", "))
	}
	if visitor.IsValid() && c.deny.Has(visitor) {
		return "its address is denied"
	}
	if c.limitsAllow && (!visitor.IsValid() || !c.allow.Has(visitor)) {
		return "its address is not allowed"
	}
	return ""
}

// Stats returns what a firewall has seen; ok is false when the table does
// not have it.
func (t *Table) Stats(workspace, name string) (Stats, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	for _, c := range t.by[workspace] {
		if c.rule.Name == name {
			c.mu.Lock()
			defer c.mu.Unlock()
			s := c.stats
			s.Last = append([]Hit{}, s.Last...)
			return s, true
		}
	}
	return Stats{}, false
}

// Guard is the firewalls and the lists they name, kept together: Load takes
// what is declared, and a list that changes compiles the rules again.
type Guard struct {
	updating sync.Mutex // one Update at a time
	Table
	Keeper *Keeper

	mu    sync.Mutex
	rules []Rule
	// shut: what is declared could not be read, so nothing is known to be
	// allowed. Everybody is refused until a Load.
	shut atomic.Bool
	// rescue reads what is declared again, for as long as it takes.
	rescue func() error
}

// Shut refuses everything until the next Load: the answer when the
// declared firewalls could not be read, instead of serving without them.
func (g *Guard) Shut() { g.shut.Store(true) }

// SetRescue says how to go on when what is declared cannot be read after a
// change; Rescue is that, or nil before the server has started.
func (g *Guard) SetRescue(again func() error) {
	g.mu.Lock()
	g.rescue = again
	g.mu.Unlock()
}

// Rescue is what SetRescue was given.
func (g *Guard) Rescue() func() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rescue
}

// Refuses is the table's answer, or yes to everything while shut.
func (g *Guard) Refuses(workspace, route, visitor, peer string) bool {
	if g.shut.Load() {
		return true
	}
	return g.Table.Refuses(workspace, route, visitor, peer)
}

// NewGuard builds a guard over a keeper.
func NewGuard(k *Keeper) *Guard {
	g := &Guard{Keeper: k}
	k.Changed = g.recompile
	return g
}

// Update loads what read returns, one update at a time: reading and loading
// go together, so that of two changes at once the older reading is never the
// one loaded last. A reading that fails changes nothing.
func (g *Guard) Update(read func() ([]Rule, []List, error)) error {
	g.updating.Lock()
	defer g.updating.Unlock()
	rules, lists, err := read()
	if err != nil {
		return err
	}
	g.Load(rules, lists)
	return nil
}

// Load replaces what is declared.
func (g *Guard) Load(rules []Rule, lists []List) {
	g.Keeper.Set(lists)
	g.mu.Lock()
	g.rules = rules
	g.mu.Unlock()
	g.recompile()
	g.shut.Store(false)
}

func (g *Guard) recompile() {
	g.mu.Lock()
	rules := g.rules
	g.mu.Unlock()
	g.Compile(rules, g.Keeper.Get)
}

// Refuses is Check for callers that only need the answer (the router).
func (t *Table) Refuses(workspace, route, visitor, peer string) bool {
	return t.Check(workspace, route, visitor, peer).Refused
}
