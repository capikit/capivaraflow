package infra

import (
	"bytes"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/workload"
	"context"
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
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "serve", "8080"}, "port": []any{8080}}
	for k, v := range extra {
		spec[k] = v
	}
	return spec
}

// replicas are the copies of a container, as its status has them.
func replicas(t *testing.T, m *Manager, ws, name string) []domain.ServiceReplica {
	t.Helper()
	o, err := m.Get(context.Background(), ws, "container", name)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := o.Status.Details.(domain.ServiceStatus)
	return st.Replicas
}

// Containers run, are listed with their services and copies, answer the
// actions, and go away with their services and copies.
func TestWorkloadLifecycle(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	const ws = "ws"
	opt := Opts{UserID: "u1"}

	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "solo", Spec: serveSpec(nil)}, opt); err != nil {
		t.Fatal(err)
	}
	out, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "web", Spec: serveSpec(map[string]any{"copies": 2})}, opt)
	if err != nil || out.Action != ActCreated {
		t.Fatalf("create container: %+v %v", out, err)
	}

	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "solo", Spec: serveSpec(nil)}, opt); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a name in use: %v", err)
	}

	waitState(t, m, ws, "container", "solo", resource.StateReady)
	dep := waitState(t, m, ws, "container", "web", resource.StateReady)
	if dep.Status.Summary != "2/2 ready" || fmt.Sprint(dep.Spec["copies"]) != "2" {
		t.Fatalf("container: %+v spec %v", dep.Status, dep.Spec)
	}
	if dep.Meta.CreatedBy != "u1" {
		t.Fatalf("created by: %+v", dep.Meta)
	}
	deps, err := m.List(ctx, ws, "container", "")
	if err != nil || len(deps) != 2 || deps[0].Name != "solo" || deps[1].Name != "web" {
		t.Fatalf("containers: %+v %v", deps, err)
	}

	// Its two copies.
	var reps []string
	waitFor(t, "two ready replicas", 30*time.Second, func() bool {
		reps = nil
		for _, r := range replicas(t, m, ws, "web") {
			if r.Ready {
				reps = append(reps, r.Name)
			}
		}
		return len(reps) == 2
	})
	// A copy is no container of its own.
	for _, name := range []string{"nope", reps[0]} {
		if _, err := m.Get(ctx, ws, "container", name); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// Services.
	svcs, err := m.List(ctx, ws, "service", "")
	if err != nil || len(svcs) != 2 {
		t.Fatalf("services: %+v %v", svcs, err)
	}
	sv, err := m.Get(ctx, ws, "service", "web")
	if err != nil || sv.Spec["selector"] != "container/web" || sv.Status.State != resource.StateReady || sv.Meta.Owner != "container/web" {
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
	if err := m.Workloads().Services().Save(ctx, ws, resource.Object{}, nil, opt); err == nil {
		t.Fatal("service save")
	}
	if err := m.Workloads().Services().Remove(ctx, ws, resource.Object{}, opt); err == nil {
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
	if _, err := m.Act(ctx, ws, "container", "web", "request", nil, opt); err == nil {
		t.Fatal("container request to a non-HTTP program")
	}

	// A dry-run edit says what changes and changes nothing.
	out, err = m.Edit(ctx, ws, "container", "web", resource.Object{Spec: map[string]any{"copies": 3, "image": "test/app:2"}}, Opts{DryRun: true})
	if err != nil || !out.DryRun || out.Action != ActUpdated || len(out.Changes) != 2 {
		t.Fatalf("dry run: %+v %v", out, err)
	}
	if !strings.Contains(out.Message, "would be updated") {
		t.Fatalf("dry-run message: %q", out.Message)
	}
	if d, _ := m.Get(ctx, ws, "container", "web"); fmt.Sprint(d.Spec["copies"]) != "2" || d.Spec["image"] != containertest.Image {
		t.Fatalf("a dry run changed the container: %v", d.Spec)
	}
	// The same spec again changes nothing.
	if out, err := m.Edit(ctx, ws, "container", "web", resource.Object{Spec: map[string]any{"copies": 2}}, opt); err != nil || out.Action != ActUnchanged {
		t.Fatalf("unchanged edit: %+v %v", out, err)
	}
	// Exec, in the first ready copy and in a named one; standard output and error both come back.
	res, err := m.Act(ctx, ws, "container", "web", "exec", map[string]any{"command": []any{"/bin/app", "echo", "hi"}}, opt)
	if er, ok := res.(workload.ExecResult); err != nil || !ok || er.ExitCode != 0 || !strings.Contains(er.Output, "out: hi") || !strings.Contains(er.Output, "err line") {
		t.Fatalf("exec: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "container", "web", "exec", map[string]any{"command": []string{"/bin/app", "exit"}, "copy": reps[1]}, opt)
	if er, ok := res.(workload.ExecResult); err != nil || !ok || er.ExitCode != 7 || er.Copy != reps[1] {
		t.Fatalf("exec in a replica: %+v %v", res, err)
	}
	if res, err := m.Act(ctx, ws, "container", "solo", "exec", map[string]any{"command": "true"}, opt); err == nil && res.(workload.ExecResult).ExitCode == 0 {
		t.Fatal("a shell command ran in an image without a shell")
	}
	if _, err := m.Act(ctx, ws, "container", "web", "exec", map[string]any{"command": []any{"/bin/app", "echo"}, "copy": "nope"}, opt); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("exec in a missing copy: %v", err)
	}
	if _, err := m.Act(ctx, ws, "container", "web", "exec", map[string]any{"command": []any{"x"}, "bogus": 1}, opt); err == nil || !strings.Contains(err.Error(), "does not take bogus") {
		t.Fatalf("unknown argument: %v", err)
	}
	if _, err := m.Act(ctx, ws, "container", "web", "exec", nil, opt); err == nil {
		t.Fatal("exec without a command")
	}
	if _, err := m.Act(ctx, ws, "container", "web", "fly", nil, opt); err == nil || !strings.Contains(err.Error(), "has no action") {
		t.Fatalf("unknown action: %v", err)
	}
	if _, err := m.Act(ctx, ws, "container", "web", "shell", nil, opt); err == nil || !strings.Contains(err.Error(), "live connection") {
		t.Fatalf("shell: %v", err)
	}
	if _, err := m.Workloads().Containers().(desk.Actor).Act(ctx, ws, &resource.Object{Name: "web"}, "fly", nil, opt); err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("unknown action inside: %v", err)
	}
	if _, err := m.Workloads().Containers().(desk.Actor).Act(ctx, ws, &resource.Object{Name: "web"}, "exec", nil, opt); err == nil {
		t.Fatal("exec of nothing")
	}

	// Logs: the action, of one replica, and FollowLogs.
	res, err = m.Act(ctx, ws, "container", "solo", "logs", map[string]any{"tail": 5}, opt)
	if lines, ok := res.([]workload.LogLine); err != nil || !ok || len(lines) == 0 || lines[0].Text != "listening" {
		t.Fatalf("logs: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "container", "web", "logs", map[string]any{"copy": reps[0]}, opt)
	if lines, ok := res.([]workload.LogLine); err != nil || !ok || len(lines) != 1 || lines[0].Copy != reps[0] {
		t.Fatalf("logs of a replica: %+v %v", res, err)
	}
	s, err := m.Store.Service(ctx, ws, "web")
	if err != nil {
		t.Fatal(err)
	}
	if lines, err := m.Workloads().WorkloadLogs(ctx, s, "", 1); err != nil || len(lines) != 1 {
		t.Fatalf("tail 1: %+v %v", lines, err)
	}
	if _, err := m.Act(ctx, ws, "container", "web", "logs", map[string]any{"copy": "nope"}, opt); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("logs of a missing copy: %v", err)
	}
	var buf bytes.Buffer
	flushed := 0
	if err := m.Workloads().FollowLogs(ctx, ws, "web", workload.LogView{Which: reps[0], Tail: 10}, &buf, func() { flushed++ }); err != nil || buf.String() != reps[0]+" | listening\n" || flushed != 1 {
		t.Fatalf("follow logs: %q %d %v", buf.String(), flushed, err)
	}
	buf.Reset()
	fctx, fcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	if err := m.Workloads().FollowLogs(fctx, ws, "web", workload.LogView{Follow: true}, &buf, func() {}); err != nil || strings.Count(buf.String(), "| listening") != 2 {
		t.Fatalf("follow logs of the container: %q %v", buf.String(), err)
	}
	fcancel()
	if err := m.Workloads().FollowLogs(ctx, ws, "nope", workload.LogView{}, &buf, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("follow a missing container: %v", err)
	}
	if err := m.Workloads().FollowLogs(ctx, ws, "web", workload.LogView{Which: "nope"}, &buf, func() {}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("follow a missing copy: %v", err)
	}

	// CopyContainer.
	if id, err := m.Workloads().CopyContainer(ctx, ws, "web", ""); err != nil || id == "" {
		t.Fatalf("copy container: %q %v", id, err)
	}
	if id, err := m.Workloads().CopyContainer(ctx, ws, "web", reps[0]); err != nil || id == "" {
		t.Fatalf("a named copy: %q %v", id, err)
	}
	if _, err := m.Workloads().CopyContainer(ctx, ws, "nope", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("copy container of a missing copy: %v", err)
	}

	// Events and revisions.
	if evs, err := m.Act(ctx, ws, "container", "web", "events", nil, opt); err != nil || evs == nil {
		t.Fatalf("events: %v %v", evs, err)
	}

	// Restart: a dry run does nothing, a restart is a new revision.
	if res, err := m.Act(ctx, ws, "container", "web", "restart", nil, Opts{DryRun: true}); err != nil || res.(Outcome).Action != ActUpdated {
		t.Fatalf("dry restart: %+v %v", res, err)
	}
	if revs, _ := m.Workloads().Revisions(ctx, ws, "web"); len(revs) != 1 {
		t.Fatalf("a dry restart made a revision: %+v", revs)
	}
	if res, err := m.Act(ctx, ws, "container", "web", "restart", nil, opt); err != nil || !strings.Contains(res.(map[string]any)["message"].(string), "restarting") {
		t.Fatalf("restart: %+v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "container", "web", "revisions", nil, opt)
	revs, ok := res.([]workload.Version)
	if err != nil || !ok || len(revs) != 2 || revs[0].Number != 2 || !revs[0].Current || revs[1].Current {
		t.Fatalf("revisions: %+v %v", res, err)
	}
	// A version shows its fields as the file has them, newest first.
	if revs[1].Spec["image"] != "test/app:1" || fmt.Sprint(revs[1].Spec["copies"]) != "2" {
		t.Fatalf("version spec: %+v", revs[1].Spec)
	}
	if !reflect.DeepEqual(revs[0].Changes, []string{"restart"}) {
		t.Fatalf("restart revision: %+v", revs[0])
	}
	if _, err := m.Act(ctx, ws, "container", "web", "events", map[string]any{}, opt); err != nil {
		t.Fatalf("events of a replica: %v", err)
	}

	// Rollback: dry, to a missing revision, then back to the first.
	ran, _ := m.Workloads().Revisions(ctx, ws, "web")
	if res, err := m.Act(ctx, ws, "container", "web", "rollback", nil, Opts{DryRun: true}); err != nil || res.(Outcome).Action != ActUpdated {
		t.Fatalf("dry rollback: %+v %v", res, err)
	}
	if _, err := m.Act(ctx, ws, "container", "web", "rollback", map[string]any{"revision": 99}, opt); err == nil {
		t.Fatal("rollback to a missing revision")
	}
	res, err = m.Act(ctx, ws, "container", "web", "rollback", map[string]any{"revision": 1}, opt)
	if err != nil || !strings.Contains(res.(map[string]any)["message"].(string), "goes back to version 1 (now version 3)") {
		t.Fatalf("rollback: %+v %v", res, err)
	}
	// With the image that version ran.
	if now, _ := m.Workloads().Revisions(ctx, ws, "web"); ran[1].Number != 1 || ran[1].ImageID == "" || now[0].ImageID != ran[1].ImageID {
		t.Fatalf("version 1 ran %q, version 3 runs %q", ran[1].ImageID, now[0].ImageID)
	}

	// Stop and start.
	if _, err := m.Act(ctx, ws, "container", "solo", "stop", nil, opt); err != nil {
		t.Fatal(err)
	}
	stopped := waitState(t, m, ws, "container", "solo", resource.StateStopped)
	if stopped.Spec["stopped"] != true || stopped.Status.Summary != "stopped" {
		t.Fatalf("stopped copy: %+v", stopped)
	}
	// A stopped copy is not stopped again nor restarted: it is started.
	for _, c := range []struct{ action, want string }{{"stop", "already turned off"}, {"restart", "start it instead"}} {
		if _, err := m.Act(ctx, ws, "container", "solo", c.action, nil, opt); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s a stopped copy: %v", c.action, err)
		}
	}
	waitFor(t, "the stopped copy's service", 30*time.Second, func() bool {
		sv, _ := m.Get(ctx, ws, "service", "solo")
		return sv.Status.State == resource.StateStopped && sv.Status.Reason == "NoReadyCopies"
	})
	if _, err := m.Workloads().CopyContainer(ctx, ws, "solo", ""); err == nil {
		t.Fatal("a container of a stopped copy")
	}
	if _, err := m.Act(ctx, ws, "container", "solo", "start", nil, opt); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "container", "solo", resource.StateReady)
	if _, err := m.Act(ctx, ws, "container", "solo", "start", nil, opt); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("start a running copy: %v", err)
	}

	// Deleting removes the container, its service and its copies.
	if _, err := m.Delete(ctx, ws, "container", "web", Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, ws, "container", "web"); err != nil {
		t.Fatalf("a dry delete removed it: %v", err)
	}
	if _, err := m.Delete(ctx, ws, "container", "web", opt); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, ws, "container", "solo", opt); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, ws, "container", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted container: %v", err)
	}
	if _, err := m.Get(ctx, ws, "service", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service of a deleted container: %v", err)
	}
	if copies, err := m.List(ctx, ws, "container", ""); err != nil || len(copies) != 0 {
		t.Fatalf("copies left: %+v %v", copies, err)
	}
	if err := m.Workloads().Containers().Remove(ctx, ws, resource.Object{Name: "web"}, opt); err != nil {
		t.Fatalf("remove again: %v", err)
	}
}

