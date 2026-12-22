package firewall

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// List is an addresses list as declared.
type List struct {
	Workspace string
	Name      string
	// CIDRs: addresses and ranges typed in.
	CIDRs []string
	// Hosts: names whose addresses are in the list (an address that changes,
	// kept at a dynamic DNS name).
	Hosts []string
	// URLs: addresses that publish a list, one address or range per line.
	URLs []string
	// RefreshMin: how often hosts and URLs are read again.
	RefreshMin int
}

// Limits of what a list may hold and fetch.
const (
	MaxEntries     = 20000
	maxListBytes   = 2 << 20
	DefaultRefresh = 60 // minutes
	MinRefresh     = 5
	MaxRefresh     = 7 * 24 * 60
)

// Validate checks a list as declared.
func (l List) Validate() error {
	for _, c := range l.CIDRs {
		if _, ok := ParseEntry(c); !ok {
			return fmt.Errorf("cidrs: %q is not an address or a range (203.0.113.7, 10.0.0.0/8, 2001:db8::/32)", c)
		}
	}
	for _, h := range l.Hosts {
		if h = strings.TrimSpace(h); h == "" || strings.ContainsAny(h, " /:") || len(h) > 253 {
			return fmt.Errorf("hosts: %q is not a host name", h)
		}
	}
	for _, u := range l.URLs {
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return fmt.Errorf("urls: %q is not an http(s) address", u)
		}
	}
	if len(l.CIDRs) > MaxEntries || len(l.Hosts) > 50 || len(l.URLs) > 10 {
		return fmt.Errorf("a list holds at most %d addresses, 50 hosts and 10 urls", MaxEntries)
	}
	if l.RefreshMin != 0 && (l.RefreshMin < MinRefresh || l.RefreshMin > MaxRefresh) {
		return fmt.Errorf("refreshMin: between %d and %d minutes (default %d)", MinRefresh, MaxRefresh, DefaultRefresh)
	}
	return nil
}

func (l List) every() time.Duration {
	if l.RefreshMin > 0 {
		return time.Duration(l.RefreshMin) * time.Minute
	}
	return DefaultRefresh * time.Minute
}

func (l List) dynamic() bool { return len(l.Hosts) > 0 || len(l.URLs) > 0 }

// ListState is what a list holds now.
type ListState struct {
	Count     int       `json:"addresses"`
	Refreshed time.Time `json:"refreshedAt,omitzero"`
	// Problem: why the last refresh failed; the list keeps what it had.
	Problem string `json:"problem,omitempty"`
}

type listEntry struct {
	list    List
	key     string // what was declared: a change reads it again at once
	fetched Set    // from hosts and urls
	state   ListState
	next    time.Time
}

// Resolver looks a host name up (net.DefaultResolver).
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Keeper holds the lists and keeps the ones that change current. What it
// fetched is kept in dir, so a restart does not start with empty lists
// (an empty allow list would close the routes until the first fetch).
type Keeper struct {
	Client   *http.Client // fetches urls; must check the address it reaches
	Resolver Resolver
	Dir      string
	Log      *slog.Logger
	// Changed is called when a refresh changed a list.
	Changed func()

	mu    sync.Mutex
	lists map[string]*listEntry
	wake  chan struct{}
}

func key(ws, name string) string { return ws + "/" + name }

func declared(l List) string {
	b, _ := json.Marshal(l)
	return string(b)
}

// Set replaces the declared lists. New and changed ones are read on the
// next pass of Run; until then they hold what was typed in and what the
// last run left on disk.
func (k *Keeper) Set(lists []List) {
	k.mu.Lock()
	defer k.mu.Unlock()
	next := map[string]*listEntry{}
	for _, l := range lists {
		id := key(l.Workspace, l.Name)
		e := k.lists[id]
		if e == nil || e.key != declared(l) {
			was := e
			e = &listEntry{list: l, key: declared(l)}
			if was != nil && l.dynamic() && sameSources(was.list, l) {
				e.fetched, e.state = was.fetched, was.state
			} else if was != nil && l.dynamic() {
				// Its sources changed: what the old ones gave is not kept (a
				// source taken out would stay let in while another fails).
				e.state.Refreshed = time.Time{}
			} else if l.dynamic() {
				e.fetched, e.state.Refreshed = k.load(id)
			}
		}
		e.state.Count = len(k.setOf(e))
		next[id] = e
	}
	for id := range k.lists {
		if next[id] == nil && k.Dir != "" {
			_ = os.Remove(k.file(id)) // a deleted list leaves nothing behind
		}
	}
	k.lists = next
	k.poke()
}

func (k *Keeper) poke() {
	if k.wake != nil {
		select {
		case k.wake <- struct{}{}:
		default:
		}
	}
}

func (k *Keeper) setOf(e *listEntry) Set {
	var out Set
	for _, c := range e.list.CIDRs {
		if p, ok := ParseEntry(c); ok {
			out = append(out, p)
		}
	}
	return append(out, e.fetched...)
}

// Get is the Lists of a Table.
func (k *Keeper) Get(workspace, name string) (Set, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.lists[key(workspace, name)]
	if e == nil {
		return nil, false
	}
	return k.setOf(e), true
}

// State reports a list's state.
func (k *Keeper) State(workspace, name string) (ListState, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.lists[key(workspace, name)]
	if e == nil {
		return ListState{}, false
	}
	return e.state, true
}

