package infra

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

func domainSetup(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rt := routing.New(nil, routing.NoServices{}, quietLog())
	rt.SetTLS(routing.TLSOptions{UIHost: "panel.example.net"})
	m := &Manager{Store: st, Routes: rt}
	for _, ws := range []string{"a", "b", domain.SystemWorkspaceID} {
		if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: ws, Name: "Shop", Slug: "shop"}); err != nil {
			t.Fatal(err)
		}
	}
	return m, st
}

func newDomain(name string, to any) resource.Object {
	spec := map[string]any{}
	if to != nil {
		spec["to"] = to
	}
	return resource.Object{Kind: "domain", Name: name, Spec: spec}
}

// The first workspace that uses a domain owns it and every name under it;
// capivaraflow's own domain and local names are shared name by name.
func TestDomainsBelongToOneWorkspace(t *testing.T) {
	m, _ := domainSetup(t)
	ctx := context.Background()
	use := func(ws, name string) error {
		_, err := m.Create(ctx, ws, newDomain(name, "shop"), Opts{})
		return err
	}
	for _, step := range []struct {
		ws, name, refused string
	}{
		{"a", "shop.example.com", ""},
		{"a", "*.blog.example.com", ""},
		{"a", "example.com", ""},
		{"b", "x.example.com", "another workspace"},
		{"b", "shop.example.com", "another workspace"},
		{"b", "*.example.com", "another workspace"},
		// Under capivaraflow's domain each workspace gets the names it uses.
		{"a", "one.example.net", ""},
		{"b", "two.example.net", ""},
		{"b", "x.one.example.net", "another workspace"},
		{"b", "example.net", "capivaraflow itself"},
		{"b", "*.example.net", "capivaraflow itself"},
		{"b", "panel.example.net", "capivaraflow itself"},
		// The system workspace's domains are its own as well.
		{domain.SystemWorkspaceID, "sys.example.org", ""},
		{"b", "solo.example.org", "another workspace"},
		{"a", "api.localhost", ""},
		{"b", "web.localhost", ""},
		{"b", "api.localhost", "another workspace"},
		{"b", "com", "a domain, like"},
		{"b", "github.io", "public suffix"},
		{"b", "10.0.0.1", "this server"},
		{"b", "http://x.example.org", "a domain, like"},
		{"b", "Mine.Dev.", ""},
		{"a", "m.mine.dev", "another workspace"},
	} {
		err := use(step.ws, step.name)
		if step.refused == "" && err != nil {
			t.Errorf("%s in %s: %v", step.name, step.ws, err)
		}
		if step.refused != "" && (err == nil || !strings.Contains(err.Error(), step.refused)) {
			t.Errorf("%s in %s: %v, want %q", step.name, step.ws, err, step.refused)
		}
	}
	// A dry run takes nothing.
	if _, err := m.Create(ctx, "a", newDomain("dry.dev", nil), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if err := use("b", "dry.dev"); err != nil {
		t.Fatalf("a dry run took it: %v", err)
	}
	// Given back, somebody else may have it.
	if _, err := m.Delete(ctx, "b", "domain", "mine.dev", Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := use("a", "m.mine.dev"); err != nil {
		t.Fatal(err)
	}
	// Every workspace's, for an administrator.
	list, in, err := m.AllDomains(ctx)
	if err != nil || len(list) != 10 || len(in) != 10 {
		t.Fatalf("all: %d %v", len(list), err)
	}
}

// What a domain says of its visitors is kept like a firewall of its own.
func TestDomainVisitors(t *testing.T) {
	m, _ := domainSetup(t)
	ctx := context.Background()
	m.Firewall = firewall.NewGuard(&firewall.Keeper{Dir: t.TempDir()})
	m.Routes.UseGuard(m.Firewall)
	obj := newDomain("admin.example.com", "shop")
	obj.Spec["allow"] = []any{"office"}
	if _, err := m.Create(ctx, "a", obj, Opts{}); err == nil || !strings.Contains(err.Error(), "office") {
		t.Fatalf("a list that is not there: %v", err)
	}
	office := resource.Object{Kind: "addresses", Name: "office", Spec: map[string]any{"cidrs": []any{"198.51.100.0/24"}}}
	if _, err := m.Apply(ctx, "a", []resource.Object{obj, office}, Opts{}); err != nil {
		t.Fatal(err)
	}
	refuses := func(name, who string) bool { return m.Firewall.Refuses("a", name, who+":1", "") }
	if refuses("admin.example.com", "198.51.100.9") || !refuses("admin.example.com", "203.0.113.9") || refuses("shop.example.com", "203.0.113.9") {
		t.Fatal("the domain's own rule")
	}
	o, _ := m.Get(ctx, "a", "domain", "admin.example.com")
	if v, ok := o.Status.Details.(map[string]any)["visitors"].(firewall.Stats); !ok || v.Refused != 1 {
		t.Fatalf("what it refused: %+v", o.Status.Details)
	}
	if _, err := m.Delete(ctx, "a", "addresses", "office", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "admin.example.com") {
		t.Fatalf("a list a domain uses: %v", err)
	}
	if _, err := m.Edit(ctx, "a", "domain", "admin.example.com", resource.Object{Spec: map[string]any{"allow": nil}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if refuses("admin.example.com", "203.0.113.9") {
		t.Fatal("the rule stayed")
	}
}

// The log of who came in and the usage of every domain; deleting a domain
// forgets its requests.
func TestDomainLogsAndUsage(t *testing.T) {
	m, st := domainSetup(t)
	ctx := context.Background()
	long := strings.Repeat("a", 60) + ".example.com"
	for _, name := range []string{"shop.example.com", long} {
		if _, err := m.Create(ctx, "a", newDomain(name, "shop"), Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	if err := st.SaveRouteAccess(ctx, []domain.RouteAccess{
		{WorkspaceID: "a", Route: "shop.example.com", At: now.Add(-time.Minute), Method: "GET", Path: "/a", Status: 200, IP: "203.0.113.1"},
		{WorkspaceID: "a", Route: "shop.example.com", At: now.Add(-48 * time.Hour), Method: "GET", Path: "/b", Status: 500, IP: "203.0.113.1"},
		{WorkspaceID: "a", Route: domain.AccessKey(long), At: now.Add(-48 * time.Hour), Method: "GET", Path: "/c", Status: 200, IP: "203.0.113.1"},
	}); err != nil {
		t.Fatal(err)
	}
	logs := func(name string, args map[string]any) []domain.RouteAccess {
		t.Helper()
		res, err := m.Act(ctx, "a", "domain", name, "logs", args, Opts{})
		if err != nil {
			t.Fatal(err)
		}
		return res.([]domain.RouteAccess)
	}
	if l := logs("shop.example.com", nil); len(l) != 2 {
		t.Fatalf("logs: %+v", l)
	}
	if l := logs(long, nil); len(l) != 1 {
		t.Fatalf("logs of a long name: %+v", l)
	}
	if l := logs("shop.example.com", map[string]any{"since": "1d", "status": "2xx", "limit": 5}); len(l) != 1 || l[0].Path != "/a" {
		t.Fatalf("filtered logs: %+v", l)
	}
	usage := func(args map[string]any) []domain.RouteUsage {
		t.Helper()
		res, err := m.Act(ctx, "a", "domain", "", "usage", args, Opts{})
		if err != nil {
			t.Fatal(err)
		}
		return res.([]domain.RouteUsage)
	}
	if u := usage(nil); len(u) != 1 || u[0].Requests != 1 {
		t.Fatalf("usage over a day: %+v", u)
	}
	if u := usage(map[string]any{"since": "7d"}); len(u) != 2 || u[0].Route != long || u[1].Requests != 2 || u[1].Errors != 1 {
		t.Fatalf("usage over a week: %+v", u)
	}
	for _, bad := range []string{"soon", "-1h", "0d", "xd"} {
		for _, action := range []string{"logs", "usage"} {
			if _, err := m.Act(ctx, "a", "domain", "shop.example.com", action, map[string]any{"since": bad}, Opts{}); err == nil {
				t.Errorf("%s since %q accepted", action, bad)
			}
		}
	}
	if _, err := m.Delete(ctx, "a", "domain", "shop.example.com", Opts{}); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.RouteAccess(ctx, "a", domain.RouteAccessQuery{}); len(list) != 1 {
		t.Fatalf("a deleted domain's log: %+v", list)
	}
}

// A domain leads somewhere or sends its visitors to another one: writing one
// takes the place of the other, in a change and in a file, and the difference
// says so.
func TestARedirectTakesThePlaceOfTo(t *testing.T) {
	m, _ := domainSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "a", newDomain("example.com", "shop"), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "a", newDomain("www.example.com", map[string]any{"/": "shop", "/menu": "shop"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	spec := func() string {
		o, err := m.Get(ctx, "a", "domain", "www.example.com")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(o.Spec)
		return string(b)
	}
	sends := objOf("domain", "www.example.com", map[string]any{"redirect": "example.com"})
	out, err := m.Diff(ctx, "a", []resource.Object{sends})
	if err != nil || len(out) != 1 || len(out[0].Changes) != 2 {
		t.Fatalf("the difference: %+v %v", out, err)
	}
	if _, err := m.Apply(ctx, "a", []resource.Object{sends}, Opts{}); err != nil || spec() != `{"redirect":"example.com"}` {
		t.Fatalf("a file that says redirect: %s %v", spec(), err)
	}
	if out, err := m.Diff(ctx, "a", []resource.Object{sends}); err != nil || out[0].Action != "unchanged" {
		t.Errorf("the same file again: %+v %v", out, err)
	}
	if _, err := m.Edit(ctx, "a", "domain", "www.example.com", objOf("domain", "www.example.com", map[string]any{"to": "shop"}), Opts{}); err != nil || spec() != `{"to":"app/shop"}` {
		t.Errorf("back to an app: %s %v", spec(), err)
	}
	both := map[string]any{"to": "shop", "redirect": "example.com"}
	if _, err := m.Edit(ctx, "a", "domain", "www.example.com", objOf("domain", "www.example.com", both), Opts{}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("both at once: %v", err)
	}
	// Emptied, or said to be empty, it is a domain kept for later.
	if _, err := m.Edit(ctx, "a", "domain", "www.example.com", objOf("domain", "www.example.com", map[string]any{"to": nil, "redirect": ""}), Opts{}); err != nil || spec() != `{}` {
		t.Errorf("neither: %s %v", spec(), err)
	}
}
