package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

// infraCLIServer serves the workspace infrastructure routes of the real
// API (without sign-in) over the built-in engine, and points `capi infra`
// at it.
func infraCLIServer(t *testing.T) *store.Store {
	t.Helper()
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	orchestrator.MinReady = time.Second
	t.Cleanup(func() { orchestrator.MinReady = 5 * time.Second })
	orch := orchestrator.New(st, eng, log)
	orch.Start(ctx)
	runner := jobs.New(st, eng, log)
	im := &infra.Manager{Store: st, Orch: orch, Jobs: runner, Routes: routing.New(st, orch, log)}
	s := New(Deps{Store: st, Containers: eng, Orchestrator: orch, Infra: im, Log: log})

	r := chi.NewRouter()
	r.Route("/api/v1/workspaces/{ws}", func(r chi.Router) {
		r.Post("/infra/apply", s.applyInfra)
		r.Get("/infra/export", s.exportInfra)
		r.Get("/services", s.listServices)
		r.Route("/services/{sid}", func(r chi.Router) {
			r.Get("/", s.getService)
			r.Get("/logs", s.serviceLogs)
			r.Put("/", s.saveService)
			r.Post("/{action:restart|stop|start}", s.serviceAction)
			r.Get("/revisions", s.serviceRevisions)
			r.Post("/rollback", s.rollbackService)
			r.Delete("/", s.deleteService)
		})
		r.Get("/routes", s.listRoutes)
		r.Get("/routes/{rid}", s.getRoute)
		r.Delete("/routes/{rid}", s.deleteRoute)
		r.Get("/routes/{rid}/check", s.checkRoute)
		r.Get("/jobs", s.listJobs)
		r.Route("/jobs/{jid}", func(r chi.Router) {
			r.Get("/", s.getJob)
			r.Put("/", s.saveJob)
			r.Delete("/", s.deleteJob)
			r.Post("/run", s.runJob)
			r.Get("/runs", s.jobRuns)
			r.Post("/runs/{run}/stop", s.stopJobRun)
		})
		r.Get("/containers", s.listContainers)
		r.Get("/containers/{cid}/logs", s.containerLogs)
		r.Get("/image-builds", s.listImageBuilds)
		r.Get("/projects", s.listProjects)
		r.Post("/services/{sid}/move", s.moveInfra("application", "sid"))
		r.Post("/routes/{rid}/move", s.moveInfra("route", "rid"))
		r.Post("/jobs/{jid}/move", s.moveInfra("job", "jid"))
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	t.Setenv("CAPIVARAFLOW_CTL_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "t")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "ws")
	return st
}

// infraCLI runs `capi infra ARGS...` and returns what it printed.
func infraCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = wr
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(rd)
		done <- string(b)
	}()
	cmd := ctl.InfraCommand(nil)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	runErr := cmd.ExecuteContext(context.Background())
	wr.Close()
	os.Stdout = old
	return <-done, runErr
}

func mustCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := infraCLI(t, args...)
	if err != nil {
		t.Fatalf("capi infra %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Everything the Infrastructure page does to applications, routes and jobs
// can be done with `capi infra`, through the same REST API.
func TestInfraCLIParity(t *testing.T) {
	st := infraCLIServer(t)
	file := filepath.Join(t.TempDir(), "infra.yaml")
	os.WriteFile(file, []byte(`application: web
image: `+containertest.Image+`
ports: [{ target: 8080 }]
---
route: web
host: web.example.com
path: /web
to: { application: web, port: 8080 }
---
job: hello
image: `+containertest.Image+`
command: [/bin/app, echo, hi]
schedule: "0 3 * * *"
`), 0o644)

	if out := mustCLI(t, "apply", "-f", file, "--dry-run"); strings.Count(out, "would be created") != 3 {
		t.Fatalf("dry run:\n%s", out)
	}
	if out := mustCLI(t, "apply", "-f", file); strings.Count(out, "created") != 3 {
		t.Fatalf("apply:\n%s", out)
	}
	if out := mustCLI(t, "apply", "-f", file); strings.Count(out, "unchanged") != 3 {
		t.Fatalf("apply again:\n%s", out)
	}
	if _, err := infraCLI(t, "jobs", "apply", "-f", file); err == nil {
		t.Fatal("jobs apply took an application file")
	}

	// Applications: list, wait, status, scale, logs, stop/start, get.
	if out := mustCLI(t, "apps"); !strings.Contains(out, "web") || !strings.Contains(out, containertest.Image) {
		t.Fatalf("apps:\n%s", out)
	}
	if out := mustCLI(t, "apps", "status", "web", "--wait", "--timeout", "30s"); !strings.Contains(out, "web: 1/1") {
		t.Fatalf("status:\n%s", out)
	}
	mustCLI(t, "apps", "scale", "web", "2", "--wait", "--timeout", "30s")
	if out := mustCLI(t, "apps", "status", "web"); !strings.Contains(out, "web: 2/2") || strings.Count(out, "web-") != 2 {
		t.Fatalf("after scale:\n%s", out)
	}
	if out := mustCLI(t, "apps", "get", "web"); !strings.HasPrefix(out, "application: web\n") || !strings.Contains(out, "replicas: 2") {
		t.Fatalf("get:\n%s", out)
	}
	if out := mustCLI(t, "apps", "logs", "web"); !strings.Contains(out, "listening") {
		t.Fatalf("logs:\n%s", out)
	}
	mustCLI(t, "apps", "restart", "web", "--wait", "--timeout", "40s")
	mustCLI(t, "apps", "stop", "web", "--wait", "--timeout", "30s")
	if out := mustCLI(t, "apps"); !strings.Contains(out, "stopped") {
		t.Fatalf("after stop:\n%s", out)
	}
	mustCLI(t, "apps", "start", "web")

	// Routes.
	if out := mustCLI(t, "routes"); !strings.Contains(out, "web.example.com/web") || !strings.Contains(out, "application web:8080") {
		t.Fatalf("routes:\n%s", out)
	}
	if out := mustCLI(t, "routes", "get", "web", "-o", "json"); !strings.Contains(out, `"path": "/web"`) {
		t.Fatalf("route json:\n%s", out)
	}
	before, _ := infraCLI(t, "routes", "check", "web", "/x")
	if !strings.Contains(before, "GET http://web.example.com/web/x -> ") {
		t.Fatalf("route check:\n%s", before)
	}

	// Projects: an application moved to another project is still reached
	// by its name (the route names it), and lists filter by project.
	ready := mustCLI(t, "apps", "status", "web", "--wait", "--timeout", "30s")
	shop := &domain.Project{WorkspaceID: "ws", Name: "Shop"}
	if err := st.CreateProject(context.Background(), shop); err != nil {
		t.Fatal(err)
	}
	if out := mustCLI(t, "apps", "move", "web", "--project", "Shop"); !strings.Contains(out, `Moved application "web" to project Shop`) {
		t.Fatalf("move:\n%s", out)
	}
	mustCLI(t, "routes", "move", "web", "--project", "Shop")
	if out := mustCLI(t, "apps", "--project", "Shop"); !strings.Contains(out, "PROJECT") || !strings.Contains(out, "Shop") || !strings.Contains(out, "web") {
		t.Fatalf("apps --project Shop:\n%s", out)
	}
	if out := mustCLI(t, "apps", "--project", "none"); strings.Contains(out, "web") {
		t.Fatalf("apps --project none:\n%s", out)
	}
	if out := mustCLI(t, "jobs", "--project", "none"); !strings.Contains(out, "hello") {
		t.Fatalf("jobs --project none:\n%s", out)
	}
	if out := mustCLI(t, "apps", "status", "web"); !strings.Contains(out, "web: 2/2") || firstLines(out, 2) != firstLines(ready, 2) {
		t.Fatalf("the move touched the copies:\n%s\nbefore:\n%s", out, ready)
	}
	if after, _ := infraCLI(t, "routes", "check", "web", "/x"); after != before {
		t.Fatalf("route check after the move:\n%s\nbefore:\n%s", after, before)
	}
	if out := mustCLI(t, "apps", "get", "web"); !strings.HasPrefix(out, "application: web\nproject: Shop\n") {
		t.Fatalf("get after move:\n%s", out)
	}

	// Jobs: run and wait, runs, logs, pause/resume.
	if out := mustCLI(t, "jobs", "run", "hello", "--wait", "--timeout", "30s"); !strings.Contains(out, "out: hi") {
		t.Fatalf("run:\n%s", out)
	}
	if out := mustCLI(t, "jobs", "runs", "hello"); !strings.Contains(out, "success") || !strings.Contains(out, "manual") {
		t.Fatalf("runs:\n%s", out)
	}
	if out := mustCLI(t, "jobs", "logs", "hello"); !strings.Contains(out, "out: hi") {
		t.Fatalf("job logs:\n%s", out)
	}
	mustCLI(t, "jobs", "pause", "hello")
	if out := mustCLI(t, "jobs"); !strings.Contains(out, "(paused)") {
		t.Fatalf("after pause:\n%s", out)
	}
	if out := mustCLI(t, "jobs", "get", "hello"); !strings.Contains(out, "paused: true") || !strings.Contains(out, "command:") {
		t.Fatalf("pause lost a field:\n%s", out)
	}
	mustCLI(t, "jobs", "resume", "hello")
	if _, err := infraCLI(t, "jobs", "stop", "hello"); err == nil {
		t.Fatal("stop without a run in progress should fail")
	}

	// Export round-trips through apply.
	all := mustCLI(t, "export")
	if strings.Count(all, "---\n") != 2 || strings.Count(all, "project: Shop\n") != 2 {
		t.Fatalf("export:\n%s", all)
	}
	os.WriteFile(file, []byte(all), 0o644)
	if out := mustCLI(t, "apply", "-f", file); strings.Count(out, "unchanged") != 3 {
		t.Fatalf("apply the export:\n%s", out)
	}

	// Removal.
	mustCLI(t, "routes", "rm", "web")
	mustCLI(t, "jobs", "rm", "hello")
	mustCLI(t, "apps", "rm", "web")
	if out := mustCLI(t, "export"); out != "" {
		t.Fatalf("left after removal:\n%s", out)
	}
	if _, err := infraCLI(t, "apps", "get", "web"); err == nil {
		t.Fatal("get of a removed application should fail")
	}
}

func firstLines(s string, n int) string {
	return strings.Join(strings.SplitN(s, "\n", n+1)[:min(n, strings.Count(s, "\n"))], "\n")
}
