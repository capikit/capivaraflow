package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// workloadManager is a Manager over a running orchestrator on the built-in
// engine (the test is skipped where containers cannot run).
func workloadManager(t *testing.T) *Manager {
	t.Helper()
	eng := containertest.Engine(t)
	m, st := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	orchestrator.MinReady = 300 * time.Millisecond
	t.Cleanup(func() { orchestrator.MinReady = 5 * time.Second })
	orch := orchestrator.New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	orch.Start(ctx)
	m.Orch, m.Engine = orch, eng
	return m
}

// offlineManager has an orchestrator that is never started: definitions are
// stored, nothing runs.
func offlineManager(t *testing.T) *Manager {
	t.Helper()
	m, st := setup(t)
	m.Orch = orchestrator.New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return m
}

func waitFor(t *testing.T, what string, timeout time.Duration, ok func() bool) {
	t.Helper()
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func waitState(t *testing.T, m *Manager, ws, kind, name, state string) resource.Object {
	t.Helper()
	var o resource.Object
	waitFor(t, kind+"/"+name+" "+state, 30*time.Second, func() bool {
		var err error
		o, err = m.Get(context.Background(), ws, kind, name)
		return err == nil && o.Status != nil && o.Status.State == state
	})
	return o
}

func serveSpec(extra map[string]any) map[string]any {
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "serve", "8080"}, "ports": []any{8080}}
	for k, v := range extra {
		spec[k] = v
	}
	return spec
}

func replicaNames(t *testing.T, m *Manager, ws, dep string) []string {
	t.Helper()
	pods, err := m.List(context.Background(), ws, "pod", "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range pods {
		if p.Meta != nil && p.Meta.Owner == "deployment/"+dep {
			out = append(out, p.Name)
		}
	}
	return out
}

