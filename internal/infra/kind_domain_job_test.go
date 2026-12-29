package infra

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/infra/workload"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestDomainToApp(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", newDomain("shop.localhost", "nope"), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("missing app (dry %v): %v", dry, err)
		}
	}
	if _, err := m.Create(ctx, "ws", newDomain("shop.localhost", "shop"), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "domain", ""); len(list) != 0 {
		t.Fatalf("a dry run made a domain: %+v", list)
	}
	d := newDomain("shop.localhost", "shop")
	d.Labels = map[string]string{"site": "shop"}
	if _, err := m.Create(ctx, "ws", d, Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, "ws", "domain", "shop.localhost")
	if err != nil || got.Status.State != resource.StateReady || got.Status.Summary != "→ app shop" || got.Spec["to"] != "app/shop" || got.Labels["site"] != "shop" || got.Meta.CreatedBy != "u1" {
		t.Fatalf("domain: %+v %+v %+v %v", got.Spec, got.Status, got.Meta, err)
	}

	// The same again, in its short form, changes nothing; a path does.
	outs, err := m.Apply(ctx, "ws", []resource.Object{newDomain("shop.localhost", "shop")}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("apply same: %+v %v", outs, err)
	}
	out, err := m.Edit(ctx, "ws", "domain", "shop.localhost", resource.Object{Spec: map[string]any{"to": map[string]any{"/shop": "shop"}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "domain", "shop.localhost"); fmt.Sprint(got.Spec["to"]) != "map[/shop:app/shop]" || got.Status.Summary != "/shop → app shop" {
		t.Fatalf("path: %+v %+v", got.Spec, got.Status)
	}

	// check answers what a visitor who is not signed in gets.
	app, err := st.App(ctx, "ws", "shop")
	if err != nil {
		t.Fatal(err)
	}
	check := func(path string) gateway.Check {
		t.Helper()
		res, err := m.Act(ctx, "ws", "domain", "shop.localhost", "check", map[string]any{"path": path}, Opts{})
		if err != nil {
			t.Fatal(err)
		}
		return res.(gateway.Check)
	}
	for access, want := range map[string]struct {
		status int
		note   string
	}{
		domain.AppInternal:   {401, "asked to sign in"},
		domain.AppRestricted: {401, "personal link"},
		domain.AppPublic:     {200, "open to anyone"},
	} {
		app.Access = access
		if app, err = st.SaveApp(ctx, app); err != nil {
			t.Fatal(err)
		}
		if c := check("/shop/cart?x=1"); c.Status != want.status || !strings.Contains(c.Note, want.note) || c.URL != "http://shop.localhost/shop/cart?x=1" {
			t.Fatalf("check of an app that is %s: %+v", access, c)
		}
	}
	if c := check("/elsewhere"); c.Status != 404 || !strings.Contains(c.Note, "nothing leads anywhere") {
		t.Fatalf("a path that leads nowhere: %+v", c)
	}
	for _, path := range []string{"/shop/a b", "/shop/a\nb", "/shop/%zz"} {
		if _, err := m.Act(ctx, "ws", "domain", "shop.localhost", "check", map[string]any{"path": path}, Opts{}); err == nil {
			t.Errorf("check %q: no error", path)
		}
	}
	if _, err := m.Act(ctx, "ws", "domain", "shop.localhost", "events", nil, Opts{}); err != nil {
		t.Fatalf("events: %v", err)
	}
	if _, err := m.gateway().Domains().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "shop.localhost"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}

	// An app that is gone shows as a failure, and the domain can still be
	// changed and pointed at something else.
	if err := st.DeleteApp(ctx, "ws", app.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "domain", ""); len(list) != 1 || list[0].Status.Reason != "TargetGone" {
		t.Fatalf("app gone: %+v", list)
	}
	if c := check("/shop"); c.Status != 404 {
		t.Fatalf("check without the app: %+v", c)
	}
	out, err = m.Edit(ctx, "ws", "domain", "shop.localhost", resource.Object{Spec: map[string]any{"tls": "off"}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	out, err = m.Edit(ctx, "ws", "domain", "shop.localhost", resource.Object{Spec: map[string]any{"to": nil}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "domain", "shop.localhost"); got.Status.State != resource.StateIdle || got.Status.Summary != "leads nowhere yet" {
		t.Fatalf("kept for later: %+v", got.Status)
	}
	out, err = m.Delete(ctx, "ws", "domain", "shop.localhost", Opts{})
	mustOutcome(t, out, err, ActDeleted)
	if err := m.gateway().Domains().Remove(ctx, "ws", newDomain("shop.localhost", nil), Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove missing: %v", err)
	}
}

func TestDomainTargets(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	sys := domain.SystemWorkspaceID
	// Only the system workspace has the panel.
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", newDomain("panel.localhost", "panel"), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("panel in a workspace (dry %v): %v", dry, err)
		}
	}
	if _, err := m.Create(ctx, sys, newDomain("panel.localhost", map[string]any{"/admin": "panel"}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("the panel at a path: %v", err)
	}
	if _, err := m.Create(ctx, sys, newDomain("panel.localhost", "panel"), Opts{}); err != nil {
		t.Fatalf("panel in the system workspace: %v", err)
	}
	res, err := m.Act(ctx, sys, "domain", "panel.localhost", "check", nil, Opts{})
	if c, _ := res.(gateway.Check); err != nil || c.Status != 200 || !strings.Contains(c.Note, "panel") {
		t.Fatalf("check panel: %+v %v", res, err)
	}
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", newDomain("panel.localhost", "shop"), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("taken domain (dry %v): %v", dry, err)
		}
	}
	bad := newDomain("x.localhost", "shop")
	bad.Project = "nope"
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", bad, Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("unknown project: %v", err)
		}
	}
}

