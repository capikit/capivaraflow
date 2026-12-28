package agent

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

func TestLineDiff(t *testing.T) {
	got := strings.Join(lineDiff("a: 1\ncopies: 2\nc: 3\n", "a: 1\ncopies: 1\nc: 3\nd: 4\n"), "|")
	want := "  a: 1|- copies: 2|+ copies: 1|  c: 3|+ d: 4"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := lineDiff("", "x: 1\n"); len(got) != 1 || got[0] != "+ x: 1" {
		t.Fatalf("new file: %q", got)
	}
	if got := lineDiff("x: 1\ny: 2\n", ""); strings.Join(got, "|") != "- x: 1|- y: 2" {
		t.Fatalf("removed file: %q", got)
	}
	if got := lineDiff("", ""); len(got) != 0 {
		t.Fatalf("empty: %q", got)
	}
}

// fakeInfra is an Infra that records what it is asked and answers what the
// test sets. Like infra.Manager, a dry run of a change that makes a
// container read the secrets in need is refused unless the context allows
// secrets.
type fakeInfra struct {
	mu       sync.Mutex
	calls    []string
	need     []string
	outcomes []infra.Outcome
	err      error // of the real (not dry) change
	dryErr   error

	lists  map[string][]resource.Object
	errs   map[string]error
	obj    resource.Object
	getErr error

	actOut any
	actErr error

	project  string          // project of the last change's context
	real     context.Context // context of the last real change
	realOpt  infra.Opts
	objs     []resource.Object
	change   resource.Object
	act      string
	actArgs  map[string]any
	actOpt   infra.Opts
	diffCtx  context.Context
	dryCount int
}

func (f *fakeInfra) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeInfra) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeInfra) write(ctx context.Context, verb string, opt infra.Opts) ([]infra.Outcome, error) {
	f.record(fmt.Sprintf("%s dry=%v", verb, opt.DryRun))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.project = desk.ProjectFrom(ctx)
	if opt.DryRun {
		f.dryCount++
		if len(f.need) > 0 && !infra.SecretsAllowed(ctx) {
			return nil, &infra.SecretsNeeded{Secrets: f.need}
		}
		if f.dryErr != nil {
			return nil, f.dryErr
		}
		out := make([]infra.Outcome, len(f.outcomes))
		for i, o := range f.outcomes {
			o.DryRun = true
			out[i] = o
		}
		return out, nil
	}
	f.real, f.realOpt = ctx, opt
	return f.outcomes, f.err
}

func (f *fakeInfra) List(_ context.Context, _, kind, _ string) ([]resource.Object, error) {
	f.record("list " + kind)
	return f.lists[kind], f.errs[kind]
}

func (f *fakeInfra) Get(_ context.Context, _, kind, name string) (resource.Object, error) {
	f.record("get " + kind + "/" + name)
	return f.obj, f.getErr
}

func (f *fakeInfra) Create(ctx context.Context, _ string, obj resource.Object, opt infra.Opts) (infra.Outcome, error) {
	f.mu.Lock()
	f.objs = []resource.Object{obj}
	f.mu.Unlock()
	out, err := f.write(ctx, "create", opt)
	if len(out) == 0 {
		return infra.Outcome{}, err
	}
	return out[0], err
}

func (f *fakeInfra) Edit(ctx context.Context, _, kind, name string, change resource.Object, opt infra.Opts) (infra.Outcome, error) {
	f.mu.Lock()
	f.change = change
	f.mu.Unlock()
	out, err := f.write(ctx, "edit "+kind+"/"+name, opt)
	if len(out) == 0 {
		return infra.Outcome{}, err
	}
	return out[0], err
}

func (f *fakeInfra) Delete(ctx context.Context, _, kind, name string, opt infra.Opts) (infra.Outcome, error) {
	out, err := f.write(ctx, "delete "+kind+"/"+name, opt)
	if len(out) == 0 {
		return infra.Outcome{}, err
	}
	return out[0], err
}

func (f *fakeInfra) Apply(ctx context.Context, _ string, objs []resource.Object, opt infra.Opts) ([]infra.Outcome, error) {
	f.mu.Lock()
	f.objs = objs
	f.mu.Unlock()
	return f.write(ctx, "apply", opt)
}

func (f *fakeInfra) Diff(ctx context.Context, _ string, objs []resource.Object) ([]infra.Outcome, error) {
	f.record("diff")
	f.mu.Lock()
	f.objs, f.diffCtx = objs, ctx
	f.mu.Unlock()
	return f.outcomes, f.err
}

func (f *fakeInfra) Act(_ context.Context, _, kind, name, action string, args map[string]any, opt infra.Opts) (any, error) {
	f.record("act " + kind + "/" + name + " " + action)
	f.mu.Lock()
	f.act, f.actArgs, f.actOpt = action, args, opt
	f.mu.Unlock()
	return f.actOut, f.actErr
}