// A pod and a deployment run, are listed with their services and pods,
// answer the actions, and go away with their services and pods.
func TestWorkloadPodAndDeploymentLifecycle(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	const ws = "ws"
	opt := Opts{UserID: "u1"}

	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "solo", Spec: serveSpec(nil)}, opt); err != nil {
		t.Fatal(err)
	}
	out, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "web", Spec: serveSpec(map[string]any{"replicas": 2})}, opt)
	if err != nil || out.Action != ActCreated {
		t.Fatalf("create deployment: %+v %v", out, err)
	}

	// Pods and deployments share their names.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "solo", Spec: serveSpec(nil)}, opt); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("deployment named like a pod: %v", err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "web", Spec: serveSpec(nil)}, opt); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("pod named like a deployment: %v", err)
	}

	waitState(t, m, ws, "pod", "solo", resource.StateReady)
	dep := waitState(t, m, ws, "deployment", "web", resource.StateReady)
	if dep.Status.Summary != "2/2 ready" || fmt.Sprint(dep.Spec["replicas"]) != "2" {
		t.Fatalf("deployment: %+v spec %v", dep.Status, dep.Spec)
	}
	if dep.Meta.CreatedBy != "u1" {
		t.Fatalf("created by: %+v", dep.Meta)
	}
	deps, err := m.List(ctx, ws, "deployment", "")
	if err != nil || len(deps) != 1 || deps[0].Name != "web" {
		t.Fatalf("deployments: %+v %v", deps, err)
	}

	// Pods: the pod and the deployment's two replicas.
	var reps []string
	waitFor(t, "two ready replicas", 30*time.Second, func() bool {
		reps = replicaNames(t, m, ws, "web")
		if len(reps) != 2 {
			return false
		}
		for _, r := range reps {
			p, err := m.Get(ctx, ws, "pod", r)
			if err != nil || p.Status.State != resource.StateReady {
				return false
			}
		}
		return true
	})
	pods, _ := m.List(ctx, ws, "pod", "")
	if len(pods) != 3 {
		t.Fatalf("pods: %+v", pods)
	}
	rep, err := m.Get(ctx, ws, "pod", reps[0])
	if err != nil || rep.Meta.Owner != "deployment/web" || rep.Status.Summary != "ready" || rep.Spec["image"] != containertest.Image {
		t.Fatalf("replica: %+v %v", rep, err)
	}
	if _, err := m.Get(ctx, ws, "pod", "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing pod: %v", err)
	}
	if _, err := m.Get(ctx, ws, "deployment", "solo"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a pod is no deployment: %v", err)
	}

	// Services.
	svcs, err := m.List(ctx, ws, "service", "")
	if err != nil || len(svcs) != 2 {
		t.Fatalf("services: %+v %v", svcs, err)
	}
	sv, err := m.Get(ctx, ws, "service", "web")
	if err != nil || sv.Spec["selector"] != "deployment/web" || sv.Status.State != resource.StateReady || sv.Meta.Owner != "deployment/web" {
		t.Fatalf("service: %+v %v", sv, err)
	}
	if !strings.Contains(sv.Status.Summary, "web:8080 (2 ready)") {
		t.Fatalf("service summary: %q", sv.Status.Summary)
	}
	if _, err := m.Get(ctx, ws, "service", "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing service: %v", err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "service", Name: "x"}, opt); err == nil {
		t.Fatal("a service was created by hand")
	}
	if _, err := m.Delete(ctx, ws, "service", "web", opt); err == nil {
		t.Fatal("a service was deleted by hand")
	}
	if err := (serviceKind{m}).Save(ctx, ws, resource.Object{}, nil, opt); err == nil {
		t.Fatal("service save")
	}
	if err := (serviceKind{m}).Remove(ctx, ws, resource.Object{}, opt); err == nil {
		t.Fatal("service remove")
	}
	if _, err := m.Act(ctx, ws, "service", "web", "port-forward", nil, opt); err == nil {
		t.Fatalf("service port-forward: %v", err)
	}
	if evs, err := m.Act(ctx, ws, "service", "web", "events", nil, opt); err != nil || evs == nil {
		t.Fatalf("service events: %v %v", evs, err)
	}
	// The test program is no HTTP server: the request reaches it and fails
	// on its answer.
	if _, err := m.Act(ctx, ws, "service", "web", "request", map[string]any{"path": "x"}, opt); err == nil || !strings.Contains(err.Error(), "request to web") {
		t.Fatalf("service request: %v", err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "request", nil, opt); err == nil {
		t.Fatal("deployment request to a non-HTTP program")
	}

	// A dry-run edit says what changes and changes nothing.
	out, err = m.Edit(ctx, ws, "deployment", "web", resource.Object{Spec: map[string]any{"replicas": 3, "image": "test/app:2"}}, Opts{DryRun: true})
	if err != nil || !out.DryRun || out.Action != ActUpdated || len(out.Changes) != 2 {
		t.Fatalf("dry run: %+v %v", out, err)
	}
	if !strings.Contains(out.Message, "would be updated") {
		t.Fatalf("dry-run message: %q", out.Message)
	}
	if d, _ := m.Get(ctx, ws, "deployment", "web"); fmt.Sprint(d.Spec["replicas"]) != "2" || d.Spec["image"] != containertest.Image {
		t.Fatalf("a dry run changed the deployment: %v", d.Spec)
	}
	// The same spec again changes nothing.
	if out, err := m.Edit(ctx, ws, "deployment", "web", resource.Object{Spec: map[string]any{"replicas": 2}}, opt); err != nil || out.Action != ActUnchanged {
		t.Fatalf("unchanged edit: %+v %v", out, err)
	}
	// A replica is changed through its deployment.
	if _, err := m.Edit(ctx, ws, "pod", reps[0], resource.Object{Spec: map[string]any{"image": "x:1"}}, opt); err == nil || !strings.Contains(err.Error(), "belongs to deployment/web") {
		t.Fatalf("edit a replica: %v", err)
	}

	// Exec, in the first ready pod, in a named replica and through the
	// replica; standard output and error both come back.
	res, err := m.Act(ctx, ws, "deployment", "web", "exec", map[string]any{"command": []any{"/bin/app", "echo", "hi"}}, opt)
	if er, ok := res.(ExecResult); err != nil || !ok || er.ExitCode != 0 || !strings.Contains(er.Output, "out: hi") || !strings.Contains(er.Output, "err line") {
		t.Fatalf("exec: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "pod", reps[1], "exec", map[string]any{"command": []string{"/bin/app", "exit"}}, opt)
	if er, ok := res.(ExecResult); err != nil || !ok || er.ExitCode != 7 || er.Pod != reps[1] {
		t.Fatalf("exec in a replica: %+v %v", res, err)
	}
	if res, err := m.Act(ctx, ws, "pod", "solo", "exec", map[string]any{"command": "true"}, opt); err == nil && res.(ExecResult).ExitCode == 0 {
		t.Fatal("a shell command ran in an image without a shell")
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "exec", map[string]any{"command": []any{"/bin/app", "echo"}, "pod": "nope"}, opt); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("exec in a missing pod: %v", err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "exec", map[string]any{"command": []any{"x"}, "bogus": 1}, opt); err == nil || !strings.Contains(err.Error(), "does not take bogus") {
		t.Fatalf("unknown argument: %v", err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "exec", nil, opt); err == nil {
		t.Fatal("exec without a command")
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "fly", nil, opt); err == nil || !strings.Contains(err.Error(), "has no action") {
		t.Fatalf("unknown action: %v", err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "shell", nil, opt); err == nil || !strings.Contains(err.Error(), "live connection") {
		t.Fatalf("shell: %v", err)
	}
	s, _ := m.workload(ctx, ws, "deployment", "web")
	if _, err := m.workloadAction(ctx, ws, "deployment", &resource.Object{Name: "web"}, "fly", nil, opt); err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("unknown action inside: %v", err)
	}
	if _, err := m.execIn(ctx, s, "", nil); err == nil {
		t.Fatal("exec of nothing")
	}

	// Logs: the action, of one replica, and FollowLogs.
	res, err = m.Act(ctx, ws, "pod", "solo", "logs", map[string]any{"tail": 5}, opt)
	if lines, ok := res.([]LogLine); err != nil || !ok || len(lines) == 0 || lines[0].Text != "listening" {
		t.Fatalf("logs: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "pod", reps[0], "logs", nil, opt)
	if lines, ok := res.([]LogLine); err != nil || !ok || len(lines) != 1 || lines[0].Pod != reps[0] {
		t.Fatalf("logs of a replica: %+v %v", res, err)
	}
	if lines, err := m.WorkloadLogs(ctx, s, "", 1); err != nil || len(lines) != 1 {
		t.Fatalf("tail 1: %+v %v", lines, err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "logs", map[string]any{"pod": "nope"}, opt); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("logs of a missing pod: %v", err)
	}
	var buf bytes.Buffer
	flushed := 0
	if err := m.FollowLogs(ctx, ws, "pod", reps[0], "", 10, false, &buf, func() { flushed++ }); err != nil || buf.String() != reps[0]+" | listening\n" || flushed != 1 {
		t.Fatalf("follow logs: %q %d %v", buf.String(), flushed, err)
	}
	buf.Reset()
	fctx, fcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	if err := m.FollowLogs(fctx, ws, "deployment", "web", "", 0, true, &buf, func() {}); err != nil || strings.Count(buf.String(), "| listening") != 2 {
		t.Fatalf("follow logs of the deployment: %q %v", buf.String(), err)
	}
	fcancel()
	if err := m.FollowLogs(ctx, ws, "deployment", "nope", "", 0, false, &buf, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("follow a missing deployment: %v", err)
	}
	if err := m.FollowLogs(ctx, ws, "deployment", "web", "nope", 0, false, &buf, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("follow a missing pod: %v", err)
	}

	// PodContainer.
	if id, err := m.PodContainer(ctx, ws, "deployment", "web", ""); err != nil || id == "" {
		t.Fatalf("pod container: %q %v", id, err)
	}
	if id, err := m.PodContainer(ctx, ws, "pod", reps[0], ""); err != nil || id == "" {
		t.Fatalf("pod container of a replica: %q %v", id, err)
	}
	if _, err := m.PodContainer(ctx, ws, "pod", "nope", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("pod container of a missing pod: %v", err)
	}

	// Events and revisions.
	if evs, err := m.Act(ctx, ws, "deployment", "web", "events", nil, opt); err != nil || evs == nil {
		t.Fatalf("events: %v %v", evs, err)
	}

	// Restart: a dry run does nothing, a restart is a new revision.
	if res, err := m.Act(ctx, ws, "deployment", "web", "restart", nil, Opts{DryRun: true}); err != nil || res.(Outcome).Action != ActUpdated {
		t.Fatalf("dry restart: %+v %v", res, err)
	}
	if revs, _ := m.Revisions(ctx, ws, "web"); len(revs) != 1 {
		t.Fatalf("a dry restart made a revision: %+v", revs)
	}
	if res, err := m.Act(ctx, ws, "deployment", "web", "restart", nil, opt); err != nil || !strings.Contains(res.(map[string]any)["message"].(string), "restarting") {
		t.Fatalf("restart: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "deployment", "web", "revisions", nil, opt)
	revs, ok := res.([]Version)
	if err != nil || !ok || len(revs) != 2 || revs[0].Number != 2 || !revs[0].Current || revs[1].Current {
		t.Fatalf("revisions: %+v %v", res, err)
	}
	// A version shows its fields as the file has them, newest first.
	if revs[1].Spec["image"] != "test/app:1" || fmt.Sprint(revs[1].Spec["replicas"]) != "2" {
		t.Fatalf("version spec: %+v", revs[1].Spec)
	}
	if !reflect.DeepEqual(revs[0].Changes, []string{"restart"}) {
		t.Fatalf("restart revision: %+v", revs[0])
	}
	if _, err := m.Act(ctx, ws, "pod", reps[0], "restart", nil, opt); err == nil || !strings.Contains(err.Error(), "belongs to deployment/web") {
		t.Fatalf("restart a replica: %v", err)
	}
	if _, err := m.Act(ctx, ws, "pod", reps[0], "events", map[string]any{}, opt); err != nil {
		t.Fatalf("events of a replica: %v", err)
	}

	// Rollback: dry, to a missing revision, then back to the first.
	if res, err := m.Act(ctx, ws, "deployment", "web", "rollback", nil, Opts{DryRun: true}); err != nil || res.(Outcome).Action != ActUpdated {
		t.Fatalf("dry rollback: %+v %v", res, err)
	}
	if _, err := m.Act(ctx, ws, "deployment", "web", "rollback", map[string]any{"revision": 99}, opt); err == nil {
		t.Fatal("rollback to a missing revision")
	}
	res, err = m.Act(ctx, ws, "deployment", "web", "rollback", map[string]any{"revision": 1}, opt)
	if err != nil || !strings.Contains(res.(map[string]any)["message"].(string), "goes back to version 1 (now version 3)") {
		t.Fatalf("rollback: %+v %v", res, err)
	}

	// Stop and start.
	if _, err := m.Act(ctx, ws, "pod", "solo", "stop", nil, opt); err != nil {
		t.Fatal(err)
	}
	stopped := waitState(t, m, ws, "pod", "solo", resource.StateStopped)
	if stopped.Spec["stopped"] != true || stopped.Status.Summary != "stopped" {
		t.Fatalf("stopped pod: %+v", stopped)
	}
	// A stopped pod is not stopped again nor restarted: it is started.
	for _, c := range []struct{ action, want string }{{"stop", "already stopped"}, {"restart", "start it instead"}} {
		if _, err := m.Act(ctx, ws, "pod", "solo", c.action, nil, opt); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s a stopped pod: %v", c.action, err)
		}
	}
	waitFor(t, "the stopped pod's service", 30*time.Second, func() bool {
		sv, _ := m.Get(ctx, ws, "service", "solo")
		return sv.Status.State == resource.StateStopped && sv.Status.Reason == "NoReadyPods"
	})
	if _, err := m.PodContainer(ctx, ws, "pod", "solo", ""); err == nil {
		t.Fatal("a container of a stopped pod")
	}
	if _, err := m.Act(ctx, ws, "pod", "solo", "start", nil, opt); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "pod", "solo", resource.StateReady)
	if _, err := m.Act(ctx, ws, "pod", "solo", "start", nil, opt); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("start a running pod: %v", err)
	}

	// A deleted replica is replaced.
	if out, err := m.Delete(ctx, ws, "pod", reps[0], opt); err != nil || out.Action != ActDeleted {
		t.Fatalf("delete a replica: %+v %v", out, err)
	}
	waitFor(t, "the replica's replacement", 30*time.Second, func() bool {
		names := replicaNames(t, m, ws, "web")
		for _, n := range names {
			if n == reps[0] {
				return false
			}
		}
		return len(names) == 2
	})
	if err := (podKind{m}).Remove(ctx, ws, resource.Object{Name: "ghost", Meta: &resource.Meta{Owner: "deployment/web"}}, opt); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove a missing replica: %v", err)
	}

	// Deleting removes the deployment, its service and its pods.
	if _, err := m.Delete(ctx, ws, "deployment", "web", Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, ws, "deployment", "web"); err != nil {
		t.Fatalf("a dry delete removed it: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "deployment", "web", opt); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, ws, "pod", "solo", opt); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, ws, "deployment", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted deployment: %v", err)
	}
	if _, err := m.Get(ctx, ws, "service", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service of a deleted deployment: %v", err)
	}
	if pods, err := m.List(ctx, ws, "pod", ""); err != nil || len(pods) != 0 {
		t.Fatalf("pods left: %+v %v", pods, err)
	}
	if err := m.removeWorkload(ctx, ws, "web"); err != nil {
		t.Fatalf("remove again: %v", err)
	}
}

// A request from inside reaches the pod's port: here a server pod of the
// system workspace on the server's network, so the test's own HTTP server
// answers.
func TestWorkloadPodRequest(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen", r.Method+" "+r.URL.Path+" "+string(body))
		if r.URL.Path == "/big" {
			w.Write(bytes.Repeat([]byte("a"), 70<<10))
			return
		}
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		io.WriteString(w, "hello")
	}))
	defer srv.Close()
	_, portText, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	ws := domain.SystemWorkspaceID
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "ports": []any{port}, "network": "host"}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "front", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "noports", Spec: map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	o := waitState(t, m, ws, "pod", "front", resource.StateReady)
	if o.Spec["network"] != "host" {
		t.Fatalf("network: %v", o.Spec)
	}

	res, err := m.Act(ctx, ws, "pod", "front", "request", map[string]any{"method": "post", "path": "hi", "body": "b"}, Opts{})
	rr, ok := res.(RequestResult)
	if err != nil || !ok || rr.Status != 200 || rr.Body != "hello" || rr.Headers["X-Seen"] != "POST /hi b" || rr.Truncated {
		t.Fatalf("request: %+v %v", res, err)
	}
	rr, err = m.Request(ctx, ws, "front", port, "", "/big", "")
	if err != nil || !rr.Truncated || len(rr.Body) != 64<<10 {
		t.Fatalf("big answer: %d %v %v", len(rr.Body), rr.Truncated, err)
	}
	rr, err = m.Request(ctx, ws, "front", 0, "GET", "/moved", "")
	if err != nil || rr.Status != http.StatusFound || rr.Headers["Location"] != "/elsewhere" {
		t.Fatalf("redirect: %+v %v", rr, err)
	}
	if _, err := m.Request(ctx, ws, "front", 0, "G T", "/", ""); err == nil {
		t.Fatal("a bad method was sent")
	}
	if _, err := m.Dial(ctx, ws, "nope", 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("dial a missing service: %v", err)
	}
	waitState(t, m, ws, "pod", "noports", resource.StateReady)
	if _, err := m.Dial(ctx, ws, "noports", 0); err == nil || !strings.Contains(err.Error(), "has no ports") {
		t.Fatalf("dial without ports: %v", err)
	}
	if svcs, _ := m.List(ctx, ws, "service", ""); len(svcs) != 1 || svcs[0].Name != "front" {
		t.Fatalf("services: %+v", svcs)
	}
}

