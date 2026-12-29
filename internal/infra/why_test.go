package infra

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/firewall"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/oci"
)

// walk is the path as one line: domain=ok firewall=ok copies=off.
func walk(w Why) string {
	var out []string
	for _, s := range w.Path {
		out = append(out, s.What+"="+s.State)
	}
	return strings.Join(out, " ")
}

func command(w Why) string {
	if w.Solve == nil {
		return ""
	}
	return w.Solve.Command
}

func whyManager(t *testing.T) (*Manager, func(o resource.Object)) {
	t.Helper()
	m := managedManager(t)
	m.LookupHost = func(_ context.Context, host string) ([]string, error) {
		if strings.Contains(host, "unknown") {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return []string{"192.0.2.1"}, nil
	}
	return m, func(o resource.Object) {
		t.Helper()
		if _, err := m.Create(AllowSecrets(context.Background()), "ws", o, Opts{}); err != nil {
			t.Fatalf("%s/%s: %v", o.Kind, o.Name, err)
		}
	}
}

// The path is followed from the domain to what answers, and where it
// breaks there is a cause and a command.
func TestWhyFollowsThePath(t *testing.T) {
	m, make := whyManager(t)
	m.Firewall = firewall.NewGuard(&firewall.Keeper{Dir: t.TempDir()})
	ctx := context.Background()
	make(objOf("container", "off", map[string]any{"image": "nginx:1", "port": 80, "stopped": true}))
	make(objOf("container", "gone", map[string]any{"image": "nginx:1", "port": 80}))
	make(objOf("addresses", "nobody", map[string]any{"hostnames": []any{"unknown.example.com"}}))
	make(objOf("domain", "off.example.com", map[string]any{"to": "off"}))
	make(objOf("domain", "unknown.example.com", map[string]any{"to": "off", "deny": []any{"192.0.2.9"}}))
	make(objOf("domain", "gone.example.com", map[string]any{"to": "gone"}))
	make(objOf("domain", "later.example.com", nil))
	make(objOf("domain", "shut.example.com", map[string]any{"to": "off", "allow": []any{"nobody"}}))
	make(objOf("domain", "www.example.com", map[string]any{"redirect": "off.example.com"}))
	if out, err := m.Delete(ctx, "ws", "container", "gone", Opts{DryRun: true}); err != nil || !strings.Contains(out.Message, "gone.example.com leads to it") {
		t.Errorf("deleting what a domain leads to: %q %v", out.Message, err)
	}
	if _, err := m.Delete(ctx, "ws", "container", "gone", Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ kind, name, path, cause, solve string }{
		{"domain", "off.example.com", "domain=ok firewall=ok copies=off", "somebody turned the container off off", "capi container start off"},
		{"domain", "unknown.example.com", "domain=note firewall=ok copies=off", "somebody turned the container off off", "capi container start off"},
		{"domain", "gone.example.com", "domain=ok firewall=ok copies=failed", "gone was deleted", "capi domain edit gone.example.com --to CONTAINER"},
		{"domain", "later.example.com", "domain=off", "nobody said where the domain leads", "capi domain edit later.example.com --to CONTAINER"},
		{"domain", "shut.example.com", "domain=ok firewall=failed copies=off", "the list nobody has no address", "capi infra addresses edit nobody --cidrs 192.0.2.10"},
		{"container", "off", "domain=ok firewall=ok domain=ok firewall=failed domain=note firewall=ok copies=off", "the list nobody has no address", "capi infra addresses edit nobody --cidrs 192.0.2.10"},
	} {
		w, err := m.Why(ctx, "ws", c.kind, c.name)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		cause := ""
		if w.Cause != nil {
			cause = w.Cause.Text
		}
		if w.Works || walk(w) != c.path || cause != c.cause || command(w) != c.solve {
			t.Errorf("%s: works %v\n  %s\n  %s\n  %s", c.name, w.Works, walk(w), cause, command(w))
		}
	}
	if _, err := m.Why(ctx, "ws", "volume", "x"); err == nil {
		t.Error("a volume has no path")
	}
	// One that sends its visitors on is well where they go; what is there is
	// that domain's own path. A circle is what others made of it.
	www, err := m.Get(ctx, "ws", "domain", "www.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if w, err := m.Why(ctx, "ws", "domain", "www.example.com"); err != nil || !w.Works || walk(w) != "domain=ok firewall=ok redirect=ok" || w.Path[2].Text != "visitors go to off.example.com" {
		t.Errorf("a domain that redirects: %+v %v", w, err)
	}
	www.Status.Reason = "Circles"
	w := Why{Works: true}
	if m.whyDomain(ctx, "ws", www, &w); w.Works || walk(w) != "domain=ok firewall=ok redirect=failed" || w.Cause == nil || command(w) != "capi domain edit www.example.com --redirect DOMAIN" {
		t.Errorf("one that goes round: %+v", w)
	}
}

// A domain's HTTPS is on the path with what is known of its certificate;
// only an error breaks it.
func TestWhyTellsOfHTTPS(t *testing.T) {
	m, _ := whyManager(t)
	until := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		cert        domain.CertStatus
		state, says string
	}{
		{domain.CertStatus{State: "issued", NotAfter: &until}, stopOK, "2030-01-02"},
		{domain.CertStatus{State: "manual"}, stopOK, ""},
		{domain.CertStatus{State: "pending"}, stopNote, ""},
		{domain.CertStatus{State: "off"}, stopNote, ""},
		{domain.CertStatus{State: "disabled"}, stopNote, ""},
		{domain.CertStatus{State: "error", Error: "no answer from the authority"}, stopFailed, "no answer from the authority"},
	} {
		w := Why{}
		cert := c.cert
		m.wayIn(context.Background(), "ws", resource.Object{Kind: "domain", Name: "shop.example.com", Status: &resource.Status{Details: map[string]any{"tls": &cert}}}, nil, &w)
		if len(w.Path) != 3 || w.Path[1].What != "https" || w.Path[1].State != c.state || !strings.Contains(w.Path[1].Text, c.says) {
			t.Errorf("%s: %+v", cert.State, w.Path)
		}
		if (w.Reason != nil) != (cert.State == "error") {
			t.Errorf("%s: reason %+v", cert.State, w.Reason)
		}
	}
}