// infraEnv is a workspace with a user and a workflow in a project.
type infraEnv struct {
	st   *store.Store
	user domain.User
	ws   string
	proj string
	wf   string
}

func newInfraEnv(t *testing.T) infraEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, u, "W")
	if err != nil {
		t.Fatal(err)
	}
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Shop"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: ws.ID, ProjectID: p.ID, Name: "Orders"}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	return infraEnv{st: st, user: *u, ws: ws.ID, proj: p.ID, wf: wf.ID}
}

// run makes a run of the workflow's assistant in a mode, with i as the
// infrastructure (nil: none).
func (e infraEnv) run(i Infra, mode domain.AgentMode) (*run, *Agent) {
	a := &Agent{store: e.st, bus: eventbus.New(), asks: map[string]*interaction{}}
	if i != nil {
		a.SetInfra(i)
	}
	return &run{a: a, ctx: context.Background(), wsID: e.ws, wfID: e.wf, user: e.user, opts: Options{Mode: mode}}, a
}

// answered runs a tool, answers the question it asks with ans and returns
// the tool's result and the question (nil when none was asked).
func answered(t *testing.T, a *Agent, wf string, ans Answer, tool func() (any, error)) (any, error, map[string]any) {
	t.Helper()
	type res struct {
		out any
		err error
	}
	done := make(chan res, 1)
	go func() {
		out, err := tool()
		done <- res{out, err}
	}()
	var asked map[string]any
	deadline := time.After(5 * time.Second)
	for {
		select {
		case r := <-done:
			return r.out, r.err, asked
		case <-deadline:
			t.Fatal("the tool neither asked nor finished")
		case <-time.After(2 * time.Millisecond):
		}
		if asked != nil {
			continue
		}
		if p := a.Pending(wf); len(p) > 0 {
			asked = p[0]
			if err := a.Resolve(a.asks[asked["id"].(string)].workspaceID, asked["id"].(string), ans); err != nil {
				t.Fatal(err)
			}
		}
	}
}

var created = []infra.Outcome{{Kind: "container", Name: "api", Action: infra.ActCreated,
	Changes: []resource.Change{{Field: "image", After: "api:1"}}}}

func TestInfraKinds(t *testing.T) {
	r, _ := newInfraEnv(t).run(nil, domain.AgentAsk)
	all, err := r.infraKinds(map[string]any{})
	if err != nil || len(all.([]resource.Kind)) != len(resource.KindNames()) {
		t.Fatalf("all: %v %v", all, err)
	}
	one, err := r.infraKinds(map[string]any{"kind": "Volumes"})
	if err != nil || one.(*resource.Kind).Name != "volume" {
		t.Fatalf("one: %v %v", one, err)
	}
	if _, err := r.infraKinds(map[string]any{"kind": "teapot"}); err == nil || !strings.Contains(err.Error(), `unknown kind "teapot"`) ||
		!strings.Contains(err.Error(), "container") {
		t.Fatalf("unknown: %v", err)
	}
}