// A request from inside reaches the copy's port: here a server copy of the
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
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}, "port": []any{port}, "network": "host"}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "front", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "noports", Spec: map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "trap", "15", "0"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	o := waitState(t, m, ws, "container", "front", resource.StateReady)
	if o.Spec["network"] != "host" {
		t.Fatalf("network: %v", o.Spec)
	}

	res, err := m.Act(ctx, ws, "container", "front", "request", map[string]any{"method": "post", "path": "hi", "body": "b"}, Opts{})
	rr, ok := res.(workload.RequestResult)
	if err != nil || !ok || rr.Status != 200 || rr.Body != "hello" || rr.Headers["X-Seen"] != "POST /hi b" || rr.Truncated {
		t.Fatalf("request: %+v %v", res, err)
	}
	rr, err = m.Workloads().Request(ctx, ws, "front", port, "", "/big", "")
	if err != nil || !rr.Truncated || len(rr.Body) != 64<<10 {
		t.Fatalf("big answer: %d %v %v", len(rr.Body), rr.Truncated, err)
	}
	rr, err = m.Workloads().Request(ctx, ws, "front", 0, "GET", "/moved", "")
	if err != nil || rr.Status != http.StatusFound || rr.Headers["Location"] != "/elsewhere" {
		t.Fatalf("redirect: %+v %v", rr, err)
	}
	if _, err := m.Workloads().Request(ctx, ws, "front", 0, "G T", "/", ""); err == nil {
		t.Fatal("a bad method was sent")
	}
	if _, err := m.Workloads().Dial(ctx, ws, "nope", 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("dial a missing service: %v", err)
	}
	waitState(t, m, ws, "container", "noports", resource.StateReady)
	if _, err := m.Workloads().Dial(ctx, ws, "noports", 0); err == nil || !strings.Contains(err.Error(), "has no ports") {
		t.Fatalf("dial without ports: %v", err)
	}
	if svcs, _ := m.List(ctx, ws, "service", ""); len(svcs) != 1 || svcs[0].Name != "front" {
		t.Fatalf("services: %+v", svcs)
	}
}

