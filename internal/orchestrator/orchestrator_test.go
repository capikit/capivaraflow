package orchestrator

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// setup starts an orchestrator over the built-in engine and a SQLite store,
// after what before does to it.
func setup(t *testing.T, before ...func(*Orchestrator)) (*Orchestrator, *container.Native, *store.Store) {
	t.Helper()
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	o.every = 200 * time.Millisecond
	for _, f := range before {
		f(o)
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.Start(ctx)
	// Wait for the loop to end: tests put package settings (MinReady…) back
	// after this, and the loop must not be reading them any more.
	t.Cleanup(func() { cancel(); <-o.Stopped() })
	return o, eng, st
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func get(port int) string {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
	if err != nil {
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	line, _ := bufio.NewReader(c).ReadString('\n')
	return line
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestServiceLifecycle(t *testing.T) {
	o, eng, _ := setup(t)
	ctx := context.Background()
	port := freePort(t)
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 2,
		Ports: []domain.ServicePort{{Port: port, Target: 8080}}}
	applied, changed, err := o.Apply(ctx, svc)
	if err != nil || !changed {
		t.Fatalf("apply: %v %v", changed, err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	st, err := o.WaitReady(wctx, applied)
	cancel()
	if err != nil || st.Ready != 2 {
		t.Fatalf("ready: %+v %v", st, err)
	}
	waitFor(t, "the service port to answer", func() bool { return get(port) == "hello from web\n" })

	if _, changed, _ := o.Apply(ctx, svc); changed {
		t.Fatal("applying the same service twice should change nothing")
	}

	// A replica that dies is restarted.
	victim := st.Replicas[0].ID
	if err := eng.Stop(ctx, victim, 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the replica to restart", func() bool {
		s := o.Status(applied)
		return s.Restarts >= 1 && s.Ready == 2
	})

	// A spec change replaces every replica and keeps serving.
	svc.Env = map[string]string{"MODE": "b"}
	applied, changed, _ = o.Apply(ctx, svc)
	if !changed {
		t.Fatal("env change not detected")
	}
	waitFor(t, "the rolling update", func() bool {
		s := o.Status(applied)
		if s.Ready != 2 || len(s.Replicas) != 2 {
			return false
		}
		for _, r := range s.Replicas {
			if !r.Current || r.ID == victim {
				return false
			}
		}
		return true
	})
	if got := get(port); got != "hello from web\n" {
		t.Fatalf("after update: %q", got)
	}

	// Scale down, then delete.
	svc.Replicas = 1
	applied, _, _ = o.Apply(ctx, svc)
	waitFor(t, "scale down", func() bool { s := o.Status(applied); return len(s.Replicas) == 1 && s.Ready == 1 })
	if ok, err := o.Remove(ctx, "ws", "web"); !ok || err != nil {
		t.Fatalf("remove: %v %v", ok, err)
	}
	waitFor(t, "containers to go", func() bool {
		list, _ := eng.List(ctx, map[string]string{LabelService: applied.ID}, true)
		return len(list) == 0
	})
	waitFor(t, "the port to close", func() bool { return get(port) == "" })
}

// A new version takes over before the old one is told to stop: whoever comes
// from then on reaches the new one, and what goes on with the old one gets to
// end, though not for ever.
func TestNewVersionTakesOver(t *testing.T) {
	MinReady, drainWait = 500*time.Millisecond, 3*time.Second
	t.Cleanup(func() { MinReady, drainWait = 5*time.Second, 5*time.Second })
	told := make(chan string, 16)
	o, eng, _ := setup(t, func(o *Orchestrator) { o.UseLeaving(func(ws string) { told <- ws }) })
	ctx := context.Background()
	version := func(name string) domain.Service {
		t.Helper()
		applied, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 1,
			Ports: []domain.ServicePort{{Target: 8080}}, Env: map[string]string{"HOSTNAME": name}})
		if err != nil {
			t.Fatal(err)
		}
		return applied
	}
	reach := func() (net.Conn, string) {
		c, err := o.DialService(ctx, "ws", "web", 8080)
		if err != nil {
			return nil, err.Error()
		}
		line, _ := bufio.NewReader(c).ReadString('\n')
		return c, strings.TrimPrefix(strings.TrimSpace(line), "hello from ")
	}
	copyOf := func(svc domain.Service) string {
		t.Helper()
		waitFor(t, "the version to be the only one", func() bool {
			s := o.Status(svc)
			return s.Ready == 1 && len(s.Replicas) == 1 && s.Replicas[0].Current
		})
		return o.Status(svc).Replicas[0].ID
	}
	old := copyOf(version("one"))
	held, who := reach()
	if held == nil || who != "one" {
		t.Fatalf("reached %q", who)
	}
	svc := version("two")
	for until := time.Now().Add(15 * time.Second); who != "two"; {
		c, now := reach()
		if c == nil || time.Now().After(until) {
			t.Fatalf("while it is replaced: %q", now)
		}
		c.Close()
		who = now
	}
	for range 20 {
		c, now := reach()
		if now != "two" {
			t.Fatalf("once the new one answers: %q", now)
		}
		c.Close()
	}
	if info, err := eng.Inspect(ctx, old); err != nil || !info.Running() {
		t.Fatalf("the old one was stopped with a connection open: %+v %v", info, err)
	}
	if ws := <-told; ws != "ws" {
		t.Errorf("told of %q", ws)
	}
	held.Close()
	old = copyOf(svc)

	// One that never ends does not keep the old version.
	if held, who = reach(); who != "two" {
		t.Fatalf("reached %q", who)
	}
	defer held.Close()
	if now := copyOf(version("three")); now == old {
		t.Error("still the old version")
	}
	if err := o.RemoveReplica(ctx, "ws", "web", o.Status(svc).Replicas[0].Name); err != nil {
		t.Error(err)
	}
}

func TestServiceValidation(t *testing.T) {
	for _, s := range []domain.Service{
		{Name: "Bad_Name", Image: "x"},
		{Name: "ok"},
		{Name: "ok", Image: "x", Network: "host", Replicas: 2, Ports: []domain.ServicePort{{Port: 80, Target: 8080}}},
		{Name: "ok", Image: "x", Ports: []domain.ServicePort{{Port: 80, Target: 1}, {Port: 80, Target: 2}}},
	} {
		if err := s.Normalize(); err == nil {
			t.Errorf("%+v should be invalid", s)
		}
	}
}

// A replica that keeps crashing is never reported ready, even though it is
// "running" for a moment after each restart.
func TestCrashLoopIsNotReady(t *testing.T) {
	MinReady = time.Second
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, _, _ := setup(t)
	ctx := context.Background()
	applied, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "crash", Image: "test/app:1", Replicas: 1,
		Command: []string{"/bin/app", "exit"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if s := o.Status(applied); s.Ready > 0 {
			t.Fatalf("a crashing service was reported ready: %+v", s)
		}
		time.Sleep(50 * time.Millisecond)
	}
	s := o.Status(applied)
	if s.Restarts == 0 || s.LastError == "" {
		t.Fatalf("expected restarts and an error, got %+v", s)
	}
}

// New replicas are found by the names UseAliases gives, besides their own.
func TestSpecAliases(t *testing.T) {
	o := New(nil, nil, nil)
	svc := domain.Service{Name: "web-v1", Image: "x", WorkspaceID: "ws"}
	if s := o.spec(svc, "h"); len(s.Aliases) != 1 || s.Aliases[0] != "web-v1" {
		t.Fatalf("aliases: %v", s.Aliases)
	}
	o.UseAliases(func(s domain.Service) []string { return []string{"web", s.Name} })
	if s := o.spec(svc, "h"); strings.Join(s.Aliases, ",") != "web-v1,web" {
		t.Fatalf("aliases: %v", s.Aliases)
	}
}