// Without infrastructure every tool says so (infra_kinds needs none).
func TestInfraToolsWithoutInfra(t *testing.T) {
	r, _ := newInfraEnv(t).run(nil, domain.AgentAuto)
	in := map[string]any{"kind": "volume", "name": "v", "action": "files", "yaml": "kind: volume\nname: v\n", "changes": "kind: volume\nsizeMb: 1\n"}
	for name, tool := range map[string]func(map[string]any) (any, error){
		"list": r.listInfra, "get": r.getInfra, "create": r.createInfra, "edit": r.editInfra, "delete": r.deleteInfra,
		"apply": r.applyInfra, "diff": r.diffInfra, "action": r.infraAction,
	} {
		if _, err := tool(in); err == nil || !strings.Contains(err.Error(), "not available") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInfraRow(t *testing.T) {
	bare := InfraRow(resource.Object{Kind: "volume", Name: "data"})
	if len(bare) != 2 || bare["kind"] != "volume" || bare["name"] != "data" {
		t.Fatalf("bare: %v", bare)
	}
	row := InfraRow(resource.Object{Kind: "container", Name: "api-1", Project: "p1",
		Status: &resource.Status{State: resource.StateFailed, Summary: "0/1", Reason: "CrashLoop", Message: "it keeps stopping"},
		Meta:   &resource.Meta{Owner: "container/api", ManagedBy: &resource.Managed{Workflow: "wf", WorkflowName: "Deploy", Node: "n"}}})
	want := map[string]any{"kind": "container", "name": "api-1", "project": "p1", "state": "failed", "summary": "0/1",
		"reason": "CrashLoop", "message": "it keeps stopping", "owner": "container/api", "managedBy": "Deploy"}
	if fmt.Sprint(row) != fmt.Sprint(want) {
		t.Fatalf("row %v, want %v", row, want)
	}
	quiet := InfraRow(resource.Object{Kind: "volume", Name: "v", Status: &resource.Status{State: resource.StateIdle}, Meta: &resource.Meta{}})
	if len(quiet) != 3 || quiet["state"] != "idle" {
		t.Fatalf("quiet: %v", quiet)
	}
}

func TestListInfra(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{
		lists: map[string][]resource.Object{
			"volume": {{Kind: "volume", Name: "data"}},
			"domain": {{Kind: "domain", Name: "shop.example.com"}, {Kind: "domain", Name: "api.example.com"}},
		},
		errs: map[string]error{"container": infra.ErrUnavailable, "job": infra.ErrUnavailable},
	}
	r, _ := e.run(f, domain.AgentAsk)
	out, err := r.listInfra(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if rows := out.(map[string]any)["resources"].([]map[string]any); len(rows) != 3 {
		t.Fatalf("all kinds: %v", rows)
	}
	if n := len(f.called()); n != len(resource.KindNames()) {
		t.Fatalf("listed %d kinds: %v", n, f.called())
	}
	out, err = r.listInfra(map[string]any{"kind": "domain"})
	if err != nil || len(out.(map[string]any)["resources"].([]map[string]any)) != 2 {
		t.Fatalf("one kind: %v %v", out, err)
	}
	// Asked for one kind, unavailable is an answer.
	if _, err := r.listInfra(map[string]any{"kind": "container"}); !errors.Is(err, infra.ErrUnavailable) {
		t.Fatalf("one unavailable kind: %v", err)
	}
	f.errs["volume"] = errors.New("disk on fire")
	if _, err := r.listInfra(map[string]any{}); err == nil || err.Error() != "disk on fire" {
		t.Fatalf("error: %v", err)
	}
}

func TestGetInfra(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{obj: resource.Object{Kind: "container", Name: "api", Spec: map[string]any{"image": "api:1.2", "copies": 2},
		Status: &resource.Status{State: resource.StateReady}, Meta: &resource.Meta{CreatedBy: "u"}}}
	r, _ := e.run(f, domain.AgentAsk)
	out, err := r.getInfra(map[string]any{"kind": "container", "name": "api"})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	y := m["yaml"].(string)
	if !strings.Contains(y, "image: api:1.2") || !strings.Contains(y, "copies: 2") || strings.Contains(y, "status") || strings.Contains(y, "meta") {
		t.Fatalf("yaml %q", y)
	}
	if m["status"].(*resource.Status).State != "ready" || m["meta"].(*resource.Meta).CreatedBy != "u" {
		t.Fatalf("status/meta: %v", m)
	}
	f.getErr = domain.ErrNotFound
	if _, err := r.getInfra(map[string]any{"kind": "container", "name": "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestObjectsOf(t *testing.T) {
	if _, _, err := objectsOf(map[string]any{"yaml": "kind: [unclosed"}); err == nil {
		t.Fatal("bad yaml accepted")
	}
	if _, _, err := objectsOf(map[string]any{"yaml": ""}); err == nil {
		t.Fatal("empty yaml accepted")
	}
	if _, _, err := objectsOf(map[string]any{"yaml": "[]"}); err == nil || !strings.Contains(err.Error(), "holds no resource") {
		t.Fatalf("empty list: %v", err)
	}
	objs, secret, err := objectsOf(map[string]any{"yaml": "kind: volume\nname: a\n---\nkind: config\nname: b\ndata: {X: y}\n"})
	if err != nil || len(objs) != 2 || secret {
		t.Fatalf("plain: %v %v %v", objs, secret, err)
	}
	_, secret, err = objectsOf(map[string]any{"yaml": "kind: volume\nname: a\n---\nkind: Secrets\nname: db\ndata: {P: x}\n"})
	if err != nil || !secret {
		t.Fatalf("secret: %v %v", secret, err)
	}
}

// Infrastructure the assistant creates while building a workflow goes into
// that workflow's project; without one, into the project the turn made or named
// last, and into none before that.
func TestInfraUsesTheWorkflowsProject(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, _ := e.run(f, domain.AgentAuto)
	if _, err := r.applyInfra(map[string]any{"yaml": "kind: domain\nname: shop.example.com\nto: app/shop\n"}); err != nil {
		t.Fatal(err)
	}
	if f.project != e.proj {
		t.Fatalf("project %q, want %q", f.project, e.proj)
	}
	r.wfID = ""
	if _, err := r.applyInfra(map[string]any{"yaml": "kind: domain\nname: shop.example.com\n"}); err != nil {
		t.Fatal(err)
	}
	if f.project != "" {
		t.Fatalf("no workflow: project %q", f.project)
	}
	for _, existed := range []bool{false, true} {
		r.place = ""
		if out, err := r.createProject(map[string]any{"name": "Garden"}); err != nil || (out.(map[string]any)["existed"] == true) != existed {
			t.Fatalf("%v %v", out, err)
		}
		if _, err := r.applyInfra(map[string]any{"yaml": "kind: domain\nname: garden.example.com\nto: app/garden\n"}); err != nil {
			t.Fatal(err)
		}
		if p, ok := r.findProject("Garden"); !ok || f.project != p.ID {
			t.Fatalf("after making the project (there already: %v): %q", existed, f.project)
		}
	}
	if _, err := r.projectID(map[string]any{"project": e.proj}); err != nil || r.flowProject() != e.proj {
		t.Fatalf("the project named last: %q %v", r.flowProject(), err)
	}
}

// Applying several documents asks once, shows the change and makes it as
// the assistant, which the audit log keeps.
func TestApplyInfraAsks(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: []infra.Outcome{
		{Kind: "volume", Name: "data", Action: infra.ActUnchanged},
		{Kind: "container", Name: "api", Action: infra.ActUpdated, Changes: []resource.Change{{Field: "copies", Before: 1, After: 3}}},
		{Kind: "domain", Name: "api.example.com", Action: infra.ActCreated},
	}}
	r, a := e.run(f, domain.AgentAsk)
	yaml := "kind: volume\nname: data\n---\nkind: container\nname: api\ncopies: 3\n---\nkind: domain\nname: api.example.com\n"
	out, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) { return r.applyInfra(map[string]any{"yaml": yaml}) })
	if err != nil {
		t.Fatal(err)
	}
	if asked == nil {
		t.Fatal("nobody was asked")
	}
	if sum := asked["summary"].(string); sum != "updated container api; created domain api.example.com" {
		t.Fatalf("summary %q", sum)
	}
	diff := strings.Join(asked["diff"].([]string), "|")
	if !strings.Contains(diff, "updated container/api|  ") || !strings.Contains(diff, "copies") || !strings.Contains(diff, "created domain/api.example.com") ||
		strings.Contains(diff, "volume") {
		t.Fatalf("diff %q", diff)
	}
	if got := f.called(); strings.Join(got, ",") != "apply dry=true,apply dry=false" {
		t.Fatalf("calls %v", got)
	}
	if len(f.objs) != 3 {
		t.Fatalf("objects %v", f.objs)
	}
	if res := out.(map[string]any)["results"].([]infra.Outcome); len(res) != 3 || res[0].DryRun {
		t.Fatalf("results %v", res)
	}
	info, ok := domain.RevisionInfoFrom(f.real)
	if !ok || info.Source != domain.RevisionAssistant || info.Actor != e.user.ID {
		t.Fatalf("revision info %+v %v", info, ok)
	}
	if f.realOpt.DryRun || f.realOpt.UserID != e.user.ID {
		t.Fatalf("opts %+v", f.realOpt)
	}
	if infra.SecretsAllowed(f.real) {
		t.Fatal("a change without secrets was allowed to read them")
	}
	evs, err := e.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: e.ws, ActionPrefix: "infra.", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var acts []string
	for _, ev := range evs {
		if ev.Actor != domain.ActorAgent || ev.Via != "assistant" {
			t.Errorf("event %+v", ev)
		}
		acts = append(acts, ev.Action+" "+ev.Target)
	}
	if got := strings.Join(acts, ","); !strings.Contains(got, "infra.container.updated api") || !strings.Contains(got, "infra.domain.created api.example.com") || len(acts) != 2 {
		t.Fatalf("audit %v", acts)
	}
}

// What changes nothing is not asked about, nor made.
func TestApplyInfraUnchanged(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: []infra.Outcome{{Kind: "volume", Name: "data", Action: infra.ActUnchanged}}}
	r, a := e.run(f, domain.AgentAsk)
	out, err, asked := answered(t, a, e.wf, Answer{}, func() (any, error) { return r.applyInfra(map[string]any{"yaml": "kind: volume\nname: data\n"}) })
	if err != nil || asked != nil {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	if out.(map[string]any)["note"] != "nothing to change" || len(f.called()) != 1 {
		t.Fatalf("out %v, calls %v", out, f.called())
	}
}

func TestApplyInfraRefused(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, a := e.run(f, domain.AgentAsk)
	_, err, asked := answered(t, a, e.wf, Answer{Message: "not on friday"}, func() (any, error) {
		return r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\nimage: api:1\n"})
	})
	if asked == nil || err == nil || !strings.Contains(err.Error(), "did not allow") || !strings.Contains(err.Error(), "Their feedback: not on friday") {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	_, err, _ = answered(t, a, e.wf, Answer{}, func() (any, error) {
		return r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\nimage: api:1\n"})
	})
	if err == nil || strings.Contains(err.Error(), "feedback") {
		t.Fatalf("plain refusal: %v", err)
	}
	if f.real != nil {
		t.Fatal("a refused change was made")
	}
}

func TestInfraWritesBlockedInPlan(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, _ := e.run(f, domain.AgentPlan)
	for name, call := range map[string]func() (any, error){
		"apply":  func() (any, error) { return r.applyInfra(map[string]any{"yaml": "kind: volume\nname: a\n"}) },
		"create": func() (any, error) { return r.createInfra(map[string]any{"yaml": "kind: volume\nname: a\n"}) },
		"edit": func() (any, error) {
			return r.editInfra(map[string]any{"kind": "volume", "name": "a", "changes": "kind: volume\nsizeMb: 2\n"})
		},
		"delete": func() (any, error) { return r.deleteInfra(map[string]any{"kind": "volume", "name": "a"}) },
		"action": func() (any, error) {
			return r.infraAction(map[string]any{"kind": "volume", "name": "a", "action": "write"})
		},
	} {
		if _, err := call(); err == nil || !strings.Contains(err.Error(), "plan mode") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.called()) != 0 {
		t.Fatalf("calls in plan mode: %v", f.called())
	}
}

// Auto mode makes ordinary changes without asking.
func TestApplyInfraAutoMode(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, a := e.run(f, domain.AgentAuto)
	_, err, asked := answered(t, a, e.wf, Answer{}, func() (any, error) {
		return r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\nimage: api:1\n"})
	})
	if err != nil || asked != nil || f.real == nil {
		t.Fatalf("err %v, asked %v, made %v", err, asked, f.real != nil)
	}
}

// A change that gives a container a secret is asked about even in auto
// mode, and only the yes of someone who manages secrets applies it.
func TestApplyInfraAsksBeforeGivingASecret(t *testing.T) {
	const file = "kind: container\nname: db\nimage: postgres:17\nenv:\n  POSTGRES_PASSWORD: { secret: main-db, key: password }\n"
	e := newInfraEnv(t)
	for _, c := range []struct {
		name    string
		answer  Answer
		applied bool
		err     string
	}{
		{"an owner approves", Answer{Approved: true, ManagesConnections: true}, true, ""},
		{"an editor approves", Answer{Approved: true}, false, "may not manage the workspace's secrets"},
		{"refused", Answer{ManagesConnections: true, Message: "no"}, false, "Their feedback: no"},
	} {
		f := &fakeInfra{need: []string{"main-db"}, outcomes: created}
		r, a := e.run(f, domain.AgentAuto)
		_, err, asked := answered(t, a, e.wf, c.answer, func() (any, error) { return r.applyInfra(map[string]any{"yaml": file}) })
		if asked == nil {
			t.Fatalf("%s: nobody was asked", c.name)
		}
		sum, _ := asked["summary"].(string)
		if !strings.Contains(sum, "read the secret main-db") || !strings.Contains(sum, "only an owner or admin") {
			t.Errorf("%s: summary %q", c.name, sum)
		}
		if conns, _ := asked["connections"].([]string); len(conns) != 1 || conns[0] != "main-db" {
			t.Errorf("%s: connections %v", c.name, asked["connections"])
		}
		if (f.real != nil) != c.applied || (err == nil) != c.applied || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: err %v, applied %v", c.name, err, f.real != nil)
		}
		if c.applied && !infra.SecretsAllowed(f.real) {
			t.Errorf("%s: applied without the permission", c.name)
		}
		if f.dryCount != 2 {
			t.Errorf("%s: %d dry runs", c.name, f.dryCount)
		}
	}
}

// Writing a secret itself is asked about in auto mode too.
func TestCreateSecretAsks(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: []infra.Outcome{{Kind: "secret", Name: "db", Action: infra.ActCreated}}}
	r, a := e.run(f, domain.AgentAuto)
	_, err, asked := answered(t, a, e.wf, Answer{Approved: true, ManagesConnections: true}, func() (any, error) {
		return r.createInfra(map[string]any{"yaml": "kind: secret\nname: db\ndata: {password: x}\n"})
	})
	if err != nil || asked == nil {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	if sum := asked["summary"].(string); strings.Contains(sum, "will read") || !strings.Contains(sum, "created secret db") {
		t.Fatalf("summary %q", sum)
	}
	if !infra.SecretsAllowed(f.real) || len(f.objs) != 1 || f.objs[0].Name != "db" {
		t.Fatalf("allowed %v, objs %v", infra.SecretsAllowed(f.real), f.objs)
	}
}

func TestCreateInfraOneDocument(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, _ := e.run(f, domain.AgentAuto)
	if _, err := r.createInfra(map[string]any{"yaml": "kind: volume\nname: a\n---\nkind: volume\nname: b\n"}); err == nil || !strings.Contains(err.Error(), "one resource") {
		t.Fatalf("two documents: %v", err)
	}
	if _, err := r.createInfra(map[string]any{"yaml": ": : :"}); err == nil {
		t.Fatal("bad yaml accepted")
	}
	out, err := r.createInfra(map[string]any{"yaml": "kind: container\nname: api\nimage: api:1\n"})
	if err != nil || strings.Join(f.called(), ",") != "create dry=true,create dry=false" {
		t.Fatalf("err %v, calls %v", err, f.called())
	}
	if res := out.(map[string]any)["results"].([]infra.Outcome); len(res) != 1 || res[0].Name != "api" {
		t.Fatalf("results %v", res)
	}
}

func TestEditInfra(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: []infra.Outcome{{Kind: "container", Name: "api", Action: infra.ActUpdated,
		Changes: []resource.Change{{Field: "copies", Before: 1, After: 3}}}}}
	r, a := e.run(f, domain.AgentAsk)
	_, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.editInfra(map[string]any{"kind": "container", "name": "api", "changes": "kind: container\ncopies: 3\n"})
	})
	if err != nil || asked == nil {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	if f.change.Spec["copies"] != 3 || !strings.Contains(strings.Join(f.called(), ","), "edit container/api dry=false") {
		t.Fatalf("change %v, calls %v", f.change.Spec, f.called())
	}
	if _, err := r.editInfra(map[string]any{"kind": "container", "name": "api", "changes": "kind: a\n---\nkind: b\n"}); err == nil ||
		!strings.Contains(err.Error(), "fields to change") {
		t.Fatalf("two documents: %v", err)
	}
	if _, err := r.editInfra(map[string]any{"kind": "container", "name": "api", "changes": ""}); err == nil {
		t.Fatal("no changes accepted")
	}
	// A secret's values are changed only with an owner's or admin's yes.
	f.outcomes = []infra.Outcome{{Kind: "secret", Name: "db", Action: infra.ActUpdated}}
	_, err, asked = answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.editInfra(map[string]any{"kind": "secret", "name": "db", "changes": "kind: secret\ndata: {password: y}\n"})
	})
	if asked == nil || err == nil || !strings.Contains(err.Error(), "may not manage") {
		t.Fatalf("secret by an editor: err %v, asked %v", err, asked)
	}
	if _, ok := asked["connections"]; !ok {
		t.Fatalf("not asked as a secret change: %v", asked)
	}
}

