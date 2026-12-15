package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/store"
)

// eventsCLIServer serves the infrastructure and event routes of the real
// API (without sign-in), with an event recorder, and points `capivaraflow
// infra` at it. It returns the server's base URL for direct requests.
func eventsCLIServer(t *testing.T) string {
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
	rec := events.New(st, log)
	orch := orchestrator.New(st, eng, log)
	orch.UseEvents(rec)
	orch.Start(ctx)
	runner := jobs.New(st, eng, log)
	runner.UseEvents(rec)
	routes := routing.New(st, orch, log)
	routes.UseEvents(rec)
	im := &infra.Manager{Store: st, Orch: orch, Jobs: runner, Routes: routes, Recorder: rec}
	s := New(Deps{Store: st, Containers: eng, Orchestrator: orch, Infra: im, Log: log})

	r := chi.NewRouter()
	r.Route("/api/v1/workspaces/{ws}", func(r chi.Router) {
		r.Post("/infra/apply", s.applyInfra)
		r.Get("/infra/events", s.listInfraEvents)
		r.Get("/services/{sid}", s.getService)
		r.Get("/services/{sid}/events", s.objectEvents(domain.EventKindApplication, "sid"))
		r.Get("/routes/{rid}/events", s.objectEvents(domain.EventKindRoute, "rid"))
		r.Get("/jobs/{jid}", s.getJob)
		r.Post("/jobs/{jid}/run", s.runJob)
		r.Get("/jobs/{jid}/runs", s.jobRuns)
		r.Get("/jobs/{jid}/events", s.objectEvents(domain.EventKindJob, "jid"))
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	t.Setenv("CAPIVARAFLOW_CTL_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "t")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "ws")
	return srv.URL + "/api/v1/workspaces/ws"
}

// Events are in the REST API (per object and per workspace, with filters)
// and in `capi infra events` and the describe commands.
func TestInfraEventsAPIAndCLI(t *testing.T) {
	base := eventsCLIServer(t)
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
---
job: broken
image: `+containertest.Image+`
command: [/bin/app, exit]
`), 0o644)
	mustCLI(t, "apply", "-f", file)

	get := func(path string) (int, []domain.InfraEvent) {
		t.Helper()
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out []domain.InfraEvent
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode, out
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, list := get("/services/web/events")
		ready := false
		for _, e := range list {
			ready = ready || e.Reason == domain.ReasonReady
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no Ready event: %+v", list)
		}
		time.Sleep(200 * time.Millisecond)
	}

	out := mustCLI(t, "apps", "describe", "web")
	for _, want := range []string{"Name:           web", "Image:          " + containertest.Image, "Events:", "Normal", "Started", "Ready", "Replica web-"} {
		if !strings.Contains(out, want) {
			t.Fatalf("describe lacks %q:\n%s", want, out)
		}
	}

	mustCLI(t, "jobs", "run", "hello", "--wait", "--timeout", "30s")
	infraCLI(t, "jobs", "run", "broken", "--wait", "--timeout", "30s")
	out = mustCLI(t, "jobs", "describe", "hello")
	for _, want := range []string{"Recent runs:", "success", "Succeeded", "Run completed (manual)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("job describe lacks %q:\n%s", want, out)
		}
	}

	out = mustCLI(t, "events")
	for _, want := range []string{"application/web", "job/hello", "job/broken", "Warning"} {
		if !strings.Contains(out, want) {
			t.Fatalf("events lacks %q:\n%s", want, out)
		}
	}
	out = mustCLI(t, "events", "--warnings")
	if !strings.Contains(out, "Run failed: exited with code 7") || strings.Contains(out, "Ready") {
		t.Fatalf("warnings:\n%s", out)
	}
	out = mustCLI(t, "events", "--kind", "jobs", "-o", "json")
	if strings.Contains(out, `"application"`) || !strings.Contains(out, `"kind": "job"`) {
		t.Fatalf("jobs only:\n%s", out)
	}

	if code, list := get("/infra/events?type=warning"); code != http.StatusOK || len(list) != 1 || list[0].ObjectName != "broken" {
		t.Fatalf("warnings: %d %+v", code, list)
	}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if code, list := get("/infra/events?since=" + future); code != http.StatusOK || len(list) != 0 {
		t.Fatalf("since: %d %+v", code, list)
	}
	if code, list := get("/routes/web/events"); code != http.StatusOK || list == nil {
		t.Fatalf("route events: %d %+v", code, list)
	}
	for _, bad := range []string{"/infra/events?type=bad", "/infra/events?kind=volume", "/infra/events?since=yesterday"} {
		if code, _ := get(bad); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if code, _ := get("/jobs/nope/events"); code != http.StatusNotFound {
		t.Fatalf("unknown job: %d", code)
	}
}
