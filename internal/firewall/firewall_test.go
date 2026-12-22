package firewall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func lists(m map[string][]string) Lists {
	return func(ws, name string) (Set, bool) {
		entries, ok := m[ws+"/"+name]
		var s Set
		for _, e := range entries {
			p, _ := ParseEntry(e)
			s = append(s, p)
		}
		return s, ok
	}
}

func TestParseEntry(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.7": "203.0.113.7/32", " 10.1.2.3/8 ": "10.0.0.0/8", "2001:db8::1": "2001:db8::1/128",
		"::ffff:192.0.2.1": "192.0.2.1/32", "2001:db8::/32": "2001:db8::/32",
	} {
		if p, ok := ParseEntry(in); !ok || p.String() != want {
			t.Errorf("ParseEntry(%q) = %v %v, want %s", in, p, ok, want)
		}
	}
	for _, in := range []string{"home", "", "10.0.0.0/33", "cloudflare-v4"} {
		if _, ok := ParseEntry(in); ok {
			t.Errorf("%q was read as an address", in)
		}
	}
}

// The rules: through is about the connection, allow and deny about the
// visitor; deny wins; an observing firewall refuses nothing; a firewall
// covers its routes only; workspaces never share rules.
func TestTableRules(t *testing.T) {
	var tb Table
	if tb.Refuses("ws", "shop", "198.51.100.1:5", "") {
		t.Fatal("an empty table refused")
	}
	tb.Compile([]Rule{
		{Workspace: "ws", Name: "front", Routes: []string{"shop"}, Through: []string{"proxy"}},
		{Workspace: "ws", Name: "staff", Routes: []string{"admin"}, Allow: []string{"office", "2001:db8::/32"}, Deny: []string{"10.0.0.66"}},
		{Workspace: "ws", Name: "watch", Deny: []string{"198.51.100.0/24"}, Mode: ModeObserve},
		{Workspace: "ws", Name: "typo", Routes: []string{"blog"}, Allow: []string{"ofice"}},
		{Workspace: "other", Name: "all", Deny: []string{"0.0.0.0/0"}},
	}, lists(map[string][]string{"ws/proxy": {"192.0.2.0/24"}, "ws/office": {"10.0.0.0/8"}, "other/office": {"172.16.0.0/12"}}))

	for _, c := range []struct {
		route, visitor, peer string
		refused              bool
		by                   string
	}{
		{"shop", "198.51.100.9:1234", "192.0.2.10:443", false, ""},        // came through the proxy (and only observed by watch)
		{"shop", "198.51.100.9:1234", "198.51.100.9:1234", true, "front"}, // straight to the server
		{"shop", "203.0.113.5", "", true, "front"},                        // no peer known: not through
		{"admin", "10.1.2.3:99", "10.1.2.3:99", false, ""},                // in the office list
		{"admin", "[2001:db8::7]:99", "", false, ""},                      // in the literal range
		{"admin", "10.0.0.66:99", "", true, "staff"},                      // denied wins over allowed
		{"admin", "203.0.113.5:99", "", true, "staff"},                    // not allowed
		{"admin", "not an address", "", true, "staff"},                    // unreadable: outside every list
		{"blog", "10.1.2.3:1", "", true, "typo"},                          // a list that does not exist lets nobody in
		{"api", "203.0.113.5:1", "", false, ""},                           // no firewall names this route
	} {
		v := tb.Check("ws", c.route, c.visitor, c.peer)
		if v.Refused != c.refused || v.Firewall != c.by || (v.Refused && v.Why == "") {
			t.Errorf("%s from %s (peer %q): %+v, want refused=%v by %q", c.route, c.visitor, c.peer, v, c.refused, c.by)
		}
	}
	if !tb.Refuses("other", "x", "203.0.113.5", "") || tb.Refuses("third", "x", "203.0.113.5", "") {
		t.Fatal("workspaces share rules")
	}

	st, ok := tb.Stats("ws", "staff")
	if !ok || st.Passed != 2 || st.Refused != 3 || len(st.Last) != 3 || st.Last[0].Address != "not an address" || st.Last[1].Address != "203.0.113.5" || st.Last[0].Route != "admin" {
		t.Fatalf("staff stats: %+v", st)
	}
	watch, _ := tb.Stats("ws", "watch")
	if watch.Observed != 2 || watch.Refused != 0 || !watch.Last[0].Observed {
		t.Fatalf("watch stats: %+v", watch)
	}
	if typo, _ := tb.Stats("ws", "typo"); len(typo.Missing) != 1 || typo.Missing[0] != "ofice" {
		t.Fatalf("missing: %+v", typo)
	}
	if _, ok := tb.Stats("ws", "none"); ok {
		t.Fatal("stats of a firewall that is not there")
	}

	// Counters survive a recompile; only the newest refusals are kept.
	for i := 0; i < keepHits+5; i++ {
		tb.Check("ws", "admin", "203.0.113.5:1", "")
	}
	tb.Compile([]Rule{{Workspace: "ws", Name: "staff", Allow: []string{"10.0.0.0/8"}}}, lists(nil))
	if st, _ := tb.Stats("ws", "staff"); st.Refused != int64(3+keepHits+5) || len(st.Last) != keepHits || len(st.Missing) != 0 {
		t.Fatalf("after recompile: refused %d, last %d", st.Refused, len(st.Last))
	}
}