func TestDeleteInfra(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: []infra.Outcome{{Kind: "volume", Name: "data", Action: infra.ActDeleted}}}
	r, a := e.run(f, domain.AgentAsk)
	_, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.deleteInfra(map[string]any{"kind": "volume", "name": "data"})
	})
	if err != nil || asked == nil || asked["summary"] != "deleted volume data" {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	if strings.Join(f.called(), ",") != "delete volume/data dry=true,delete volume/data dry=false" {
		t.Fatalf("calls %v", f.called())
	}
	// Deleting a secret is a secret change.
	f.outcomes = []infra.Outcome{{Kind: "secret", Name: "db", Action: infra.ActDeleted}}
	_, err, asked = answered(t, a, e.wf, Answer{Approved: true, ManagesConnections: true}, func() (any, error) {
		return r.deleteInfra(map[string]any{"kind": "secret", "name": "db"})
	})
	if err != nil || !strings.Contains(asked["summary"].(string), "only an owner or admin") {
		t.Fatalf("secret: err %v, asked %v", err, asked)
	}
}

// Errors of the dry run stop before anyone is asked; an error of the real
// change is returned with what was done.
func TestInfraWriteErrors(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created, dryErr: errors.New("image: required")}
	r, _ := e.run(f, domain.AgentAuto)
	if _, err := r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\n"}); err == nil || err.Error() != "image: required" {
		t.Fatalf("dry run: %v", err)
	}
	// Still refused once secrets are allowed.
	f.need = []string{"db"}
	if _, err := r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\n"}); err == nil || err.Error() != "image: required" {
		t.Fatalf("dry run with secrets: %v", err)
	}
	f.need, f.dryErr, f.err = nil, nil, errors.New("domain/api.example.com: already used")
	out, err := r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\n"})
	if err == nil || out.(map[string]any)["results"] == nil {
		t.Fatalf("real error: %v %v", out, err)
	}
	if _, err := r.applyInfra(map[string]any{"yaml": "nope"}); err == nil {
		t.Fatal("bad yaml accepted")
	}
}

