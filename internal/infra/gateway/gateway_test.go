package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

// services stands for whoever keeps the services running: the gateway is
// tested with no container and nothing of how one runs.
type services map[string]int // name -> copies that answer

func (s services) ServicePort(_ context.Context, _, name string, port int) (int, error) {
	if _, ok := s[name]; !ok {
		return 0, domain.Invalid("to", "there is no service "+name)
	}
	if port == 0 {
		port = 80
	}
	return port, nil
}

func (s services) Answering(_ context.Context, _, name string) (int, bool) {
	n, ok := s[name]
	return n, ok
}

func (s services) ServiceKind(_ context.Context, _, name string) string {
	if _, ok := s[name]; ok {
		return "container"
	}
	return ""
}

func (s services) Published(context.Context, string) ([]domain.Route, error) {
	return []domain.Route{{WorkspaceID: "ws", Name: "container/db", Protocol: domain.ProtocolTCP, ListenPort: 20001, Service: "db", Port: 5432}}, nil
}

func setup(t *testing.T, svcs Services) (*Desk, *store.Store) {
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
	rt := routing.New(nil, routing.NoServices{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rt.SetTLS(routing.TLSOptions{UIHost: "panel.example.net"})
	return New(st, Config{Store: st, Router: rt, Services: svcs, App: st.App,
		TCPPorts: routing.TCPPorts{Min: 20000, Max: 20010}}), st
}

func leads(name string, to any) resource.Object {
	spec := map[string]any{}
	if to != nil {
		spec["to"] = to
	}
	return resource.Object{Kind: "domain", Name: name, Spec: spec}
}

func TestDomainSaysWhetherItsContainerAnswers(t *testing.T) {
	svcs := services{"web": 2, "worker": 0}
	g, _ := setup(t, svcs)
	ctx, k := context.Background(), g.Domains()
	save := func(name string, to any) error { return k.Save(ctx, "ws", leads(name, to), nil, desk.Opts{}) }
	state := func(name string) string {
		o, err := k.Get(ctx, "ws", name)
		if err != nil {
			t.Fatal(err)
		}
		return o.Status.State + " " + o.Status.Reason
	}
	for name, to := range map[string]any{"web.example.com": "web", "worker.example.com": "worker", "later.example.com": nil,
		"both.example.com": map[string]any{"/": "web", "/jobs/": "worker"}} {
		if err := save(name, to); err != nil {
			t.Fatal(err)
		}
	}
	if err := save("none.example.com", "missing"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a domain to a container that is not there: %v", err)
	}
	for name, want := range map[string]string{
		"web.example.com":    resource.StateReady + " ",
		"worker.example.com": resource.StateProgressing + " NoReadyCopies",
		"later.example.com":  resource.StateIdle + " LeadsNowhere",
		"both.example.com":   resource.StateProgressing + " NoReadyCopies",
	} {
		if got := state(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	delete(svcs, "web")
	if got := state("web.example.com"); got != resource.StateFailed+" TargetGone" {
		t.Errorf("the container is gone: %q", got)
	}
	if names, err := g.LeadingTo(ctx, "ws", "container", "web"); err != nil || strings.Join(names, ",") != "both.example.com,web.example.com" {
		t.Errorf("leading to web: %v %v", names, err)
	}
	paths := func(ctx context.Context, ws, name string) string {
		list, ok, err := g.Paths(ctx, ws, name)
		return fmt.Sprint(list, ok, err)
	}
	for name, want := range map[string]string{"both.example.com": "[/ /jobs] true <nil>", "later.example.com": "[] true <nil>", "nope.example.com": "[] false <nil>"} {
		if got := paths(ctx, "ws", name); got != want {
			t.Errorf("the paths of %s: %s, want %s", name, got, want)
		}
	}
	if got := paths(ctx, "other", "web.example.com"); got != "[] false <nil>" {
		t.Errorf("another workspace has it: %s", got)
	}
	// What the file being applied says of a domain comes before what is stored.
	file := desk.WithComing(ctx, []resource.Object{leads("both.example.com", "web"), leads("new.example.com", map[string]any{"/": "web", "/a": "web"}),
		{Kind: "domain", Name: "web.example.com", Spec: map[string]any{"tls": "off"}}, leads("bad.example.com", 7)})
	for name, want := range map[string]string{"both.example.com": "[/] true <nil>", "new.example.com": "[/ /a] true <nil>", "web.example.com": "[/] true <nil>"} {
		if got := paths(file, "ws", name); got != want {
			t.Errorf("the paths of %s in a file: %s, want %s", name, got, want)
		}
	}
	if got := paths(file, "ws", "bad.example.com"); !strings.Contains(got, "domain bad.example.com: ") {
		t.Errorf("a domain the file writes wrong: %s", got)
	}
	// What the router reads: each path of each domain, and published ports.
	list, err := g.Routes(ctx, "")
	var names []string
	for _, r := range list {
		names = append(names, r.Name)
	}
	if err != nil || strings.Join(names, " ") != "both.example.com both.example.com/jobs web.example.com worker.example.com container/db" {
		t.Errorf("routes: %v %v", names, err)
	}
}

func TestPortsFree(t *testing.T) {
	g, _ := setup(t, services{"db": 1})
	ctx := context.Background()
	for _, c := range []struct {
		ws, name string
		port     int
		ok       bool
	}{{"ws", "db", 20001, true}, {"ws", "db2", 20001, false}, {"other", "db", 20001, false}, {"ws", "db2", 20002, true}, {"ws", "db2", 1, false}} {
		err := g.PortsFree(ctx, c.ws, c.name, []domain.PublishedPort{{Server: c.port, Port: 5432}})
		if (err == nil) != c.ok {
			t.Errorf("%s/%s on %d: %v", c.ws, c.name, c.port, err)
		}
	}
	g.router = nil
	if open, _, _ := g.PortState(20001); open {
		t.Error("open with no router")
	}
}

// With no containers on the server a domain can only be kept, or lead to an
// app; a closed store is said by every question.
func TestWithoutServices(t *testing.T) {
	g, st := setup(t, nil)
	ctx, k := context.Background(), g.Domains()
	if err := k.Save(ctx, "ws", leads("a.example.com", "web"), nil, desk.Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "runs no containers") {
		t.Fatalf("a domain to a container: %v", err)
	}
	if err := k.Save(ctx, "ws", leads("a.example.com", nil), nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if list, err := g.Routes(ctx, "ws"); err != nil || len(list) != 0 {
		t.Fatalf("routes: %v %v", list, err)
	}
	st.Close()
	_, errRoutes := g.Routes(ctx, "ws")
	_, errAll := g.Routes(ctx, "")
	_, errRules := g.Rules(ctx)
	_, errLead := g.LeadingTo(ctx, "ws", "container", "web")
	_, _, errEvery := g.Everywhere(ctx)
	_, errPanel := g.PanelDomain(ctx)
	_, errList := k.List(ctx, "ws")
	_, errCheck := g.CheckDomain(ctx, "ws", "a.example.com", "")
	_, errUsage := k.(desk.Actor).Act(ctx, "ws", &resource.Object{}, "usage", nil, desk.Opts{})
	for name, err := range map[string]error{"routes": errRoutes, "all routes": errAll, "rules": errRules, "leading to": errLead, "everywhere": errEvery,
		"panel": errPanel, "list": errList, "check": errCheck, "usage": errUsage, "seed": g.SeedPanel(ctx, "panel.example.org"),
		"save": k.Save(ctx, "ws", leads("b.example.com", nil), nil, desk.Opts{}), "remove": k.Remove(ctx, "ws", leads("a.example.com", nil), desk.Opts{})} {
		if err == nil {
			t.Errorf("%s on a closed store", name)
		}
	}
}

// The panel's domain is made once, from the configuration, and never takes
// a workspace's.
func TestSeedPanel(t *testing.T) {
	g, st := setup(t, nil)
	ctx := context.Background()
	if err := st.EnsureSystemWorkspace(ctx); err != nil {
		t.Fatal(err)
	}
	if err := g.Domains().Save(ctx, "ws", leads("site.example.org", nil), nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := g.SeedPanel(ctx, "site.example.org"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a workspace's domain: %v", err)
	}
	if h, err := g.PanelDomain(ctx); err != nil || h != "" {
		t.Fatalf("none yet: %q %v", h, err)
	}
	if err := g.SeedPanel(ctx, "Panel.example.net"); err != nil {
		t.Fatal(err)
	}
	if h, err := g.PanelDomain(ctx); err != nil || h != "panel.example.net" {
		t.Fatalf("the panel's: %q %v", h, err)
	}
	// A record nobody can read closes no other.
	if _, err := g.records.Save(ctx, "ws", resource.Object{Kind: "domain", Name: "bad.example.org"}, json.RawMessage(`{"to":{"app/x":1,"container/y":1}}`), nil, "", desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	list, err := g.Routes(ctx, "")
	if err != nil || len(list) != 1 || !list[0].Panel {
		t.Fatalf("routes: %+v %v", list, err)
	}
	if o, _ := g.Domains().Get(ctx, "ws", "bad.example.org"); o.Status.Reason != "BadDomain" {
		t.Fatalf("its status: %+v", o.Status)
	}
}