func TestDomainToContainer(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	d := func(to any) resource.Object { return newDomain("api.localhost", to) }
	// Without containers nothing but an app can be led to.
	if _, err := m.Create(ctx, "ws", d("api"), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("no orchestrator: %v", err)
	}
	m.Orch = orchestrator.New(st, nil, quietLog())
	if _, err := m.Create(ctx, "ws", d("api"), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), `no container or app named "api"`) {
		t.Fatalf("missing container: %v", err)
	}
	for _, name := range []string{"api", "next"} {
		if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: name, Image: "nginx:1", Replicas: 1,
			Ports: []domain.ServicePort{{Target: 8080}, {Target: 9090}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Create(ctx, "ws", d("api:81"), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "no port 81") {
		t.Fatalf("wrong port: %v", err)
	}
	if _, err := m.Create(ctx, "ws", d("api"), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "domain", "api.localhost")
	if got.Spec["to"] != "container/api" || got.Status.State != resource.StateProgressing || got.Status.Reason != "NoReadyCopies" {
		t.Fatalf("domain: %+v %+v", got.Spec, got.Status)
	}
	if _, err := m.Act(ctx, "ws", "domain", "api.localhost", "check", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("check without a router: %v", err)
	}
	// Sharing the traffic replaces where it led, whole.
	out, err := m.Edit(ctx, "ws", "domain", "api.localhost", resource.Object{Spec: map[string]any{"to": map[string]any{"api": 90, "next:9090": 10}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	got, _ = m.Get(ctx, "ws", "domain", "api.localhost")
	if fmt.Sprint(got.Spec["to"]) != "map[container/api:90 container/next:9090:10]" {
		t.Fatalf("shared: %+v", got.Spec)
	}
	out, err = m.Edit(ctx, "ws", "domain", "api.localhost", resource.Object{Spec: map[string]any{"to": map[string]any{"next": 1, "api": 0}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ = m.Get(ctx, "ws", "domain", "api.localhost"); fmt.Sprint(got.Spec["to"]) != "map[container/api:0 container/next:1]" {
		t.Fatalf("shared again: %+v", got.Spec)
	}
	for what, to := range map[string]any{
		"one of two is an app": map[string]any{"api": 1, "app/api": 1},
		"nothing gets any":     map[string]any{"api": 0, "next": 0},
		"too many ways":        map[string]any{"/": map[string]any{"api": -1, "next": 1}},
	} {
		if _, err := m.Edit(ctx, "ws", "domain", "api.localhost", resource.Object{Spec: map[string]any{"to": to}}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// An app of the same name: it is asked which.
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Api", Slug: "api"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", newDomain("b.localhost", "api"), Opts{}); err == nil || !strings.Contains(err.Error(), "write app/api or container/api") {
		t.Fatalf("two of the name: %v", err)
	}
	if _, err := m.Create(ctx, "ws", newDomain("b.localhost", "app/api"), Opts{}); err != nil {
		t.Fatal(err)
	}
	// The container goes: the domain stays and says so.
	svc, _ := st.Service(ctx, "ws", "next")
	if err := st.DeleteService(ctx, "ws", svc.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "domain", "api.localhost"); got.Status.Reason != "TargetGone" || got.Status.State != resource.StateFailed || !strings.Contains(got.Status.Message, "next, which is gone") {
		t.Fatalf("container gone: %+v", got.Status)
	}
}

func jobSpec(extra map[string]any) map[string]any {
	s := map[string]any{"image": "alpine:3"}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func TestJobObject(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("job", "backup", jobSpec(map[string]any{"command": []any{"sh", "-c", "echo hi"},
		"schedule": "0 3 * * *", "timeoutSec": 60, "concurrency": "queue", "historyLimit": 5, "retries": 2,
		"env": map[string]any{"MODE": "full"}})), Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, "ws", "job", "backup")
	if err != nil || got.Status.State != resource.StateIdle || got.Status.Summary != "never ran" || got.Meta.CreatedBy != "u1" {
		t.Fatalf("job: %+v %v", got.Status, err)
	}
	for k, want := range map[string]string{"schedule": "0 3 * * *", "timeoutSec": "60", "concurrency": "queue", "historyLimit": "5", "retries": "2", "image": "alpine:3"} {
		if fmt.Sprint(got.Spec[k]) != want {
			t.Errorf("spec %s = %v, want %s", k, got.Spec[k], want)
		}
	}
	// Defaults are left out.
	if _, err := m.Create(ctx, "ws", objOf("job", "plain", jobSpec(nil)), Opts{}); err != nil {
		t.Fatal(err)
	}
	plain, _ := m.Get(ctx, "ws", "job", "plain")
	for _, k := range []string{"timeoutSec", "concurrency", "historyLimit"} {
		if _, ok := plain.Spec[k]; ok {
			t.Errorf("default %s shown: %v", k, plain.Spec[k])
		}
	}
	// The same job applied again is unchanged; an edit merges.
	outs, err := m.Apply(ctx, "ws", []resource.Object{objOf("job", "plain", jobSpec(nil))}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("apply same job: %+v %v", outs, err)
	}
	out, err := m.Edit(ctx, "ws", "job", "plain", resource.Object{Spec: map[string]any{"paused": true}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	plain, _ = m.Get(ctx, "ws", "job", "plain")
	if plain.Spec["paused"] != true || plain.Spec["image"] != "alpine:3" || !strings.HasSuffix(plain.Status.Summary, "(paused)") {
		t.Fatalf("after edit: %+v %+v", plain.Spec, plain.Status)
	}

	// The last run shows in the status.
	j, _ := st.Job(ctx, "ws", "backup")
	fin := time.Now()
	if _, err := st.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: "ws", Trigger: "manual", Status: "error", ExitCode: 3, FinishedAt: &fin}); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Get(ctx, "ws", "job", "backup")
	if got.Status.State != resource.StateFailed || got.Status.Reason != "LastRunFailed" || got.Status.Message != "the last run ended with exit code 3" {
		t.Fatalf("failed run: %+v", got.Status)
	}
	if _, err := st.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: "ws", Trigger: "manual", Status: "error", Error: "image missing",
		StartedAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "job", "backup"); got.Status.Message != "image missing" {
		t.Fatalf("run error: %+v", got.Status)
	}
	if _, err := st.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: "ws", Trigger: "manual", Status: "success", Output: "a\nb\nc\n",
		StartedAt: time.Now().Add(2 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	list, _ := m.List(ctx, "ws", "job", "")
	if len(list) != 2 || list[0].Name != "backup" || list[0].Status.Summary != "last run: success" || list[0].Status.State != resource.StateIdle {
		t.Fatalf("list: %+v", list)
	}

	if _, err := m.Get(ctx, "ws", "job", "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("job", "bad", jobSpec(map[string]any{"volumes": []any{"nope:/data"}})), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("missing volume: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("job", "bad", map[string]any{}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("no image: %v", err)
	}
	bad := objOf("job", "bad", jobSpec(nil))
	bad.Project = "nope"
	if _, err := m.Create(ctx, "ws", bad, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project: %v", err)
	}
}

func TestJobActionsWithoutRunner(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("job", "backup", jobSpec(nil)), Opts{}); err != nil {
		t.Fatal(err)
	}
	act := func(action string, args map[string]any, opt Opts) (any, error) {
		return m.Act(ctx, "ws", "job", "backup", action, args, opt)
	}
	if _, err := act("run", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("run: %v", err)
	}
	if res, err := act("run", nil, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would start a run") {
		t.Fatalf("dry run: %v %v", res, err)
	}
	if _, err := act("stop", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stop: %v", err)
	}
	if _, err := act("logs", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) || !strings.Contains(err.Error(), "has not run yet") {
		t.Fatalf("logs before a run: %v", err)
	}
	res, err := act("runs", nil, Opts{})
	if runs, ok := res.([]domain.JobRun); err != nil || !ok || len(runs) != 0 {
		t.Fatalf("runs: %v %v", res, err)
	}
	if _, err := act("events", nil, Opts{}); err != nil {
		t.Fatalf("events: %v", err)
	}

	j, _ := st.Job(ctx, "ws", "backup")
	first, _ := st.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: "ws", Status: "success", Output: "one\n", StartedAt: time.Now().Add(-time.Minute)})
	if _, err := st.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: "ws", Status: "error", Output: "l1\nl2\nl3\n", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	res, err = act("logs", map[string]any{"tail": 2}, Opts{})
	if r, _ := res.(map[string]any); err != nil || r["output"] != "l2\nl3\n" || r["status"] != "error" {
		t.Fatalf("logs tail: %v %v", res, err)
	}
	res, err = act("logs", map[string]any{"tail": "10"}, Opts{})
	if r, _ := res.(map[string]any); err != nil || r["output"] != "l1\nl2\nl3\n" {
		t.Fatalf("logs short tail: %v %v", res, err)
	}
	res, err = act("logs", map[string]any{"run": first.ID[:len(first.ID)-2]}, Opts{})
	if r, _ := res.(map[string]any); err != nil || r["run"] != first.ID || r["output"] != "one\n" {
		t.Fatalf("logs of a run by prefix: %v %v", res, err)
	}
	// A start of the id two runs share is refused, not a guess.
	if _, err := act("logs", map[string]any{"run": first.ID[:4]}, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "give more of the id") {
		t.Fatalf("ambiguous run: %v", err)
	}
	if _, err := act("logs", map[string]any{"run": "zzz"}, Opts{}); !errors.Is(err, domain.ErrNotFound) || !strings.Contains(err.Error(), `no run "zzz"`) {
		t.Fatalf("logs of an unknown run: %v", err)
	}
	if res, _ := act("runs", nil, Opts{}); len(res.([]domain.JobRun)) != 2 {
		t.Fatalf("runs: %v", res)
	}
	if _, err := m.Workloads().Jobs().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "backup"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
	if _, err := m.Workloads().Jobs().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "gone"}, "runs", nil, Opts{}); err == nil {
		t.Fatal("action on a missing job")
	}
	if err := m.Workloads().Jobs().Remove(ctx, "ws", objOf("job", "gone", nil), Opts{}); err == nil {
		t.Fatal("remove a missing job")
	}
}

func TestJobActionsWithRunner(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Jobs = jobs.New(st, nil, quietLog())
	if _, err := m.Create(ctx, "ws", objOf("job", "backup", jobSpec(map[string]any{"schedule": "0 3 * * *"})), Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, err := m.Get(ctx, "ws", "job", "backup"); err != nil || got.Status.State != resource.StateIdle {
		t.Fatalf("job: %+v %v", got, err)
	}
	if res, err := m.Act(ctx, "ws", "job", "backup", "stop", nil, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would stop") {
		t.Fatalf("dry stop: %v %v", res, err)
	}
	if _, err := m.Act(ctx, "ws", "job", "backup", "stop", map[string]any{"run": "nope"}, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("stop a run that is not running: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "job", "backup", Opts{}); err != nil {
		t.Fatal(err)
	}
}

// A run shows what it wrote so far, and following it goes on until it ends.
func TestJobLogsWhileItRuns(t *testing.T) {
	eng := containertest.Engine(t)
	m, st := objSetup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m.Jobs = jobs.New(st, eng, quietLog())
	for name, cmd := range map[string][]any{"slow": {"/bin/app", "serve", "9000"}, "quick": {"/bin/app", "spam", "30"}} {
		if _, err := m.Create(ctx, "ws", objOf("job", name, map[string]any{"image": containertest.Image, "command": cmd, "stopTimeoutSec": 1}), Opts{}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Act(ctx, "ws", "job", name, "run", nil, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	output := func() string {
		res, err := m.Act(ctx, "ws", "job", "slow", "logs", nil, Opts{})
		if err != nil {
			t.Fatal(err)
		}
		r := res.(map[string]any)
		if r["status"] != "running" {
			t.Fatalf("the run ended: %v", r)
		}
		return r["output"].(string)
	}
	waitFor(t, "the output of a run in progress", 30*time.Second, func() bool { return output() == "listening\n" })

	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- m.Workloads().FollowRun(ctx, "ws", "slow", workload.LogView{Follow: true, JSON: true}, pw, func() {})
		pw.Close()
	}()
	lines := bufio.NewScanner(pr)
	var first workload.LogLine
	if !lines.Scan() || json.Unmarshal(lines.Bytes(), &first) != nil || first.Text != "listening" || first.Stream != "stdout" || first.Time.IsZero() {
		t.Fatalf("first line: %q", lines.Text())
	}
	select {
	case err := <-done:
		t.Fatalf("it ended before the run did: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
	if _, err := m.Act(ctx, "ws", "job", "slow", "stop", nil, Opts{}); err != nil {
		t.Fatal(err)
	}
	for lines.Scan() {
		t.Errorf("shown twice: %s", lines.Text())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// One that ended is read from what was kept of it.
	var text strings.Builder
	waitFor(t, "the quick run", 30*time.Second, func() bool {
		text.Reset()
		err := m.Workloads().FollowRun(ctx, "ws", "quick", workload.LogView{Tail: 2, Follow: true}, &text, func() {})
		return err == nil && text.String() == "line 29\nline 30\n"
	})
	if err := m.Workloads().FollowRun(ctx, "ws", "quick", workload.LogView{Which: "zzz"}, io.Discard, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a run it does not have: %v", err)
	}
	if err := m.Workloads().FollowRun(ctx, "ws", "nope", workload.LogView{}, io.Discard, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a job there is not: %v", err)
	}
}

func TestJobSecretsAndRegistry(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("secret", "db", map[string]any{"data": map[string]any{"PASSWORD": "x"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", objOf("config", "web", map[string]any{"data": map[string]any{"MODE": "prod"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	withSecret := objOf("job", "reader", jobSpec(map[string]any{"env": map[string]any{"P": map[string]any{"secret": "db", "key": "PASSWORD"}}}))
	withConfig := objOf("job", "reader", jobSpec(map[string]any{"env": map[string]any{"M": map[string]any{"config": "web", "key": "MODE"}}}))

	// Reading a secret needs the permission; the refusal names it.
	for _, dry := range []bool{true, false} {
		_, err := m.Create(ctx, "ws", withSecret, Opts{DryRun: dry})
		var need *SecretsNeeded
		if !errors.As(err, &need) || fmt.Sprint(need.Secrets) != "[db]" || !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("secret without permission (dry %v): %v", dry, err)
		}
	}
	allowed := AllowSecrets(ctx)
	if !SecretsAllowed(allowed) || SecretsAllowed(ctx) {
		t.Fatal("SecretsAllowed")
	}
	// Without a resolver no reference resolves.
	if _, err := m.Create(allowed, "ws", withSecret, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("no resolver: %v", err)
	}
	// A config is no secret: no permission asked, but it must resolve too.
	if _, err := m.Create(ctx, "ws", withConfig, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("config without a resolver: %v", err)
	}

	m.Config = runconfig.New(st, m.Vault.(runconfig.Vault))
	m.Config.UseSources(m.Workloads())
	if _, err := m.Create(ctx, "ws", withConfig, Opts{DryRun: true}); err != nil {
		t.Fatalf("config, dry run: %v", err)
	}
	if _, err := m.Create(allowed, "ws", withSecret, Opts{DryRun: true}); err != nil {
		t.Fatalf("secret, dry run: %v", err)
	}
	bad := objOf("job", "reader", jobSpec(map[string]any{"env": map[string]any{"P": map[string]any{"secret": "db", "key": "NOPE"}}}))
	if _, err := m.Create(allowed, "ws", bad, Opts{DryRun: true}); err == nil {
		t.Fatal("a missing key resolves")
	}
	if _, err := m.Create(allowed, "ws", withSecret, Opts{}); err != nil {
		t.Fatal(err)
	}
	// Keeping a reference it already had needs no permission (dry or not).
	keep := resource.Object{Spec: map[string]any{"memoryMb": 64}}
	if _, err := m.Edit(ctx, "ws", "job", "reader", keep, Opts{DryRun: true}); err != nil {
		t.Fatalf("keep reference, dry run: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "job", "reader", keep, Opts{}); err != nil {
		t.Fatalf("keep reference: %v", err)
	}
	if e := (&SecretsNeeded{Secrets: []string{"a", "b"}}).Error(); !strings.Contains(e, "a, b") {
		t.Fatalf("message: %q", e)
	}

	// An explicit registry connection must exist.
	withReg := objOf("job", "pull", jobSpec(map[string]any{"registry": "ghcr"}))
	if _, err := m.Create(ctx, "ws", withReg, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown registry: %v", err)
	}
	m.Config = nil
	if _, err := m.Create(ctx, "ws", withReg, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("registry without connections: %v", err)
	}
}

func TestDomainAndJobClosedStore(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	st.Close()
	if _, err := m.List(ctx, "ws", "domain", ""); err == nil {
		t.Error("domain list")
	}
	if _, err := m.List(ctx, "ws", "job", ""); err == nil {
		t.Error("job list")
	}
}

func TestJobSchedule(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	// A bad schedule is refused by a dry run too.
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", objOf("job", "bad", jobSpec(map[string]any{"schedule": "every day"})), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("bad schedule (dry %v): %v", dry, err)
		}
	}
	// With the runner started, a scheduled job shows its next run.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m.Jobs = jobs.New(st, nil, quietLog())
	m.Jobs.Start(runCtx)
	if _, err := m.Create(ctx, "ws", objOf("job", "nightly", jobSpec(map[string]any{"schedule": "0 3 * * *"})), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "job", "nightly")
	if statusDetails(got)["next"] == nil {
		t.Fatalf("next run: %+v", got.Status)
	}
	if _, err := m.Edit(ctx, "ws", "job", "nightly", resource.Object{Spec: map[string]any{"paused": true}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "job", "nightly"); got.Status.Details != nil && statusDetails(got)["next"] != nil {
		t.Fatalf("a paused job has a next run: %+v", got.Status)
	}
}

// With the router, a domain shows its HTTPS certificate; a manual one that
// capivaraflow does not have is a failure.
func TestDomainCertificateStatus(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Routes = routing.New(m.WaysIn(), nil, quietLog())
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	d := newDomain("shop.example.com", "shop")
	d.Spec["tls"] = "manual"
	if _, err := m.Create(ctx, "ws", d, Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "domain", d.Name)
	if got.Status.State != resource.StateFailed || got.Status.Reason != "CertificateError" || statusDetails(got)["tls"] == nil {
		t.Fatalf("manual certificate: %+v", got.Status)
	}
	if _, err := m.Edit(ctx, "ws", "domain", d.Name, resource.Object{Spec: map[string]any{"tls": "off"}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "domain", d.Name); got.Status.State != resource.StateReady || statusDetails(got)["tls"] == nil {
		t.Fatalf("no HTTPS: %+v", got.Status)
	}
}

// With the router, the check goes through it as a visitor's request would,
// by the path that leads there: a container nobody answers for gets the
// router's own answer.
func TestDomainCheckGoesThroughTheRouter(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	m.Routes = routing.New(m.WaysIn(), m.Workloads(), quietLog())
	if _, err := m.Create(ctx, "ws", objOf("container", "web", map[string]any{"image": "nginx:1", "port": 80}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", newDomain("*.example.com", map[string]any{"/shop": map[string]any{"to": "web", "stripPath": true}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, "ws", "domain", "*.example.com", "check", map[string]any{"path": "/shop/cart?x=1"}, Opts{})
	if c, ok := res.(gateway.Check); err != nil || !ok || c.Status < 500 || c.URL != "http://check.example.com/shop/cart?x=1" {
		t.Fatalf("check answer: %+v %v", res, err)
	}
}