// What a container refuses, and what it keeps of volumes and
// networks.
func TestWorkloadSaveErrors(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	const ws = "ws"
	copy := func(extra map[string]any) resource.Object {
		spec := map[string]any{"image": containertest.Image}
		for k, v := range extra {
			spec[k] = v
		}
		return resource.Object{Kind: "container", Name: "p", Spec: spec}
	}
	for name, tc := range map[string]struct {
		obj  resource.Object
		want string
	}{
		"volume unnamed":     {resource.Object{Kind: "job", Name: "j", Spec: map[string]any{"image": "x:1", "volumes": []any{"/data"}}}, "/data: say which volume, like data:/data"},
		"missing volume":     {copy(map[string]any{"volumes": []any{"data:/data"}}), "no volume \"data\""},
		"relative mount":     {copy(map[string]any{"volumes": []any{map[string]any{"volume": "data", "path": "rel"}}}), "absolute path"},
		"volume and folder":  {copy(map[string]any{"volumes": []any{map[string]any{"volume": "data", "hostPath": "/srv", "path": "/data"}}}), "not both"},
		"missing network":    {copy(map[string]any{"network": "backnet"}), "no network \"backnet\""},
		"bad network":        {copy(map[string]any{"network": "Bad_Net!"}), "network"},
		"key without source": {copy(map[string]any{"env": map[string]any{"A": map[string]any{"key": "k"}}}), "needs a secret or a config"},
		"several that end":   {copy(map[string]any{"restart": "never", "copies": 2}), "restart"},
		"bad strategy":       {resource.Object{Kind: "container", Name: "d", Spec: map[string]any{"image": "x:1", "strategy": "sideways"}}, "strategy"},
		"unknown project":    {resource.Object{Kind: "container", Name: "d", Project: "nope", Spec: map[string]any{"image": "x:1"}}, "project"},
		"registry":           {resource.Object{Kind: "container", Name: "d", Spec: map[string]any{"image": "x:1", "registry": "hub"}}, "registry"},
		"host network":       {copy(map[string]any{"network": "host"}), "system workspace"},
		"secret env":         {copy(map[string]any{"env": map[string]any{"A": map[string]any{"secret": "db", "key": "k"}}}), "db"},
	} {
		if _, err := m.Create(ctx, ws, tc.obj, Opts{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v (want %q)", name, err, tc.want)
		}
	}
	// A dry run checks the same.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "d", Spec: map[string]any{"image": "x:1", "registry": "hub"}}, Opts{DryRun: true}); err == nil {
		t.Error("dry run with a registry and no connections")
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "d", Spec: map[string]any{"image": "x:1", "copies": 99}}, Opts{DryRun: true}); err == nil {
		t.Error("dry run with 99 replicas")
	}
	out, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "d", Spec: map[string]any{"image": "x:1"}}, Opts{DryRun: true})
	if err != nil || out.Action != ActCreated || !out.DryRun {
		t.Fatalf("dry create: %+v %v", out, err)
	}
	if _, err := m.Get(ctx, ws, "container", "d"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a dry run created it: %v", err)
	}

	// With the volume and network made first, a stopped copy keeps them.
	for _, o := range []resource.Object{{Kind: "volume", Name: "data"}, {Kind: "network", Name: "backnet"}} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	spec := map[string]any{"volumes": []any{"data:/data:ro"}, "network": "backnet", "stopped": true, "restart": "never",
		"env": map[string]any{"A": "1"}, "files": []any{map[string]any{"path": "/etc/x", "content": "x"}},
		"health": map[string]any{"readiness": map[string]any{"type": "tcp", "port": 8080}}, "port": []any{map[string]any{"port": 8080, "name": "http"}}}
	if _, err := m.Create(ctx, ws, copy(spec), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, ws, "container", "p")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Spec["volumes"], []any{"data:/data:ro"}) || got.Spec["network"] != "backnet" || got.Spec["restart"] != "never" || got.Status.State != resource.StateStopped {
		t.Fatalf("copy: %+v %+v", got.Spec, got.Status)
	}
	if h, ok := got.Spec["health"].(map[string]any); !ok || h["readiness"] == nil {
		t.Fatalf("health: %v", got.Spec["health"])
	}
	list, err := m.List(ctx, ws, "container", "")
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Spec["volumes"], []any{"data:/data:ro"}) {
		t.Fatalf("copy list: %+v %v", list, err)
	}
	// A container with the same parts.
	dspec := map[string]any{"image": containertest.Image, "volumes": []any{"data:/data"}, "copies": 0, "strategy": "recreate", "progressDeadlineSec": 60, "autoRollback": false}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "d", Spec: dspec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	d, _ := m.Get(ctx, ws, "container", "d")
	if d.Status.State != resource.StateStopped || d.Status.Summary != "0 copies" || d.Spec["strategy"] != "recreate" || d.Spec["autoRollback"] != false {
		t.Fatalf("container: %+v %+v", d.Spec, d.Status)
	}
	// Engine-less: logs and containers are unavailable.
	if _, err := m.Act(ctx, ws, "container", "p", "logs", nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("logs without an engine: %v", err)
	}
	if _, err := m.Workloads().CopyContainer(ctx, ws, "p", "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("copy container without an engine: %v", err)
	}
	if err := m.Workloads().FollowLogs(ctx, ws, "p", workload.LogView{}, io.Discard, func() {}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("follow without an engine: %v", err)
	}
	if _, err := m.Workloads().Dial(ctx, ws, "p", 0); err == nil {
		t.Fatal("dial a copy that is not running")
	}
	if _, err := m.Act(ctx, ws, "container", "d", "rollback", nil, Opts{}); err == nil {
		t.Fatal("rollback with one revision")
	}
}