// What a pod or deployment refuses, and what it keeps of volumes and
// networks.
func TestWorkloadSaveErrors(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	const ws = "ws"
	pod := func(extra map[string]any) resource.Object {
		spec := map[string]any{"image": containertest.Image}
		for k, v := range extra {
			spec[k] = v
		}
		return resource.Object{Kind: "pod", Name: "p", Spec: spec}
	}
	for name, tc := range map[string]struct {
		obj  resource.Object
		want string
	}{
		"missing volume":     {pod(map[string]any{"volumes": []any{"data:/data"}}), "no volume \"data\""},
		"relative mount":     {pod(map[string]any{"volumes": []any{map[string]any{"volume": "data", "path": "rel"}}}), "absolute path"},
		"volume and folder":  {pod(map[string]any{"volumes": []any{map[string]any{"volume": "data", "hostPath": "/srv", "path": "/data"}}}), "not both"},
		"missing network":    {pod(map[string]any{"network": "backnet"}), "no network \"backnet\""},
		"bad network":        {pod(map[string]any{"network": "Bad_Net!"}), "network"},
		"key without source": {pod(map[string]any{"env": map[string]any{"A": map[string]any{"key": "k"}}}), "needs a secret or a config"},
		"strategy of a pod":  {pod(map[string]any{"strategy": "recreate"}), "strategy"},
		"bad strategy":       {resource.Object{Kind: "deployment", Name: "d", Spec: map[string]any{"image": "x:1", "strategy": "sideways"}}, "strategy"},
		"unknown project":    {resource.Object{Kind: "deployment", Name: "d", Project: "nope", Spec: map[string]any{"image": "x:1"}}, "project"},
		"registry":           {resource.Object{Kind: "deployment", Name: "d", Spec: map[string]any{"image": "x:1", "registry": "hub"}}, "registry"},
		"host network":       {pod(map[string]any{"network": "host"}), "system workspace"},
		"secret env":         {pod(map[string]any{"env": map[string]any{"A": map[string]any{"secret": "db", "key": "k"}}}), "db"},
	} {
		if _, err := m.Create(ctx, ws, tc.obj, Opts{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v (want %q)", name, err, tc.want)
		}
	}
	// A dry run checks the same.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "d", Spec: map[string]any{"image": "x:1", "registry": "hub"}}, Opts{DryRun: true}); err == nil {
		t.Error("dry run with a registry and no connections")
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "d", Spec: map[string]any{"image": "x:1", "replicas": 99}}, Opts{DryRun: true}); err == nil {
		t.Error("dry run with 99 replicas")
	}
	out, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "d", Spec: map[string]any{"image": "x:1"}}, Opts{DryRun: true})
	if err != nil || out.Action != ActCreated || !out.DryRun {
		t.Fatalf("dry create: %+v %v", out, err)
	}
	if _, err := m.Get(ctx, ws, "deployment", "d"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a dry run created it: %v", err)
	}

	// With the volume and network made first, a stopped pod keeps them.
	for _, o := range []resource.Object{{Kind: "volume", Name: "data"}, {Kind: "network", Name: "backnet"}} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	spec := map[string]any{"volumes": []any{"data:/data:ro"}, "network": "backnet", "stopped": true, "restart": "never",
		"env": map[string]any{"A": "1"}, "files": []any{map[string]any{"path": "/etc/x", "content": "x"}},
		"health": map[string]any{"readiness": map[string]any{"type": "tcp", "port": 8080}}, "ports": []any{map[string]any{"port": 8080, "name": "http"}}}
	if _, err := m.Create(ctx, ws, pod(spec), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, ws, "pod", "p")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Spec["volumes"], []any{"data:/data:ro"}) || got.Spec["network"] != "backnet" || got.Spec["restart"] != "never" || got.Status.State != resource.StateStopped {
		t.Fatalf("pod: %+v %+v", got.Spec, got.Status)
	}
	if h, ok := got.Spec["health"].(map[string]any); !ok || h["readiness"] == nil {
		t.Fatalf("health: %v", got.Spec["health"])
	}
	list, err := m.List(ctx, ws, "pod", "")
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Spec["volumes"], []any{"data:/data:ro"}) {
		t.Fatalf("pod list: %+v %v", list, err)
	}
	// A deployment with the same parts.
	dspec := map[string]any{"image": containertest.Image, "volumes": []any{"data:/data"}, "replicas": 0, "strategy": "recreate", "progressDeadlineSec": 60, "autoRollback": false}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "d", Spec: dspec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	d, _ := m.Get(ctx, ws, "deployment", "d")
	if d.Status.State != resource.StateStopped || d.Status.Summary != "0 replicas" || d.Spec["strategy"] != "recreate" || d.Spec["autoRollback"] != false {
		t.Fatalf("deployment: %+v %+v", d.Spec, d.Status)
	}
	// A pod saved over one with an owner is refused.
	if err := (podKind{m}).Save(ctx, ws, resource.Object{Name: "x"}, &resource.Object{Meta: &resource.Meta{Owner: "deployment/d"}}, Opts{}); err == nil {
		t.Fatal("saved a deployment's pod")
	}
	// Engine-less: logs and containers are unavailable.
	if _, err := m.Act(ctx, ws, "pod", "p", "logs", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("logs without an engine: %v", err)
	}
	if _, err := m.PodContainer(ctx, ws, "pod", "p", "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("pod container without an engine: %v", err)
	}
	if err := m.FollowLogs(ctx, ws, "pod", "p", "", 0, false, io.Discard, func() {}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("follow without an engine: %v", err)
	}
	if _, err := m.Dial(ctx, ws, "p", 0); err == nil {
		t.Fatal("dial a pod that is not running")
	}
	if _, err := m.Act(ctx, ws, "deployment", "d", "rollback", nil, Opts{}); err == nil {
		t.Fatal("rollback with one revision")
	}
}