func TestParseList(t *testing.T) {
	set, err := ParseList("# ranges\n192.0.2.0/24\n\n 2001:db8::/32  # v6\n203.0.113.7\n")
	if err != nil || len(set) != 3 || !set.Has(netip.MustParseAddr("192.0.2.200")) || set.Has(netip.MustParseAddr("198.51.100.1")) {
		t.Fatalf("%v %v", set, err)
	}
	for _, bad := range []string{"", "# nothing\n", "<html>not a list</html>", "192.0.2.0/24\nnope\n"} {
		if _, err := ParseList(bad); err == nil {
			t.Errorf("%q was read as a list", bad)
		}
	}
}

func TestListValidate(t *testing.T) {
	if err := (List{CIDRs: []string{"10.0.0.0/8"}, Hosts: []string{"home.example.org"}, URLs: []string{"https://example.org/ips"}, RefreshMin: 30}).Validate(); err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]List{
		"cidr":    {CIDRs: []string{"ten"}},
		"host":    {Hosts: []string{"http://x"}},
		"empty":   {Hosts: []string{" "}},
		"url":     {URLs: []string{"ftp://example.org/ips"}},
		"refresh": {RefreshMin: 1},
		"long":    {RefreshMin: MaxRefresh + 1},
		"many":    {URLs: make([]string, 11)},
	} {
		if err := l.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

type fakeResolver struct {
	addrs map[string][]string
	fail  atomic.Bool
}

func (f *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if f.fail.Load() {
		return nil, errors.New("no such host")
	}
	var out []netip.Addr
	for _, a := range f.addrs[host] {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

// A list is what was typed in plus what its names resolve to and its urls
// publish; a refresh that fails keeps what it had; what was fetched is on
// disk for the next start; a deleted list leaves nothing.
func TestKeeperKeepsListsCurrent(t *testing.T) {
	var body atomic.Value
	body.Store("192.0.2.0/24\n")
	var status atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(status.Load()))
		w.Write([]byte(body.Load().(string)))
	}))
	defer srv.Close()
	dir := t.TempDir()
	res := &fakeResolver{addrs: map[string][]string{"home.example.org": {"203.0.113.7", "::ffff:203.0.113.8"}}}
	changes := 0
	k := &Keeper{Client: srv.Client(), Resolver: res, Dir: dir, Changed: func() { changes++ }}
	decl := []List{
		{Workspace: "ws", Name: "edge", CIDRs: []string{"10.0.0.0/8"}, Hosts: []string{"home.example.org"}, URLs: []string{srv.URL}},
		{Workspace: "ws", Name: "fixed", CIDRs: []string{"172.16.0.1"}},
	}
	k.Set(decl)
	has := func(name, addr string) bool {
		set, ok := k.Get("ws", name)
		return ok && set.Has(netip.MustParseAddr(addr))
	}
	if !has("edge", "10.9.9.9") || has("edge", "192.0.2.5") || !has("fixed", "172.16.0.1") {
		t.Fatal("before the first refresh a list holds what was typed in")
	}
	if _, ok := k.Get("ws", "none"); ok {
		t.Fatal("a list that is not declared")
	}
	ctx := context.Background()
	if !k.Refresh(ctx, false) || changes != 1 {
		t.Fatalf("first refresh: changes %d", changes)
	}
	if !has("edge", "192.0.2.5") || !has("edge", "203.0.113.7") || !has("edge", "203.0.113.8") {
		t.Fatal("fetched addresses are missing")
	}
	st, _ := k.State("ws", "edge")
	if st.Count != 4 || st.Refreshed.IsZero() || st.Problem != "" {
		t.Fatalf("state: %+v", st)
	}
	if k.Refresh(ctx, false) {
		t.Fatal("refreshed again before it was due")
	}
	if k.Refresh(ctx, true) || changes != 1 {
		t.Fatal("a refresh that reads the same list is no change")
	}

	// One list read on its own leaves the others alone.
	k.Set(append(decl, List{Workspace: "other", Name: "theirs", Hosts: []string{"home.example.org"}}))
	if !k.RefreshOne(ctx, "other", "theirs") {
		t.Fatal("the one list was not read")
	}
	before, _ := k.State("ws", "edge")
	if k.RefreshOne(ctx, "other", "theirs") || k.RefreshOne(ctx, "ws", "fixed") || k.RefreshOne(ctx, "ws", "none") {
		t.Fatal("nothing changed, yet a change was reported")
	}
	if after, _ := k.State("ws", "edge"); !after.Refreshed.Equal(before.Refreshed) {
		t.Fatal("reading one list read another workspace's too")
	}
	changes = 1
	k.Set(decl)

	// The published list changes.
	body.Store("198.51.100.0/24\n")
	if !k.Refresh(ctx, true) || !has("edge", "198.51.100.1") || has("edge", "192.0.2.5") {
		t.Fatal("the new published list was not taken")
	}
	// Then every kind of failure: the list keeps what it had and says why.
	for name, breakIt := range map[string]func(){
		"status":    func() { status.Store(500) },
		"not list":  func() { status.Store(200); body.Store("<html>moved</html>") },
		"too large": func() { body.Store(strings.Repeat("192.0.2.1\n", maxListBytes/10+10)) },
		"dns":       func() { body.Store("198.51.100.0/24\n"); res.fail.Store(true) },
	} {
		breakIt()
		if k.Refresh(ctx, true) {
			t.Fatalf("%s: a failed refresh changed the list", name)
		}
		if st, _ := k.State("ws", "edge"); st.Problem == "" || !has("edge", "198.51.100.1") || !has("edge", "203.0.113.7") {
			t.Fatalf("%s: state %+v", name, st)
		}
	}
	res.fail.Store(false)

	// A new keeper (a restart) starts from the disk, before any fetch.
	k2 := &Keeper{Dir: dir}
	k2.Set(decl)
	if set, _ := k2.Get("ws", "edge"); !set.Has(netip.MustParseAddr("198.51.100.1")) || !set.Has(netip.MustParseAddr("203.0.113.7")) {
		t.Fatal("the fetched list was not kept between runs")
	}
	if st, _ := k2.State("ws", "edge"); st.Refreshed.IsZero() || st.Count != 4 {
		t.Fatalf("state after a restart: %+v", st)
	}
	// Without a client nothing is fetched, and it says so.
	k2.Refresh(ctx, true)
	if st, _ := k2.State("ws", "edge"); st.Problem == "" {
		t.Fatal("no client, no problem reported")
	}

	// A changed declaration keeps the fetched part until it is read again.
	decl[0].CIDRs = []string{"10.1.0.0/16"}
	k.Set(decl)
	if !has("edge", "198.51.100.1") || !has("edge", "10.1.2.3") || has("edge", "10.9.9.9") {
		t.Fatal("after an edit")
	}
	// Deleted: gone from memory and from the disk.
	k.Set(decl[1:])
	if _, ok := k.Get("ws", "edge"); ok {
		t.Fatal("still there")
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*")); len(files) != 0 {
		t.Fatalf("left on disk: %v", files)
	}
	if _, ok := k.State("ws", "edge"); ok {
		t.Fatal("state of a deleted list")
	}
	_ = os.WriteFile(filepath.Join(dir, "ws_bad.json"), []byte("{"), 0o600)
	k.Set([]List{{Workspace: "ws", Name: "bad", Hosts: []string{"x.example.org"}}})
	if set, ok := k.Get("ws", "bad"); !ok || len(set) != 0 {
		t.Fatal("a damaged file should give an empty list")
	}
}