// Without containers the kinds list nothing and refuse the rest.
func TestWorkloadWithoutContainers(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	for _, kind := range []string{"container", "service"} {
		if list, err := m.List(ctx, "ws", kind, ""); err != nil || len(list) != 0 {
			t.Errorf("%s list: %v %v", kind, list, err)
		}
		if _, err := m.Get(ctx, "ws", kind, "x"); !errors.Is(err, ErrUnavailable) && !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s get: %v", kind, err)
		}
	}
	if _, err := m.Workloads().Containers().Get(ctx, "ws", "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("copy get: %v", err)
	}
	if _, err := m.Workloads().Services().Get(ctx, "ws", "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("service get: %v", err)
	}
	if err := m.Workloads().Containers().Save(ctx, "ws", resource.Object{Name: "x"}, nil, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("save: %v", err)
	}
	if err := m.Workloads().Containers().Remove(ctx, "ws", resource.Object{Name: "x"}, Opts{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("remove: %v", err)
	}
	if _, err := m.Workloads().Dial(ctx, "ws", "x", 0); !errors.Is(err, ErrUnavailable) {
		t.Errorf("dial: %v", err)
	}
	if _, err := m.Workloads().Request(ctx, "ws", "x", 0, "", "", ""); err == nil {
		t.Error("request")
	}
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "container", Name: "x", Spec: map[string]any{"image": "x:1"}}, Opts{}); err == nil {
		t.Error("create")
	}
}