// Without containers the kinds list nothing and refuse the rest.
func TestWorkloadWithoutContainers(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	for _, kind := range []string{"pod", "deployment", "service"} {
		if list, err := m.List(ctx, "ws", kind, ""); err != nil || len(list) != 0 {
			t.Errorf("%s list: %v %v", kind, list, err)
		}
		if _, err := m.Get(ctx, "ws", kind, "x"); !errors.Is(err, ErrUnavailable) && !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s get: %v", kind, err)
		}
	}
	if _, err := (podKind{m}).Get(ctx, "ws", "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("pod get: %v", err)
	}
	if _, err := (serviceKind{m}).Get(ctx, "ws", "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("service get: %v", err)
	}
	if err := m.saveWorkload(ctx, "ws", "", resource.Object{Name: "x"}, nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("save: %v", err)
	}
	if err := m.removeWorkload(ctx, "ws", "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("remove: %v", err)
	}
	if _, err := m.Dial(ctx, "ws", "x", 0); !errors.Is(err, ErrUnavailable) {
		t.Errorf("dial: %v", err)
	}
	if _, err := m.Request(ctx, "ws", "x", 0, "", "", ""); err == nil {
		t.Error("request")
	}
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "deployment", Name: "x", Spec: map[string]any{"image": "x:1"}}, Opts{}); err == nil {
		t.Error("create")
	}
}

