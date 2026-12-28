package infra

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/resource"
)

type fixedResolver map[string]string

func (f fixedResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	a, ok := f[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	return []netip.Addr{netip.MustParseAddr(a)}, nil
}

// Addresses lists and firewalls are resources like the others: declared,
// checked, applied from one file, shown with what they hold and what they
// refused, and gone when deleted. The guard follows every change.
func TestFirewallAndAddresses(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	ws := "ws"
	m.Firewall = firewall.NewGuard(&firewall.Keeper{Resolver: fixedResolver{"home.example.org": "203.0.113.7"}, Dir: t.TempDir()})
	if _, err := m.Create(ctx, ws, newDomain("shop.example.com", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	obj := func(kind, name string, spec map[string]any) resource.Object {
		return resource.Object{Kind: kind, Name: name, Spec: spec}
	}

	// What is refused when declared.
	for what, o := range map[string]resource.Object{
		"an empty list":            obj("addresses", "a", map[string]any{}),
		"a bad range":              obj("addresses", "a", map[string]any{"cidrs": []any{"ten"}}),
		"a bad host":               obj("addresses", "a", map[string]any{"hostnames": []any{"http://x"}}),
		"a bad url":                obj("addresses", "a", map[string]any{"urls": []any{"ftp://x/list"}}),
		"a refresh too often":      obj("addresses", "a", map[string]any{"cidrs": []any{"10.0.0.1"}, "refreshMin": 1}),
		"a name that is a range":   obj("addresses", "10.0.0.1", map[string]any{"cidrs": []any{"10.0.0.1"}}),
		"a firewall without rules": obj("firewall", "f", map[string]any{"domains": []any{"shop.example.com"}}),
		"a mode":                   obj("firewall", "f", map[string]any{"deny": []any{"10.0.0.1"}, "mode": "audit"}),
		"a list that is not there": obj("firewall", "f", map[string]any{"allow": []any{"nobody"}}),
		"a domain that is not":     obj("firewall", "f", map[string]any{"deny": []any{"10.0.0.1"}, "domains": []any{"nope.example.com"}}),
		"a container that is not":  obj("firewall", "f", map[string]any{"deny": []any{"10.0.0.1"}, "containers": []any{"nope"}}),
	} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// One file with the list and the firewall that names it: the dry run
	// knows the list it would make.
	file := []resource.Object{
		obj("firewall", "staff", map[string]any{"domains": []any{"shop.example.com"}, "allow": []any{"home", "10.0.0.0/8"}, "deny": []any{"10.6.6.6"}}),
		obj("addresses", "home", map[string]any{"cidrs": []any{"198.51.100.4"}, "hostnames": []any{"home.example.org"}, "refreshMin": 30}),
	}
	if _, err := m.Diff(ctx, ws, file); err != nil {
		t.Fatalf("the plan: %v", err)
	}
	if list, _ := m.List(ctx, ws, "addresses", ""); len(list) != 0 {
		t.Fatal("the plan made something")
	}
	if _, err := m.Apply(ctx, ws, file, Opts{}); err != nil {
		t.Fatal(err)
	}
	m.Firewall.Keeper.Refresh(ctx, true)

	refuses := func(addr string) bool { return m.Firewall.Refuses(ws, "shop.example.com", addr+":1", "") }
	for addr, want := range map[string]bool{"198.51.100.4": false, "203.0.113.7": false, "10.1.1.1": false, "10.6.6.6": true, "192.0.2.9": true} {
		if got := refuses(addr); got != want {
			t.Errorf("%s refused = %v, want %v", addr, got, want)
		}
	}
	if m.Firewall.Refuses("other", "shop.example.com", "192.0.2.9:1", "") || m.Firewall.Refuses(ws, "blog.example.com", "192.0.2.9:1", "") {
		t.Fatal("the firewall reached beyond its workspace or its domains")
	}

	home, err := m.Get(ctx, ws, "addresses", "home")
	if err != nil || home.Status.State != resource.StateReady || home.Status.Summary != "2 addresses or ranges" {
		t.Fatalf("the list: %+v %v", home.Status, err)
	}
	if by := home.Status.Details.(map[string]any)["usedBy"].([]string); len(by) != 1 || by[0] != "firewall/staff" {
		t.Fatalf("used by: %v", by)
	}
	fw, _ := m.Get(ctx, ws, "firewall", "staff")
	stats := fw.Status.Details.(firewall.Stats)
	if fw.Status.State != resource.StateReady || stats.Refused != 2 || stats.Passed != 3 || !strings.Contains(fw.Status.Summary, "guards shop.example.com; refused 2") {
		t.Fatalf("the firewall: %+v", fw.Status)
	}
	if !strings.HasPrefix(fw.Status.Message, "latest: refused 192.0.2.9 on shop.example.com (its address is not allowed)") && !strings.HasPrefix(fw.Status.Message, "latest: refused 10.6.6.6 on shop.example.com (its address is denied)") {
		t.Fatalf("the latest refusals: %q", fw.Status.Message)
	}
	if fmt.Sprint(fw.Spec["mode"]) != "<nil>" {
		t.Fatalf("the default mode is stored as absent: %v", fw.Spec["mode"])
	}

	// Observing refuses nothing and says so.
	if _, err := m.Edit(ctx, ws, "firewall", "staff", resource.Object{Spec: map[string]any{"mode": "observe"}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if refuses("192.0.2.9") {
		t.Fatal("an observing firewall refused")
	}
	fw, _ = m.Get(ctx, ws, "firewall", "staff")
	if fw.Status.State != resource.StateIdle || fw.Status.Reason != "Observing" || fw.Status.Details.(firewall.Stats).Observed != 1 ||
		!strings.HasPrefix(fw.Status.Message, "latest: would refuse 192.0.2.9 on shop.example.com") {
		t.Fatalf("observing: %+v", fw.Status)
	}
	if _, err := m.Edit(ctx, ws, "firewall", "staff", resource.Object{Spec: map[string]any{"mode": "enforce"}}, Opts{}); err != nil {
		t.Fatal(err)
	}

	// The refresh action reads the names again; a name that stops
	// resolving keeps the list and shows the problem.
	if res, err := m.Act(ctx, ws, "addresses", "home", "refresh", nil, Opts{}); err != nil || res.(firewall.ListState).Count != 2 {
		t.Fatalf("refresh: %+v %v", res, err)
	}
	if res, _ := m.Act(ctx, ws, "addresses", "home", "refresh", nil, Opts{DryRun: true}); res.(map[string]any)["refreshed"] != false {
		t.Fatalf("a dry refresh: %+v", res)
	}
	m.Firewall.Keeper.Resolver = fixedResolver{}
	if _, err := m.Act(ctx, ws, "addresses", "home", "refresh", nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	home, _ = m.Get(ctx, ws, "addresses", "home")
	if home.Status.Reason != "RefreshFailed" || home.Status.Message == "" || refuses("203.0.113.7") {
		t.Fatalf("after a failed refresh: %+v", home.Status)
	}

	// A domain it names is deleted: the firewall says so instead of looking
	// ready, and is fine again when the domain is back.
	if _, err := m.Delete(ctx, ws, "domain", "shop.example.com", Opts{}); err != nil {
		t.Fatal(err)
	}
	fw, _ = m.Get(ctx, ws, "firewall", "staff")
	if fw.Status.State != resource.StateFailed || fw.Status.Reason != "MissingDoors" || !strings.Contains(fw.Status.Message, "shop") {
		t.Fatalf("a firewall whose domain is gone: %+v", fw.Status)
	}
	if _, err := m.Create(ctx, ws, newDomain("shop.example.com", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	if fw, _ = m.Get(ctx, ws, "firewall", "staff"); fw.Status.State != resource.StateReady {
		t.Fatalf("with the domain back: %+v", fw.Status)
	}

	// A list in use stays; once the firewall is gone both can go, and the
	// domain is open again.
	if _, err := m.Delete(ctx, ws, "addresses", "home", Opts{}); err == nil || !strings.Contains(err.Error(), "firewall/staff") {
		t.Fatalf("deleting a list in use: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "firewall", "staff", Opts{DryRun: true}); err != nil || !refuses("192.0.2.9") {
		t.Fatalf("a dry delete: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "firewall", "staff", Opts{}); err != nil {
		t.Fatal(err)
	}
	if refuses("192.0.2.9") {
		t.Fatal("a deleted firewall still refuses")
	}
	if _, err := m.Delete(ctx, ws, "addresses", "home", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Firewall.Keeper.Get(ws, "home"); ok {
		t.Fatal("a deleted list is still kept")
	}
	if l, _ := m.List(ctx, ws, "firewall", ""); len(l) != 0 {
		t.Fatalf("left: %+v", l)
	}

	// Without a guard (containers off, tests) they are stored and listed.
	m.Firewall = nil
	if _, err := m.Create(ctx, ws, obj("addresses", "lan", map[string]any{"cidrs": []any{"192.168.0.0/16"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, obj("firewall", "lan", map[string]any{"through": []any{"lan"}, "mode": "observe"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	l, _ := m.List(ctx, ws, "firewall", "")
	if len(l) != 1 || l[0].Status.Reason != "Observing" || !strings.Contains(l[0].Status.Summary, "everything that comes in") {
		t.Fatalf("without a guard: %+v", l)
	}
	if a, _ := m.List(ctx, ws, "addresses", ""); len(a) != 1 || a[0].Status.Summary != "1 address or range" {
		t.Fatalf("the list without a guard: %+v", a)
	}
	if res, err := m.Act(ctx, ws, "addresses", "lan", "refresh", nil, Opts{}); err != nil || res.(map[string]any)["refreshed"] != false {
		t.Fatalf("refresh without a guard: %v %v", res, err)
	}
}

// At the start of the server, firewalls that cannot be read shut the
// routes instead of leaving them open.
func TestLoadFirewallFailsClosed(t *testing.T) {
	m, _ := setup(t)
	m.Firewall = firewall.NewGuard(&firewall.Keeper{})
	var said error
	m.LoadFirewall(context.Background(), time.Hour, func(err error) { said = err })
	if said != nil || m.Firewall.Refuses("ws", "shop", "203.0.113.9:1", "") {
		t.Fatalf("a good load: %v", said)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel() // the store cannot be read with this
	m.LoadFirewall(gone, time.Millisecond, func(err error) { said = err })
	if said == nil || !m.Firewall.Refuses("ws", "shop", "203.0.113.9:1", "") {
		t.Fatalf("a failed load left the routes open (%v)", said)
	}
	// Read again later, it opens.
	if err := m.access().Reload(context.Background()); err != nil || m.Firewall.Refuses("ws", "shop", "203.0.113.9:1", "") {
		t.Fatalf("after a good reload: %v", err)
	}
}

// A firewall about one path of a domain and the domain stay in agreement: the
// path is one the domain has, in the same file too, and it stays while the
// firewall names it.
func TestFirewallOnAPathOfADomain(t *testing.T) {
	m, _ := domainSetup(t)
	ctx := context.Background()
	m.Firewall = firewall.NewGuard(&firewall.Keeper{Dir: t.TempDir()})
	split := map[string]any{"/": "shop", "/reports": "shop"}
	staff := func(doors ...any) resource.Object {
		return objOf("firewall", "staff", map[string]any{"domains": doors, "allow": []any{"198.51.100.4"}})
	}
	apply := func(objs ...resource.Object) error { _, err := m.Apply(ctx, "a", objs, Opts{}); return err }
	diff := func(objs ...resource.Object) error { _, err := m.Diff(ctx, "a", objs); return err }
	refused := func(what string, err error, want string) {
		t.Helper()
		if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	const noPath = "the domain shop.example.com has no path /reports of its own"

	for what, d := range map[string]resource.Object{"one place": newDomain("shop.example.com", "shop"), "nowhere": newDomain("shop.example.com", nil)} {
		refused("the plan, "+what, diff(staff("shop.example.com/reports"), d), noPath)
		refused("the file, "+what, apply(d, staff("shop.example.com/reports")), noPath)
	}
	refused("a domain written wrong", apply(newDomain("shop.example.com", map[string]any{"/": 7}), staff("shop.example.com/reports")), "domain shop.example.com: to")
	for _, kind := range []string{"firewall", "domain"} {
		if list, _ := m.List(ctx, "a", kind, ""); len(list) != 0 {
			t.Fatalf("made though the file was refused: %+v", list)
		}
	}

	both := []resource.Object{newDomain("shop.example.com", split), staff("shop.example.com/reports")}
	if err := diff(both...); err != nil {
		t.Fatal(err)
	}
	if err := apply(both...); err != nil {
		t.Fatal(err)
	}
	for route, want := range map[string]bool{"shop.example.com": false, "shop.example.com/reports": true} {
		if got := m.Firewall.Refuses("a", route, "203.0.113.9:1", ""); got != want {
			t.Errorf("%s refused: %v, want %v", route, got, want)
		}
	}

	// The path goes only after the firewall no longer names it, or with it.
	const named = "the firewall staff names the path /reports"
	whole := newDomain("shop.example.com", "shop")
	_, err := m.Edit(ctx, "a", "domain", "shop.example.com", whole, Opts{})
	refused("an edit", err, named)
	refused("the plan of a file with the domain alone", diff(whole), named)
	refused("a file with both as they were", apply(whole, staff("shop.example.com/reports")), named)
	if err := diff(whole, staff("shop.example.com")); err != nil {
		t.Errorf("the plan of changing both: %v", err)
	}
	if err := diff(whole, objOf("firewall", "staff", map[string]any{"domains": nil})); err != nil {
		t.Errorf("the plan of a firewall for everything: %v", err)
	}
	if err := apply(whole, staff("shop.example.com")); err != nil {
		t.Fatal(err)
	}

	// A domain kept for later leads visitors nowhere, and its firewall waits
	// for it; what is written then goes on being changed.
	if err := apply(both...); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Edit(ctx, "a", "domain", "shop.example.com", resource.Object{Spec: map[string]any{"to": nil}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	fw, _ := m.Get(ctx, "a", "firewall", "staff")
	if fw.Status.Reason != "MissingDoors" {
		t.Errorf("the firewall of a domain that leads nowhere: %+v", fw.Status)
	}
	if _, err := m.Edit(ctx, "a", "domain", "shop.example.com", resource.Object{Spec: map[string]any{"to": "shop", "tls": "off"}}, Opts{}); err != nil {
		t.Errorf("a domain that did not have the path: %v", err)
	}
}