// A replica that runs and fails its readiness check is listed with the
// check as its reason, and is still the one a terminal reaches; a copy that
// never ran has no logs.
func TestWorkloadDeploymentUnreadyReplica(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	const ws = "ws"
	spec := map[string]any{"image": containertest.Image, "command": []any{"/bin/app", "serve", "8080"},
		"health": map[string]any{"readiness": map[string]any{"command": []any{"/bin/app", "exists", "/nope"}, "periodSec": 1}}}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "slow", Spec: spec}, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "an unready replica", 30*time.Second, func() bool {
		reps := replicas(t, m, ws, "slow")
		return len(reps) == 1 && reps[0].State == "running" && !reps[0].Ready && reps[0].Check != ""
	})
	if id, err := m.Workloads().CopyContainer(ctx, ws, "slow", ""); err != nil || id == "" {
		t.Fatalf("container of a running, unready replica: %q %v", id, err)
	}

	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "idle", Spec: map[string]any{"image": containertest.Image, "stopped": true}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, ws, "container", "idle", "logs", nil, Opts{})
	if lines, ok := res.([]workload.LogLine); err != nil || !ok || lines == nil || len(lines) != 0 {
		t.Fatalf("logs of a copy that never ran: %#v %v", res, err)
	}
	if _, err := m.Workloads().Containers().(desk.Actor).Act(ctx, ws, &resource.Object{Name: "nope"}, "logs", nil, Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("action on a missing copy: %v", err)
	}
	// A dry run checks the secrets a copy would read.
	if _, err := m.Edit(ctx, ws, "container", "idle", resource.Object{Spec: map[string]any{"env": map[string]any{"A": map[string]any{"secret": "db", "key": "k"}}}}, Opts{DryRun: true}); err == nil {
		t.Fatal("dry run with a new secret")
	}
}