func TestWorkloadStatusReasons(t *testing.T) {
	pod := domain.Service{Kind: domain.KindPod}
	dep := domain.Service{}
	for name, tc := range map[string]struct {
		s                      domain.Service
		st                     domain.ServiceStatus
		state, reason, summary string
		msg                    string
	}{
		"stopped":        {domain.Service{Stopped: true}, domain.ServiceStatus{}, resource.StateStopped, "", "stopped", ""},
		"zero replicas":  {dep, domain.ServiceStatus{Desired: 0}, resource.StateStopped, "", "0 replicas", ""},
		"pod ended":      {domain.Service{Kind: domain.KindPod, Stopped: true}, domain.ServiceStatus{Replicas: []domain.ServiceReplica{{State: "exited", ExitCode: 3}}}, resource.StateStopped, "", "ended (exit 3)", ""},
		"pod stopped":    {domain.Service{Kind: domain.KindPod, Stopped: true}, domain.ServiceStatus{Replicas: []domain.ServiceReplica{{State: "running"}}}, resource.StateStopped, "", "stopped", ""},
		"rollout failed": {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Rollout: &domain.RolloutStatus{State: "failed", Reason: "deadline"}}, resource.StateFailed, "RolloutFailed", "2/2 ready", "deadline"},
		"rolled back": {dep, domain.ServiceStatus{Desired: 1, Rollout: &domain.RolloutStatus{State: "rolled-back", Reason: "crash", RestoredFrom: 4}},
			resource.StateFailed, "RolledBack", "0/1 ready", "the update failed (crash) and went back to version 4"},
		"ready":          {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Rollout: &domain.RolloutStatus{State: "complete"}}, resource.StateReady, "", "2/2 ready", ""},
		"error":          {pod, domain.ServiceStatus{Desired: 1, LastError: "pull access denied"}, resource.StateFailed, "ImageError", "0/1 ready", "pull access denied"},
		"error, some up": {dep, domain.ServiceStatus{Desired: 2, Ready: 1, LastError: "exited with 1"}, resource.StateProgressing, "CrashLoop", "1/2 ready", "exited with 1"},
		"starting":       {dep, domain.ServiceStatus{Desired: 2}, resource.StateProgressing, "Starting", "0/2 ready", ""},
		"updating":       {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Updating: true}, resource.StateProgressing, "Updating", "2/2 ready", ""},
	} {
		got := workloadStatus(tc.s, tc.st)
		if got.State != tc.state || got.Reason != tc.reason || got.Summary != tc.summary || got.Message != tc.msg {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestWorkloadErrorReason(t *testing.T) {
	for msg, want := range map[string]string{
		"pull access denied":        "ImageError",
		"manifest unknown":          "ImageError",
		"no such Image":             "ImageError",
		"secret db is missing":      "ConfigError",
		"config web has no key":     "ConfigError",
		"over the workspace quota":  "QuotaExceeded",
		"memory limit":              "QuotaExceeded",
		"exited with code 1":        "CrashLoop",
		"it crashed":                "CrashLoop",
		"something else went wrong": "Error",
		"":                          "Error",
	} {
		if got := errorReason(msg); got != want {
			t.Errorf("%q: %s, want %s", msg, got, want)
		}
	}
}

// A container part goes out to the spec and back unchanged, through its
// short forms ("data:/data:ro", a value for a plain variable).
func TestWorkloadContainerRoundTrip(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "system", resource.Object{Kind: "volume", Name: "data"}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "system", resource.Object{Kind: "network", Name: "backnet"}, Opts{}); err != nil {
		t.Fatal(err)
	}
	ref := domain.VolumeDisk("system", "data")
	env := map[string]string{"PLAIN": "v"}
	secretEnv := map[string]domain.SecretRef{"PASS": {Secret: "db", Key: "pw"}, "MODE": {Config: "web", Key: "mode"}}
	files := []domain.ConfigFile{{Path: "/etc/a", Content: "x", Mode: "0600"}, {Path: "/etc/b", Secret: "db", Key: "pw"}}
	vols := []domain.ServiceVolume{{Source: ref, Target: "/data", ReadOnly: true}, {Source: "/srv/www", Target: "/www"}}
	lc := domain.Lifecycle{StopSignal: "SIGINT", StopTimeoutSec: 5, LogMaxSizeMB: 2, LogMaxFiles: 3}
	c := containerOut("img:1", "hub", []string{"a", "b"}, env, secretEnv, files, vols, "backnet", 64, 0.5, lc, map[string]string{ref: "data"})

	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"PLAIN":"v"`, `"volumes":["data:/data:ro","/srv/www:/www"]`, `"network":"backnet"`, `"PASS":{"secret":"db","key":"pw"}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", b, want)
		}
	}
	var back resource.Container
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, c) {
		t.Fatalf("JSON round trip:\n%+v\n%+v", back, c)
	}
	p, err := m.containerIn(ctx, "system", back)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.env, env) || !reflect.DeepEqual(p.secretEnv, secretEnv) || !reflect.DeepEqual(p.files, files) ||
		!reflect.DeepEqual(p.vols, vols) || p.network != "backnet" || p.lifecycle != lc {
		t.Fatalf("back in: %+v", p)
	}

	// The default network is left out; a volume not known by its folder
	// keeps the folder's name.
	c = containerOut("img:1", "", nil, nil, nil, nil, []domain.ServiceVolume{{Source: "gone", Target: "/g"}}, domain.NetworkDefault, 0, 0, domain.Lifecycle{}, nil)
	if c.Network != "" || c.Env != nil || c.Volumes[0].Volume != "gone" {
		t.Fatalf("defaults: %+v", c)
	}
	p, err = m.containerIn(ctx, "system", resource.Container{Network: "none"})
	if err != nil || p.network != domain.NetworkNone || p.env != nil {
		t.Fatalf("no network: %+v %v", p, err)
	}

	// Probes.
	if healthOut(nil) != nil || probeIn(nil) != nil || probeOut(nil) != nil {
		t.Fatal("nil probes")
	}
	pr := &domain.Probe{Type: "http", Path: "/h", Port: 80, Command: []string{"x"}, InitialDelaySec: 1, PeriodSec: 2, TimeoutSec: 3, FailureThreshold: 4}
	h := healthOut(&domain.ServiceHealth{Liveness: pr})
	if h.Startup != nil || !reflect.DeepEqual(probeIn(h.Liveness), pr) {
		t.Fatalf("probe round trip: %+v", h.Liveness)
	}
}