// Run refreshes the lists that change until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	k.mu.Lock()
	k.wake = make(chan struct{}, 1)
	k.mu.Unlock()
	for {
		k.Refresh(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-k.wake:
		case <-time.After(time.Minute):
		}
	}
}

// Refresh reads the lists that are due (all of them with force) and
// reports whether any changed.
func (k *Keeper) Refresh(ctx context.Context, force bool) bool {
	return k.refresh(ctx, func(e *listEntry, now time.Time) bool { return force || !now.Before(e.next) })
}

// RefreshOne reads one list now, whatever its schedule.
func (k *Keeper) RefreshOne(ctx context.Context, workspace, name string) bool {
	id := key(workspace, name)
	return k.refresh(ctx, func(e *listEntry, _ time.Time) bool { return key(e.list.Workspace, e.list.Name) == id })
}

func (k *Keeper) refresh(ctx context.Context, pick func(*listEntry, time.Time) bool) bool {
	now := time.Now()
	k.mu.Lock()
	var due []*listEntry
	for _, e := range k.lists {
		if e.list.dynamic() && pick(e, now) {
			due = append(due, e)
		}
	}
	k.mu.Unlock()
	changed := false
	for _, e := range due {
		set, err := k.fetch(ctx, e.list)
		k.mu.Lock()
		e.next = time.Now().Add(e.list.every())
		if err != nil {
			e.state.Problem = err.Error()
			e.next = time.Now().Add(min(e.list.every(), 5*time.Minute)) // sooner after a failure
			if k.Log != nil {
				k.Log.Warn("addresses list not refreshed; it keeps what it had", "list", e.list.Name, "error", err)
			}
		} else {
			if !same(e.fetched, set) {
				changed = true
			}
			e.fetched, e.state.Problem, e.state.Refreshed = set, "", time.Now().UTC()
			// Only a list still declared as it was read is kept on disk: one
			// deleted or changed meanwhile must not leave its file behind.
			if id := key(e.list.Workspace, e.list.Name); k.lists[id] == e {
				k.save(id, set, e.state.Refreshed)
			}
		}
		e.state.Count = len(k.setOf(e))
		k.mu.Unlock()
	}
	if changed && k.Changed != nil {
		k.Changed()
	}
	return changed
}

// sameSources: the two read the same host names and published lists.
func sameSources(a, b List) bool {
	return slices.Equal(a.Hosts, b.Hosts) && slices.Equal(a.URLs, b.URLs)
}

func same(a, b Set) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (k *Keeper) fetch(ctx context.Context, l List) (Set, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	seen := map[netip.Prefix]bool{}
	var problems []string
	for _, h := range l.Hosts {
		r := k.Resolver
		if r == nil {
			r = net.DefaultResolver
		}
		addrs, err := r.LookupNetIP(ctx, "ip", strings.TrimSpace(h))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", h, err))
			continue
		}
		for _, a := range addrs {
			a = a.Unmap()
			seen[netip.PrefixFrom(a, a.BitLen())] = true
		}
	}
	for _, u := range l.URLs {
		set, err := k.get(ctx, u)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", u, err))
			continue
		}
		for _, p := range set {
			seen[p] = true
		}
	}
	// One source that fails keeps the whole list as it was: half a list
	// would refuse people the full one lets in.
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	if len(seen) > MaxEntries {
		return nil, fmt.Errorf("more than %d addresses", MaxEntries)
	}
	out := make(Set, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

func (k *Keeper) get(ctx context.Context, url string) (Set, error) {
	if k.Client == nil {
		return nil, errors.New("this server fetches no lists")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := k.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxListBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxListBytes {
		return nil, fmt.Errorf("larger than %d MB", maxListBytes>>20)
	}
	return ParseList(string(body))
}

// ParseList reads a published list: one address or range per line; blank
// lines and what follows a # are skipped. A line that is neither is an
// error: a page that is not a list must not become an empty list.
func ParseList(text string) (Set, error) {
	var out Set
	sc := bufio.NewScanner(strings.NewReader(text))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		p, ok := ParseEntry(line)
		if !ok {
			return nil, fmt.Errorf("line %d is not an address or a range", n)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("it lists no address")
	}
	return out, nil
}

type saved struct {
	At   time.Time `json:"at"`
	List []string  `json:"list"`
}

func (k *Keeper) file(id string) string {
	return filepath.Join(k.Dir, strings.ReplaceAll(id, "/", "_")+".json")
}

func (k *Keeper) save(id string, set Set, at time.Time) {
	if k.Dir == "" {
		return
	}
	s := saved{At: at}
	for _, p := range set {
		s.List = append(s.List, p.String())
	}
	b, _ := json.Marshal(s)
	if err := os.MkdirAll(k.Dir, 0o700); err == nil {
		err = os.WriteFile(k.file(id), b, 0o600)
		if err != nil && k.Log != nil {
			k.Log.Warn("addresses list not kept on disk", "error", err)
		}
	}
}

func (k *Keeper) load(id string) (Set, time.Time) {
	if k.Dir == "" {
		return nil, time.Time{}
	}
	b, err := os.ReadFile(k.file(id))
	if err != nil {
		return nil, time.Time{}
	}
	var s saved
	if json.Unmarshal(b, &s) != nil {
		return nil, time.Time{}
	}
	var out Set
	for _, c := range s.List {
		if p, ok := ParseEntry(c); ok {
			out = append(out, p)
		}
	}
	return out, s.At
}