// A domain may lead to the panel, an app or a service of one's own too.
func TestWhyOfOtherTargets(t *testing.T) {
	m, make := whyManager(t)
	ctx := context.Background()
	make(objOf("service", "blue", map[string]any{"match": map[string]any{"color": "blue"}, "ports": []any{80}}))
	if _, err := m.Store.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		target resource.Target
		path   string
		cause  bool
	}{
		{resource.Target{Kind: resource.TargetPanel}, "panel=ok", false},
		{resource.Target{Kind: "app", Name: "shop"}, "app=ok", false},
		{resource.Target{Kind: "app", Name: "ghost"}, "app=failed", true},
		{resource.Target{Name: "blue"}, "copies=failed", false},
		{resource.Target{Name: "ghost"}, "copies=failed", true},
	} {
		w := Why{}
		m.target(ctx, "ws", "shop.example.com", c.target, &w)
		if walk(w) != c.path || (w.Cause != nil) != c.cause {
			t.Errorf("%+v: %s, cause %+v", c.target, walk(w), w.Cause)
		}
	}
}

// One that only began to start is not said to have failed.
func TestWhyOfOneThatIsStarting(t *testing.T) {
	m, make := whyManager(t)
	make(objOf("container", "site", map[string]any{"image": "nginx:1", "port": 80}))
	w, err := m.Why(context.Background(), "ws", "container", "site")
	if err != nil || w.Works || walk(w) != "domain=note copies=starting" || w.Reason == nil || w.Reason.Code != "reason.starting" {
		t.Errorf("%s: %+v %v", walk(w), w.Reason, err)
	}
}