func TestWorkloadArgsAndBuffer(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want []string
	}{
		{[]string{"a", "b"}, []string{"a", "b"}},
		{[]any{"a", 1}, []string{"a", "1"}},
		{"echo hi", []string{"sh", "-c", "echo hi"}},
		{"", nil},
		{42, nil},
		{nil, nil},
	} {
		if got := argStrings(map[string]any{"c": tc.v}, "c"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: %v", tc.v, got)
		}
	}
	var b limitedBuffer
	big := bytes.Repeat([]byte("x"), 200<<10)
	for range 2 {
		if n, err := b.Write(big); n != len(big) || err != nil {
			t.Fatal(n, err)
		}
	}
	b.Write([]byte("more"))
	if b.Len() != 256<<10 || len(b.String()) != 256<<10 {
		t.Fatalf("kept %d bytes", b.Len())
	}
	// io.Copy from a file goes through Write too, and keeps to the limit.
	var c limitedBuffer
	f, _ := os.CreateTemp(t.TempDir(), "big")
	f.Write(bytes.Repeat([]byte("y"), 1<<20))
	f.Seek(0, 0)
	io.Copy(&c, f)
	f.Close()
	if c.Len() != 256<<10 {
		t.Fatalf("io.Copy kept %d bytes", c.Len())
	}
}