// Run refreshes on its own and when Set wakes it; the guard compiles the
// rules again when a list changes.
func TestGuardFollowsItsLists(t *testing.T) {
	res := &fakeResolver{addrs: map[string][]string{"home.example.org": {"203.0.113.7"}}}
	g := NewGuard(&Keeper{Resolver: res})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Keeper.Run(ctx); close(done) }()
	time.Sleep(50 * time.Millisecond) // Run is up
	g.Load([]Rule{{Workspace: "ws", Name: "home", Allow: []string{"home"}}},
		[]List{{Workspace: "ws", Name: "home", Hosts: []string{"home.example.org"}}})
	deadline := time.Now().Add(5 * time.Second)
	for g.Refuses("ws", "any", "203.0.113.7:1", "") {
		if time.Now().After(deadline) {
			t.Fatal("the rule never saw the resolved address")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !g.Refuses("ws", "any", "203.0.113.9:1", "") {
		t.Fatal("another address was let in")
	}
	cancel()
	<-done
}

// A source taken out of a list does not stay let in while the sources
// left cannot be read; a list deleted while it was being read leaves no
// file behind.
func TestChangedAndDeletedListsKeepNothing(t *testing.T) {
	dir := t.TempDir()
	res := &fakeResolver{addrs: map[string][]string{"a.example.org": {"203.0.113.7"}, "b.example.org": {"203.0.113.8"}}}
	k := &Keeper{Resolver: res, Dir: dir}
	ctx := context.Background()
	k.Set([]List{{Workspace: "ws", Name: "l", Hosts: []string{"a.example.org", "b.example.org"}}})
	k.Refresh(ctx, true)
	has := func(addr string) bool {
		set, _ := k.Get("ws", "l")
		return set.Has(netip.MustParseAddr(addr))
	}
	if !has("203.0.113.7") || !has("203.0.113.8") {
		t.Fatal("the list was not read")
	}
	// Only the refresh time changes: what was read stays.
	k.Set([]List{{Workspace: "ws", Name: "l", Hosts: []string{"a.example.org", "b.example.org"}, RefreshMin: 30}})
	if !has("203.0.113.8") {
		t.Fatal("a change that is not of the sources dropped what was read")
	}
	res.fail.Store(true)
	k.Set([]List{{Workspace: "ws", Name: "l", Hosts: []string{"a.example.org"}}})
	k.Refresh(ctx, true)
	if has("203.0.113.8") {
		t.Fatal("the source taken out is still let in")
	}

	// Deleted while its names were being looked up.
	hook := &hookResolver{fakeResolver: &fakeResolver{addrs: res.addrs}}
	k2 := &Keeper{Resolver: hook, Dir: dir}
	k2.Set([]List{{Workspace: "ws", Name: "gone", Hosts: []string{"a.example.org"}}})
	hook.during = func() { k2.Set(nil) }
	k2.Refresh(ctx, true)
	if _, err := os.Stat(k2.file(key("ws", "gone"))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a deleted list left its file: %v", err)
	}
}

type hookResolver struct {
	*fakeResolver
	during func()
}

func (h *hookResolver) LookupNetIP(ctx context.Context, n, host string) ([]netip.Addr, error) {
	if h.during != nil {
		h.during()
	}
	return h.fakeResolver.LookupNetIP(ctx, n, host)
}

// A guard that could not read what is declared refuses everything until
// it is loaded.
func TestGuardShut(t *testing.T) {
	g := NewGuard(&Keeper{})
	if g.Refuses("ws", "web", "203.0.113.9:1", "") {
		t.Fatal("no rules, yet refused")
	}
	g.Shut()
	if !g.Refuses("ws", "web", "203.0.113.9:1", "") || !g.Refuses("other", "x", "127.0.0.1:1", "") {
		t.Fatal("shut, yet something passed")
	}
	g.Load(nil, nil)
	if g.Refuses("ws", "web", "203.0.113.9:1", "") {
		t.Fatal("loaded, yet still shut")
	}
}