// A cause is named when the state shows it, and only then.
func TestWhyNamesWhatItSees(t *testing.T) {
	m, make := whyManager(t)
	ctx := context.Background()
	make(objOf("container", "db", map[string]any{"image": "postgres:17", "port": 5432, "stopped": true}))
	spec := resource.ContainerSpec{Container: resource.Container{Image: "example.com/site:9", MemoryMB: 256}, Port: resource.Ports{{Port: 8080}}}
	using := spec
	using.Env = map[string]resource.EnvVar{"DB": {Value: "postgres://app@db:5432/shop"}}
	with := spec
	with.With = map[string]string{"database": "ghost"}
	bare := spec
	bare.MemoryMB = 0
	built, byHand := spec, spec
	built.Image, byHand.Image = "local/shop", "local/other:1"
	if _, err := m.Store.SaveImageBuild(ctx, domain.ImageBuild{WorkspaceID: "ws", Name: "shop", Dockerfile: "FROM nginx:1"}); err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		spec                 resource.ContainerSpec
		problem              string
		port                 int
		listens              []int
		lines                []string
		reason, cause, solve string
	}{
		"volume": {spec, "the volume is full: site-data holds 12 MB of 10 MB; delete files or give it more room (sizeMb)", 0, nil, nil,
			"", "the volume site-data is full: 12 MB of 10 MB", "capi volume edit site-data --size-mb 20"},
		"memory": {spec, "copy site-1 ran out of memory (exit code 137) and was restarted", 0, nil, nil,
			"the program ended (exit code 137) and wrote nothing", "it needed more memory than its limit (256 MB)", "capi container edit site --memory-mb 512"},
		"memory of the server": {bare, "copy site-1 ran out of memory (exit code 137) and was restarted", 0, nil, nil,
			"", "it needed more memory than this server gives", "capi container edit site --memory-mb MB"},
		"no image": {spec, "image example.com/site:9 not found", 0, nil, nil,
			"image example.com/site:9 not found", "there is no image example.com/site:9 in its registry", "capi container edit site --image IMAGE:VERSION"},
		"an image built here, gone": {built, "image local/shop:latest " + oci.ErrNotBuilt.Error(), 0, nil, nil,
			"image local/shop:latest is built on the server, not pulled, and this server does not have it",
			"the image local/shop was never built on this server, or was removed from it", "capi infra build run shop"},
		"one built by other means": {byHand, "image local/other:1 " + oci.ErrNotBuilt.Error(), 0, nil, nil,
			"", "the image local/other:1 was never built on this server", "capi container edit site --image IMAGE:VERSION"},
		"private image": {spec, "image example.com/site:9: registry example.com: 401 Unauthorized: the registry refused access", 0, nil, nil,
			"", "the registry refused the image", ""},
		"no secret": {spec, `configuration: there is no secret named "key" in this workspace`, 0, nil, nil,
			"", `there is no secret named "key"`, "capi secret create key --data KEY=VALUE"},
		"no key": {spec, `configuration: config "web" has no key "PORT"`, 0, nil, nil,
			"", `config "web" has no key "PORT"`, "capi infra config edit web --data PORT=VALUE"},
		"needs one that is off": {using, "copy site-1 stopped (exit code 1) and was restarted", 0, nil, []string{"starting", "connection refused db:5432"},
			"the program ended (exit code 1): connection refused db:5432", "the container db, which it uses, is turned off", "capi container start db"},
		"needs one that is gone": {with, "copy site-1 stopped (exit code 1) and was restarted", 0, nil, nil,
			"", "the container ghost, which it uses, is gone", ""},
		"unknown": {spec, "copy site-1 stopped (exit code 2) and was restarted", 0, nil, []string{"bad flag"},
			"the program ended (exit code 2): bad flag", "", ""},
		"another port": {spec, "", 8080, []int{3000}, nil,
			"nothing answers on port 8080", "the program listens on port 3000, not on 8080", "capi container edit site --port 3000"},
		"other ports": {spec, "", 8080, []int{3000, 3001}, nil,
			"", "the program listens on ports 3000, 3001, not on 8080", "capi container edit site --port PORT"},
		"an engine that does not tell": {spec, "", 8080, nil, nil, "nothing answers on port 8080", "", ""},
		"no port at all":               {spec, "", 8080, []int{}, nil, "", "the program listens on no port", ""},
	} {
		o := resource.Object{Kind: "container", Name: "site", Status: &resource.Status{State: resource.StateFailed}}
		st := domain.ServiceStatus{Desired: 1, LastError: c.problem}
		if r := reason(o, st, c.port, c.lines); c.reason != "" && r.Text != c.reason {
			t.Errorf("%s: reason %q", what, r.Text)
		}
		cause, solve := m.cause(ctx, "ws", o, c.spec, st, c.port, c.listens, map[string]bool{"site": true})
		said, cmd := "", ""
		if cause != nil {
			said = cause.Text
		}
		if solve != nil {
			cmd = solve.Command
		}
		if !strings.Contains(said, c.cause) || (c.cause == "") != (said == "") || cmd != c.solve {
			t.Errorf("%s: cause %q, solved by %q", what, said, cmd)
		}
	}
}