// A replica that runs and fails its readiness check is listed with the
// check as its reason, and is still the one a terminal reaches; a pod that
// never ran has no logs.
func TestWorkloadDeploymentUnreadyReplica(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	const ws = "ws"
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "serve", "8080"},
		"health": map[string]any{"readiness": map[string]any{"command": []any{"/bin/app", "exists", "/nope"}, "periodSec": 1}}}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "deployment", Name: "slow", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "an unready replica", 30*time.Second, func() bool {
		pods, _ := m.List(ctx, ws, "pod", "")
		return len(pods) == 1 && pods[0].Status.State == resource.StateProgressing && pods[0].Status.Reason == "Unready"
	})
	if id, err := m.PodContainer(ctx, ws, "deployment", "slow", ""); err != nil || id == "" {
		t.Fatalf("container of a running, unready replica: %q %v", id, err)
	}

	if _, err := m.Create(ctx, ws, resource.Object{Kind: "pod", Name: "idle", Spec: map[string]any{"image": containertest.Image, "stopped": true}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, ws, "pod", "idle", "logs", nil, Opts{})
	if lines, ok := res.([]LogLine); err != nil || !ok || lines == nil || len(lines) != 0 {
		t.Fatalf("logs of a pod that never ran: %#v %v", res, err)
	}
	if _, err := m.workloadAction(ctx, ws, "pod", &resource.Object{Name: "nope"}, "logs", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("action on a missing pod: %v", err)
	}
	// A dry run checks the secrets a pod would read.
	if _, err := m.Edit(ctx, ws, "pod", "idle", resource.Object{Spec: map[string]any{"env": map[string]any{"A": map[string]any{"secret": "db", "key": "k"}}}}, Opts{DryRun: true}); err == nil {
		t.Fatal("dry run with a new secret")
	}
}