func TestDiffInfra(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{outcomes: created}
	r, _ := e.run(f, domain.AgentPlan) // a diff changes nothing: plan mode may
	out, err := r.diffInfra(map[string]any{"yaml": "kind: container\nname: api\nimage: api:1\n"})
	if err != nil || len(out.(map[string]any)["results"].([]infra.Outcome)) != 1 {
		t.Fatalf("diff %v %v", out, err)
	}
	if !infra.SecretsAllowed(f.diffCtx) || desk.ProjectFrom(f.diffCtx) != e.proj {
		t.Fatal("the diff is not done as the change would be")
	}
	if _, err := r.diffInfra(map[string]any{"yaml": ""}); err == nil {
		t.Fatal("empty yaml accepted")
	}
}

func TestInfraAction(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{actOut: map[string]any{"ok": true}}
	r, a := e.run(f, domain.AgentAsk)
	if _, err := r.infraAction(map[string]any{"kind": "teapot", "action": "brew"}); err == nil || !strings.Contains(err.Error(), "unknown kind") {
		t.Fatalf("unknown kind: %v", err)
	}
	// An action the kind does not list goes through: infra says why not.
	f.actErr = errors.New(`unknown action "dance"`)
	if _, err := r.infraAction(map[string]any{"kind": "volume", "name": "v", "action": "dance"}); err == nil || err.Error() != `unknown action "dance"` {
		t.Fatalf("unknown action: %v", err)
	}
	f.actErr = nil
	// A read action runs without asking.
	out, err, asked := answered(t, a, e.wf, Answer{}, func() (any, error) {
		return r.infraAction(map[string]any{"kind": "container", "name": "api", "action": "logs", "args": map[string]any{"tail": 5}})
	})
	if err != nil || asked != nil || out.(map[string]any)["ok"] != true || f.actArgs["tail"] != 5 || f.actOpt.UserID != e.user.ID {
		t.Fatalf("read: %v %v %v %+v", out, err, asked, f.actOpt)
	}
	for _, act := range []string{"shell", "port-forward"} {
		if _, err := r.infraAction(map[string]any{"kind": "container", "name": "api", "action": act}); err == nil || !strings.Contains(err.Error(), "terminal or a local port") {
			t.Fatalf("%s: %v", act, err)
		}
	}
	// A write action is approved, then audited.
	long := strings.Repeat("x", 100)
	_, err, asked = answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.infraAction(map[string]any{"kind": "volume", "name": "data", "action": "write", "args": map[string]any{"content": long}})
	})
	if err != nil || asked == nil {
		t.Fatalf("write: %v %v", err, asked)
	}
	if sum := asked["summary"].(string); sum != "write volume data (content="+strings.Repeat("x", 80)+"…)" {
		t.Fatalf("summary %q", sum)
	}
	evs, _ := e.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: e.ws, ActionPrefix: "infra.", Limit: 10})
	if len(evs) != 1 || evs[0].Action != "infra.volume.write" || evs[0].Target != "data" {
		t.Fatalf("audit %+v", evs)
	}
	// An action of the whole kind names the kind.
	_, err, asked = answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.infraAction(map[string]any{"kind": "image", "action": "prune"})
	})
	if err != nil || asked["summary"] != "prune the images " {
		t.Fatalf("prune: %v %v", err, asked)
	}
	// Refused, or failed: nothing audited.
	_, err, _ = answered(t, a, e.wf, Answer{}, func() (any, error) {
		return r.infraAction(map[string]any{"kind": "container", "name": "api", "action": "restart"})
	})
	if err == nil || !strings.Contains(err.Error(), "did not allow") {
		t.Fatalf("refused: %v", err)
	}
	f.actErr = errors.New("no copies")
	_, err, _ = answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.infraAction(map[string]any{"kind": "container", "name": "api", "action": "restart"})
	})
	if err == nil || err.Error() != "no copies" {
		t.Fatalf("failed: %v", err)
	}
	if evs, _ := e.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: e.ws, ActionPrefix: "infra.", Limit: 10}); len(evs) != 2 {
		t.Fatalf("audit %+v", evs)
	}
}

