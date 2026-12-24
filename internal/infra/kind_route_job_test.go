package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func routeTo(host string, to map[string]any) resource.Object {
	return objOf("route", "site", map[string]any{"host": host, "to": to})
}

func TestRouteToApp(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	// A dry run checks the app, and a missing one is refused either way.
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", routeTo("shop.localhost", map[string]any{"app": "nope"}), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("missing app (dry %v): %v", dry, err)
		}
	}
	if _, err := m.Create(ctx, "ws", routeTo("shop.localhost", map[string]any{"app": "shop"}), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "route", ""); len(list) != 0 {
		t.Fatalf("a dry run made a route: %+v", list)
	}
	r := routeTo("shop.localhost", map[string]any{"app": "shop"})
	r.Labels = map[string]string{"site": "shop"}
	if _, err := m.Create(ctx, "ws", r, Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, "ws", "route", "site")
	if err != nil || got.Status.State != resource.StateReady || got.Status.Summary != "shop.localhost/" || got.Labels["site"] != "shop" || got.Meta.CreatedBy != "u1" {
		t.Fatalf("route: %+v %+v %v", got.Status, got.Meta, err)
	}
	if _, ok := got.Spec["path"]; ok {
		t.Fatalf("the default path is shown: %+v", got.Spec)
	}

	// The same route again changes nothing; a path is a change.
	outs, err := m.Apply(ctx, "ws", []resource.Object{routeTo("shop.localhost", map[string]any{"app": "shop"})}, Opts{})
	if err != nil || outs[0].Action != ActUnchanged {
		t.Fatalf("apply same: %+v %v", outs, err)
	}
	out, err := m.Edit(ctx, "ws", "route", "site", resource.Object{Spec: map[string]any{"path": "/shop"}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if got, _ := m.Get(ctx, "ws", "route", "site"); got.Spec["path"] != "/shop" || got.Status.Summary != "shop.localhost/shop" {
		t.Fatalf("path: %+v %+v", got.Spec, got.Status)
	}

	// Actions: check answers what a visitor who is not signed in gets, by
	// the app's access; events list none.
	app, err := st.App(ctx, "ws", "shop")
	if err != nil {
		t.Fatal(err)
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
		res, err := m.Act(ctx, "ws", "route", "site", "check", map[string]any{"path": "/cart"}, Opts{})
		if c, ok := res.(gateway.Check); err != nil || !ok || c.Status != want.status || !strings.Contains(c.Note, want.note) || c.URL != "http://shop.localhost/shop/cart" {
			t.Fatalf("check of an app that is %s: %+v %v", access, res, err)
		}
	}
	if _, err := m.Act(ctx, "ws", "route", "site", "events", nil, Opts{}); err != nil {
		t.Fatalf("events: %v", err)
	}
	if _, err := m.gateway().Routes().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "site"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}

	// An app that is gone shows as a failure.
	a, _ := st.App(ctx, "ws", "shop")
	if err := st.DeleteApp(ctx, "ws", a.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "route", ""); len(list) != 1 || list[0].Status.Reason != "NoApp" {
		t.Fatalf("app gone: %+v", list)
	}
	if c, err := m.gateway().CheckRoute(ctx, "ws", "site", "/"); err != nil || c.Status != 404 {
		t.Fatalf("check without the app: %+v %v", c, err)
	}

	out, err = m.Delete(ctx, "ws", "route", "site", Opts{})
	mustOutcome(t, out, err, ActDeleted)
	if _, err := m.Get(ctx, "ws", "route", "site"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if err := m.gateway().Routes().Remove(ctx, "ws", objOf("route", "site", nil), Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove missing: %v", err)
	}
}

func TestRouteTargets(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]map[string]any{
		"nothing":     {},
		"two targets": {"app": "shop", "service": "api", "port": 80},
		"panel+app":   {"app": "shop", "panel": true},
	} {
		if _, err := m.Create(ctx, "ws", routeTo("x.localhost", to), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "one thing") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Only the system workspace routes the panel.
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", routeTo("panel.localhost", map[string]any{"panel": true}), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("panel in a workspace (dry %v): %v", dry, err)
		}
	}
	if _, err := m.Create(ctx, domain.SystemWorkspaceID, routeTo("panel.localhost", map[string]any{"panel": true}), Opts{}); err != nil {
		t.Fatalf("panel in the system workspace: %v", err)
	}
	res, err := m.Act(ctx, domain.SystemWorkspaceID, "route", "site", "check", nil, Opts{})
	if c, _ := res.(gateway.Check); err != nil || c.Status != 200 || !strings.Contains(c.Note, "panel") {
		t.Fatalf("check panel: %+v %v", res, err)
	}
	// A domain another workspace routes is refused, dry or not.
	for _, dry := range []bool{true, false} {
		if _, err := m.Create(ctx, "ws", routeTo("panel.localhost", map[string]any{"app": "shop"}), Opts{DryRun: dry}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("taken domain (dry %v): %v", dry, err)
		}
	}
	bad := routeTo("x.localhost", map[string]any{"app": "shop"})
	bad.Project = "nope"
	if _, err := m.Create(ctx, "ws", bad, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("route", "site", map[string]any{"to": "shop"}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("to as a string: %v", err)
	}
}