// The line that says why is rarely the very last one.
func TestTellingLine(t *testing.T) {
	for want, lines := range map[string][]string{
		"error: no such table: orders":   {"starting", "error: no such table: orders", "    at main.ts:7:7", "Runtime v1.5.0"},
		"TypeError: x is not a function": {"  TypeError: x is not a function", "    at run (app.js:1:7)"},
		"bye":                            {"starting", " bye "},
	} {
		if got := telling(lines); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestHostInAVariable(t *testing.T) {
	for v, want := range map[string]string{"db": "db", "db:5432": "db", "http://api:8080/x": "api", "postgres://u:p@db/shop?x=1": "db",
		"Hello world": "", "": "", "/var/lib": "", "example.com": "", "--flag": ""} {
		if got := hostIn(v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}

// With containers running: what the program listens on is read, and one
// that uses a broken container gets the cause of that one.
func TestWhyOfRunningContainers(t *testing.T) {
	m := workloadManager(t)
	ctx, ws := context.Background(), "ws"
	mk := func(name string, spec map[string]any) {
		t.Helper()
		if _, err := m.Create(ctx, ws, objOf("container", name, serveSpec(spec)), Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	mk("good", nil)
	mk("wrong", map[string]any{"port": 9999})
	waitState(t, m, ws, "container", "good", resource.StateReady)
	var w Why
	waitFor(t, "the program to listen", 20*time.Second, func() bool {
		w, _ = m.Why(ctx, ws, "container", "good")
		return w.Works
	})
	if walk(w) != "domain=note copies=ok" {
		t.Errorf("good: %s", walk(w))
	}
	waitFor(t, "the port to be told", 20*time.Second, func() bool {
		w, _ = m.Why(ctx, ws, "container", "wrong")
		return !w.Works && command(w) == "capi container edit wrong --port 8080"
	})
	mk("lost", map[string]any{"image": "example.invalid/none:1"})
	mk("uses", map[string]any{"command": []any{"/bin/app", "nothing"}, "env": map[string]any{"API": "http://lost:80"}})
	waitState(t, m, ws, "container", "lost", resource.StateFailed)
	waitState(t, m, ws, "container", "uses", resource.StateFailed)
	w, err := m.Why(ctx, ws, "container", "uses")
	if err != nil || w.Cause == nil || w.Cause.Code != "cause.needs.broken" || !strings.Contains(w.Cause.Text, "lost") {
		t.Errorf("uses: %+v %v", w.Cause, err)
	}
}

// The panel says every sentence in the reader's language, with the words
// the server fills in.
func TestSayingsAreTranslated(t *testing.T) {
	raw, err := os.ReadFile("../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	words := regexp.MustCompile(`\{\w+\}`)
	sorted := func(s string) []string { w := words.FindAllString(s, -1); slices.Sort(w); return w }
	for code, text := range Sayings {
		line := regexp.MustCompile(`(?m)^\t"why\.` + regexp.QuoteMeta(code) + `": (\[.*\]),$`).FindSubmatch(raw)
		var said []string
		if line == nil || json.Unmarshal(line[1], &said) != nil || len(said) != 3 || said[0] != text {
			t.Errorf("dict.ts has no why.%s, or its English is not the server's", code)
			continue
		}
		for _, s := range said {
			if !slices.Equal(sorted(s), sorted(text)) {
				t.Errorf("why.%s: %q does not have the words of %q", code, s, text)
			}
		}
	}
}

// silentEngine runs programs nobody answers in, listening on open.
type silentEngine struct {
	container.Engine
	open []int
}

func (silentEngine) Dial(context.Context, string, int) (net.Conn, error) {
	return nil, errors.New("refused")
}
func (silentEngine) List(context.Context, map[string]string, bool) ([]container.Info, error) {
	return nil, nil
}
func (e silentEngine) Listening(context.Context, string) ([]int, error) { return e.open, nil }

// A program that started a moment ago has time to open its port; one that
// had it, failed before or opened another does not work. One that runs again
// after it ended is seen with its port closed too: what ended it is what is
// wrong, not the port.
func TestWhyGivesTimeToOpenThePort(t *testing.T) {
	m, make := whyManager(t)
	make(objOf("container", "db", map[string]any{"image": "mysql:8", "port": 3306}))
	for _, c := range []struct {
		what     string
		ago      time.Duration
		restarts int
		failed   string
		open     []int
		path     string
		reason   string
		cause    string
	}{
		{"just started", time.Second, 0, "", []int{}, "copies=starting", "reason.starting", ""},
		{"started long ago", time.Hour, 0, "", []int{}, "copies=failed", "reason.port", "cause.port.none"},
		{"already fell once", time.Second, 1, "", []int{}, "copies=failed", "reason.port", "cause.port.none"},
		{"on another port", time.Second, 0, "", []int{8080}, "copies=failed", "reason.port", "cause.port.other"},
		{"runs again after it ended", time.Second, 1, "copy db-1 stopped (exit code 2) and was restarted; see the logs", []int{}, "copies=failed", "reason.ended.mute", ""},
		{"long after it ended", time.Hour, 1, "copy db-1 stopped (exit code 2) and was restarted; see the logs", []int{}, "copies=failed", "reason.ended.mute", "cause.port.none"},
	} {
		m.Engine = silentEngine{open: c.open}
		at := time.Now().Add(-c.ago)
		o, err := m.Get(context.Background(), "ws", "container", "db")
		if err != nil {
			t.Fatal(err)
		}
		o.Status = &resource.Status{State: resource.StateReady, Details: domain.ServiceStatus{Desired: 1, Ready: 1, Restarts: c.restarts, LastError: c.failed,
			Replicas: []domain.ServiceReplica{{ID: "a", State: "running", Current: true, Ready: true, StartedAt: &at}}}}
		w := Why{Works: true}
		m.copies(context.Background(), "ws", o, &w, map[string]bool{})
		cause := ""
		if w.Cause != nil {
			cause = w.Cause.Code
		}
		if w.Works || walk(w) != c.path || w.Reason == nil || w.Reason.Code != c.reason || cause != c.cause {
			t.Errorf("%s: %s %+v, cause %q", c.what, walk(w), w.Reason, cause)
		}
	}
}

// Who may come in is said path by path when the paths of a domain are not
// all alike, and only of those that lead to the container asked about.
func TestWhyTellsPathsApart(t *testing.T) {
	m, make := whyManager(t)
	m.Firewall = firewall.NewGuard(&firewall.Keeper{Dir: t.TempDir()})
	ctx := context.Background()
	for _, name := range []string{"shop", "api"} {
		make(objOf("container", name, map[string]any{"image": "nginx:1", "port": 80}))
	}
	make(objOf("addresses", "nobody", map[string]any{"hostnames": []any{"unknown.example.com"}}))
	make(objOf("domain", "shop.example.com", map[string]any{"to": map[string]any{"/": "shop", "/api": "api", "/menu": "shop", "/reports": "shop"}}))
	guard := func(name string, doors ...any) {
		make(objOf("firewall", name, map[string]any{"domains": doors, "allow": []any{"198.51.100.4"}}))
	}
	who := func(kind, name string) (out []string) {
		w, err := m.Why(ctx, "ws", kind, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range w.Path {
			if s.What == "firewall" {
				out = append(out, s.State+" "+s.Text)
			}
		}
		return out
	}
	want := func(kind, name string, lines ...string) {
		t.Helper()
		if got := who(kind, name); !slices.Equal(got, lines) {
			t.Errorf("%s %s:\n  %s\nwant\n  %s", kind, name, strings.Join(got, "\n  "), strings.Join(lines, "\n  "))
		}
	}
	want("domain", "shop.example.com", "ok open to everyone")
	guard("staff", "shop.example.com/reports")
	want("domain", "shop.example.com", "ok /, /api, /menu: open to everyone", "ok /reports: limited by firewall/staff")
	want("container", "shop", "ok /, /menu: open to everyone", "ok /reports: limited by firewall/staff")
	want("container", "api", "ok open to everyone")
	guard("rest", "shop.example.com/") // what no other path answers
	want("domain", "shop.example.com", "ok /: limited by firewall/rest", "ok /api, /menu: open to everyone", "ok /reports: limited by firewall/staff")
	make(objOf("firewall", "shut", map[string]any{"domains": []any{"shop.example.com/api"}, "allow": []any{"nobody"}}))
	want("container", "api", "failed firewall/shut lets nobody in: the list nobody is empty")
	want("domain", "shop.example.com", "ok /: limited by firewall/rest", "failed /api: closed to everyone, because the list nobody of firewall/shut is empty",
		"ok /menu: open to everyone", "ok /reports: limited by firewall/staff")
	guard("all", "shop.example.com")
	want("container", "shop", "ok /: limited by firewall/all, firewall/rest", "ok /menu: limited by firewall/all", "ok /reports: limited by firewall/all, firewall/staff")
}