func TestArgsText(t *testing.T) {
	if argsText(nil) != "" {
		t.Fatal("no args")
	}
	if got := argsText(map[string]any{"path": "/a"}); got != "(path=/a)" {
		t.Fatalf("got %q", got)
	}
	got := argsText(map[string]any{"body": strings.Repeat("é", 50)})
	if !strings.HasSuffix(got, "…)") || len(got) != len("(body=")+80+len("…)") {
		t.Fatalf("got %q (%d)", got, len(got))
	}
}

// With the real Manager (no container engine), the assistant applies
// volumes and configs, and a second apply changes nothing.
func TestApplyInfraWithManager(t *testing.T) {
	e := newInfraEnv(t)
	m := &infra.Manager{Store: e.st}
	r, a := e.run(m, domain.AgentAsk)
	yaml := "kind: volume\nname: data\n---\nkind: config\nname: app\ndata: {LOG_LEVEL: info}\n"
	out, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) { return r.applyInfra(map[string]any{"yaml": yaml}) })
	if err != nil || asked == nil {
		t.Fatalf("err %v, asked %v", err, asked)
	}
	res := out.(map[string]any)["results"].([]infra.Outcome)
	if len(res) != 2 || res[0].Action != infra.ActCreated || res[1].Action != infra.ActCreated {
		t.Fatalf("results %+v", res)
	}
	list, err := r.listInfra(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	rows := list.(map[string]any)["resources"].([]map[string]any)
	names := map[string]bool{}
	for _, row := range rows {
		names[fmt.Sprint(row["kind"], "/", row["name"])] = true
		if row["project"] != nil && row["project"] != "Shop" && row["project"] != e.proj {
			t.Errorf("project %v", row["project"])
		}
	}
	if !names["volume/data"] || !names["config/app"] {
		t.Fatalf("rows %v", rows)
	}
	out, err, asked = answered(t, a, e.wf, Answer{}, func() (any, error) { return r.applyInfra(map[string]any{"yaml": yaml}) })
	if err != nil || asked != nil || out.(map[string]any)["note"] != "nothing to change" {
		t.Fatalf("again: %v %v %v", out, err, asked)
	}
	got, err := r.getInfra(map[string]any{"kind": "config", "name": "app"})
	if err != nil || !strings.Contains(got.(map[string]any)["yaml"].(string), "LOG_LEVEL: info") {
		t.Fatalf("get %v %v", got, err)
	}
}