func TestRouteToService(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	// Without containers a route to a service cannot be made.
	if _, err := m.Create(ctx, "ws", routeTo("api.localhost", map[string]any{"service": "api", "port": 8080}), Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no orchestrator: %v", err)
	}
	m.Orch = orchestrator.New(st, nil, quietLog())
	if _, err := m.Create(ctx, "ws", routeTo("api.localhost", map[string]any{"service": "api", "port": 8080}), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), `no service "api"`) {
		t.Fatalf("missing service: %v", err)
	}
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "api", Image: "nginx:1", Replicas: 1,
		Ports: []domain.ServicePort{{Target: 8080}, {Target: 9090}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", routeTo("api.localhost", map[string]any{"service": "api", "port": 81}), Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "no port 81") {
		t.Fatalf("wrong port: %v", err)
	}
	// Without a port the service's first is used.
	if _, err := m.Create(ctx, "ws", routeTo("api.localhost", map[string]any{"service": "api"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "route", "site")
	to, _ := got.Spec["to"].(map[string]any)
	if fmt.Sprint(to["port"]) != "8080" || to["service"] != "api" {
		t.Fatalf("to: %+v", to)
	}
	// Nothing runs: no pod is ready to answer.
	if got.Status.State != resource.StateProgressing || got.Status.Reason != "NoReadyPods" {
		t.Fatalf("status: %+v", got.Status)
	}
	// Checking needs the router.
	if _, err := m.Act(ctx, "ws", "route", "site", "check", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("check without a router: %v", err)
	}
	svc, _ := st.Service(ctx, "ws", "api")
	if err := st.DeleteService(ctx, "ws", svc.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "route", "site"); got.Status.Reason != "NoService" || got.Status.State != resource.StateFailed {
		t.Fatalf("service gone: %+v", got.Status)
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
	if _, err := (jobKind{m}).Act(ctx, "ws", &resource.Object{Name: "backup"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
	if _, err := (jobKind{m}).Act(ctx, "ws", &resource.Object{Name: "gone"}, "runs", nil, Opts{}); err == nil {
		t.Fatal("action on a missing job")
	}
	if err := (jobKind{m}).Remove(ctx, "ws", objOf("job", "gone", nil), Opts{}); err == nil {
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
	m.Config.UseSources(m)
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
	// A secret that names no "secret/" prefix (a config) never asks.
	if err := m.checkSecrets(ctx, "ws", nil, []string{"config/web"}, runconfig.Config{}); err != nil {
		t.Fatalf("config reference: %v", err)
	}
	if err := m.checkSecrets(ctx, "ws", nil, nil, runconfig.Config{}); err != nil {
		t.Fatalf("no reference: %v", err)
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
	if err := m.checkRegistry(ctx, "ws", "alpine:3", ""); err != nil {
		t.Fatalf("no registry named: %v", err)
	}
}

func TestRouteAndJobClosedStore(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	st.Close()
	if _, err := m.List(ctx, "ws", "route", ""); err == nil {
		t.Error("route list")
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

// With the router, a route shows its HTTPS certificate; a manual one that
// capivaraflow does not have is a failure.
func TestRouteCertificateStatus(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Routes = routing.New(st, nil, quietLog())
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	r := routeTo("shop.example.com", map[string]any{"app": "shop"})
	r.Spec["tls"] = "manual"
	if _, err := m.Create(ctx, "ws", r, Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, "ws", "route", "site")
	if got.Status.State != resource.StateFailed || got.Status.Reason != "CertificateError" || statusDetails(got)["tls"] == nil {
		t.Fatalf("manual certificate: %+v", got.Status)
	}
	if _, err := m.Edit(ctx, "ws", "route", "site", resource.Object{Spec: map[string]any{"tls": "off"}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "route", "site"); got.Status.State != resource.StateReady || statusDetails(got)["tls"] == nil {
		t.Fatalf("no HTTPS: %+v", got.Status)
	}
}

// A path no request can carry is refused, not passed to a request builder
// that panics on it (the assistant runs this action with no approval).
func TestRouteCheckRefusesABrokenPath(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := st.SaveApp(ctx, domain.App{WorkspaceID: "ws", Name: "Shop", Slug: "shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ctx, "ws", []resource.Object{routeTo("shop.example.com", map[string]any{"app": "shop"})}, Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/a b", "/a\nb", "/%zz"} {
		if _, err := m.Act(ctx, "ws", "route", "site", "check", map[string]any{"path": path}, Opts{}); err == nil {
			t.Fatalf("check %q: no error", path)
		}
	}
	if _, err := m.Act(ctx, "ws", "route", "site", "check", map[string]any{"path": "/cart?x=1"}, Opts{}); err != nil {
		t.Fatalf("a good path: %v", err)
	}
}

// With the router, the check goes through it as a visitor's request would:
// a route to a service nobody answers for gets the router's own answer.
func TestRouteCheckGoesThroughTheRouter(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Routes = routing.New(st, m, quietLog())
	// Straight into the store: the service behind it is not what is checked.
	if _, err := st.SaveRoute(ctx, domain.Route{WorkspaceID: "ws", Name: "site", Host: "shop.example.com", Service: "web", Port: 80}); err != nil {
		t.Fatal(err)
	}
	m.Routes.Reload(ctx)
	res, err := m.Act(ctx, "ws", "route", "site", "check", map[string]any{"path": "/cart?x=1"}, Opts{})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if c, ok := res.(gateway.Check); !ok || c.Status == 0 || c.URL != "http://shop.example.com/cart?x=1" {
		t.Fatalf("check answer: %+v", res)
	}
	if _, err := m.Act(ctx, "ws", "route", "site", "check", map[string]any{"path": "/a b"}, Opts{}); err == nil {
		t.Fatal("a broken path passed")
	}
}
