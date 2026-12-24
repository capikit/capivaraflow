package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func (s services) DialService(_ context.Context, _, name string, _ int) (net.Conn, error) {
	if s[name] == 0 {
		return nil, errors.New("nobody answers")
	}
	a, b := net.Pipe()
	b.Close()
	return a, nil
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
	rt := routing.New(st, routing.NoServices{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rt.SetTLS(routing.TLSOptions{UIHost: "panel.example.net"})
	return New(st, Config{Store: st, Router: rt, Services: svcs, App: st.App, WakeTimeout: time.Second,
		TCPPorts: routing.TCPPorts{Min: 20000, Max: 20010}}), st
}

func routeTo(name string, spec map[string]any) resource.Object {
	return resource.Object{Kind: "route", Name: name, Spec: spec}
}

func TestRouteSaysWhetherItsServiceAnswers(t *testing.T) {
	svcs := services{"web": 2, "worker": 0}
	g, _ := setup(t, svcs)
	ctx, k := context.Background(), g.Routes()
	save := func(name, service string) error {
		return k.Save(ctx, "ws", routeTo(name, map[string]any{"host": name + ".example.com", "to": map[string]any{"service": service}}), nil, desk.Opts{})
	}
	state := func(name string) string {
		o, err := k.Get(ctx, "ws", name)
		if err != nil {
			t.Fatal(err)
		}
		return o.Status.State + " " + o.Status.Reason
	}
	for _, s := range []string{"web", "worker"} {
		if err := save(s, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := save("none", "missing"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a route to a service that is not there: %v", err)
	}
	if got := state("web"); got != resource.StateReady+" " {
		t.Errorf("two copies answer: %q", got)
	}
	if got := state("worker"); got != resource.StateProgressing+" NoReadyCopies" {
		t.Errorf("no copy answers: %q", got)
	}
	delete(svcs, "web")
	if got := state("web"); got != resource.StateFailed+" NoService" {
		t.Errorf("the service is gone: %q", got)
	}
	if names, err := g.RoutesTo(ctx, "ws", "web"); err != nil || strings.Join(names, ",") != "web" {
		t.Errorf("routes to web: %v %v", names, err)
	}
	if !g.HasRoute(ctx, "ws", "web") || g.HasRoute(ctx, "ws", "nope") || g.HasRoute(ctx, "other", "web") {
		t.Error("HasRoute")
	}
}

func TestTCPRoute(t *testing.T) {
	svcs := services{"db": 1}
	g, _ := setup(t, svcs)
	ctx, k := context.Background(), g.Routes()
	save := func(name string, port int) error {
		return k.Save(ctx, "ws", routeTo(name, map[string]any{"protocol": "tcp", "listenPort": port, "to": map[string]any{"service": "db"}}), nil, desk.Opts{})
	}
	if err := save("out", 1); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a port this server does not give: %v", err)
	}
	if err := save("db", 20001); err != nil {
		t.Fatal(err)
	}
	if err := save("db2", 20001); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a port already taken: %v", err)
	}
	if c, err := g.CheckRoute(ctx, "ws", "db", ""); err != nil || c.Status != 200 {
		t.Errorf("check: %+v %v", c, err)
	}
	svcs["db"] = 0
	if c, err := g.CheckRoute(ctx, "ws", "db", ""); err != nil || c.Status != 502 {
		t.Errorf("check with nobody answering: %+v %v", c, err)
	}
}

// With no containers on the server a route to a service is refused, and
// domains still work.
func TestWithoutServices(t *testing.T) {
	g, st := setup(t, nil)
	ctx := context.Background()
	err := g.Routes().Save(ctx, "ws", routeTo("web", map[string]any{"host": "a.example.com", "to": map[string]any{"service": "web"}}), nil, desk.Opts{})
	if !errors.Is(err, desk.ErrUnavailable) {
		t.Fatalf("a route to a service: %v", err)
	}
	if err := g.Domains().Save(ctx, "ws", resource.Object{Kind: "domain", Name: "example.com"}, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if v := Views(nil, []domain.Route{{Name: "x"}}); len(v) != 1 || v[0].TLSStatus != nil {
		t.Errorf("views without a router: %+v", v)
	}
	if got := g.claimFor("github.io"); got != "github.io" {
		t.Errorf("claim for a public suffix: %q", got)
	}

	// A closed store: every way to a claim says so.
	st.Close()
	rt := domain.Route{WorkspaceID: "ws", Name: "z", Host: "z.example.net", App: "shop"}
	for name, err := range map[string]error{
		"claim":       g.checkClaim(ctx, "ws", "example.net"),
		"routeDomain": g.routeDomain(ctx, rt, true),
		"routeFree":   g.routeFree(ctx, rt),
	} {
		if err == nil {
			t.Errorf("%s on a closed store", name)
		}
	}
	if _, err := g.RoutesTo(ctx, "ws", "web"); err == nil {
		t.Error("RoutesTo on a closed store")
	}
}