// A question nobody can answer any more (the conversation stopped) stops
// the change.
func TestInfraWriteStoppedWhileAsking(t *testing.T) {
	e := newInfraEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, need := range [][]string{nil, {"db"}} {
		f := &fakeInfra{outcomes: created, need: need}
		r, _ := e.run(f, domain.AgentAsk)
		r.ctx = ctx
		if _, err := r.applyInfra(map[string]any{"yaml": "kind: container\nname: api\n"}); !errors.Is(err, context.Canceled) || f.real != nil {
			t.Fatalf("secrets %v: err %v, made %v", need, err, f.real != nil)
		}
	}
}

// refusingDelete passes the dry run and refuses the real delete, the way
// the server refuses a copy's own service: nothing came of it.
type refusingDelete struct{ *fakeInfra }

func (f refusingDelete) Delete(ctx context.Context, ws, kind, name string, opt infra.Opts) (infra.Outcome, error) {
	if opt.DryRun {
		return f.fakeInfra.Delete(ctx, ws, kind, name, opt)
	}
	return infra.Outcome{}, errors.New("service \"shop\" belongs to container/shop and goes away with it")
}

// A refused change leaves no empty entry ("infra..") in the audit log.
func TestRefusedDeleteIsNotAudited(t *testing.T) {
	e := newInfraEnv(t)
	f := refusingDelete{&fakeInfra{outcomes: []infra.Outcome{{Kind: "service", Name: "shop", Action: infra.ActDeleted}}}}
	r, a := e.run(f, domain.AgentAuto)
	del := func() (any, error) { return r.deleteInfra(map[string]any{"kind": "service", "name": "shop"}) }
	if _, err, _ := answered(t, a, e.wf, Answer{Approved: true}, del); err == nil {
		t.Fatal("the refusal was lost")
	}
	evs, err := e.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: e.ws, ActionPrefix: "infra.", Limit: 10})
	if err != nil || len(evs) != 0 {
		t.Fatalf("audit: %+v %v", evs, err)
	}
}

// loginInfra lists a database, which a step opens by its name, and a
// container nobody can open.
type loginInfra struct{ Infra }

func (loginInfra) List(context.Context, string, string, string) ([]resource.Object, error) {
	return []resource.Object{
		{Kind: "container", Name: "shop-db", Spec: map[string]any{"login": map[string]any{"type": "postgres"}}},
		{Kind: "container", Name: "site", Spec: map[string]any{}},
	}, nil
}

func TestAssistantSeesContainersAStepOpens(t *testing.T) {
	r, _ := newInfraEnv(t).run(loginInfra{}, "")
	out, err := r.listCredentials(nil)
	if err != nil {
		t.Fatal(err)
	}
	list := out.(map[string]any)["credentials"].([]map[string]any)
	if len(list) != 1 || list[0]["id"] != "container/shop-db" || list[0]["type"] != "postgres" {
		t.Errorf("credentials: %v", list)
	}
}