// When the database fails, the kinds say so instead of listing nothing.
func TestWorkloadStoreErrors(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	m.Store.Close()
	for _, kind := range []string{"container", "service"} {
		if _, err := m.List(ctx, "ws", kind, ""); err == nil {
			t.Errorf("%s list on a closed store", kind)
		}
	}
	if _, err := m.Workloads().Containers().Get(ctx, "ws", "x"); err == nil {
		t.Error("copy get on a closed store")
	}
	if names := m.Supply().VolumeNames(ctx, "ws"); len(names) != 0 {
		t.Errorf("volume names: %v", names)
	}
	if _, err := m.Supply().VolumeRef(ctx, "ws", "data"); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("volume on a closed store: %v", err)
	}
	if err := m.Supply().HasNetwork(ctx, "ws", "backnet"); err == nil || errors.Is(err, domain.ErrNotFound) {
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
	if _, err := m.Create(ctx, "ws", resource.Object{Kind: "container", Name: "web", Spec: serveSpec(nil)}, Opts{UserID: u.ID}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Act(ctx, "ws", "container", "web", "revisions", nil, Opts{})
	revs, _ := res.([]workload.Version)
	if err != nil || len(revs) != 1 || revs[0].By != "Ana" || !revs[0].Current {
		t.Fatalf("versions: %+v %v", res, err)
	}
}