// When the database fails, the kinds say so instead of listing nothing.
func TestWorkloadStoreErrors(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	m.Store.Close()
	for _, kind := range []string{"pod", "deployment", "service"} {
		if _, err := m.List(ctx, "ws", kind, ""); err == nil {
			t.Errorf("%s list on a closed store", kind)
		}
	}
	if _, err := (podKind{m}).Get(ctx, "ws", "x"); err == nil {
		t.Error("pod get on a closed store")
	}
	if names := m.Supply().VolumeNames(ctx, "ws"); len(names) != 0 {
		t.Errorf("volume names: %v", names)
	}
	if _, err := m.containerIn(ctx, "ws", resource.Container{Volumes: []resource.Mount{{Volume: "data", Path: "/data"}}}); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("volume on a closed store: %v", err)
	}
	if _, err := m.containerIn(ctx, "ws", resource.Container{Network: "backnet"}); err == nil {
		t.Error("network on a closed store")
	}
}

// A version names who made it.
func TestVersionsNameTheirAuthor(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	u := &domain.User{Email: "ana@example.test", Name: "Ana"}
	if err := m.Store.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "deployment", Name: "web", Spec: serveSpec(nil)}, Opts{UserID: u.ID}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, "ws", "deployment", "web", "revisions", nil, Opts{})
	revs, _ := res.([]Version)
	if err != nil || len(revs) != 1 || revs[0].By != "Ana" || !revs[0].Current {
		t.Fatalf("versions: %+v %v", res, err)
	}
}
