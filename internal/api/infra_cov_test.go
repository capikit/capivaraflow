package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/orchestrator"
)

// infraWorkflow saves a workflow whose steps declare a config and a volume.
func infraWorkflow(t *testing.T, s *restSetup, name string, extra ...domain.Node) domain.Workflow {
	t.Helper()
	wf := domain.Workflow{WorkspaceID: s.ws, Name: name, CreatedBy: s.ctlFixture.admin.ID, Graph: domain.Graph{Nodes: append([]domain.Node{
		{ID: "t", Type: "trigger.manual", Name: "Start"},
		{ID: "c", Type: "infra.config", Name: "Settings", Params: map[string]any{"resource": "name: cfg-" + strings.ToLower(name) + "\ndata: {LOG: info}"}},
		{ID: "v", Type: "infra.volume", Name: "Data", Params: map[string]any{"resource": "name: data-" + strings.ToLower(name)}},
	}, extra...), Edges: []domain.Edge{}}}
	if err := s.st.CreateWorkflow(context.Background(), &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// breakTable runs SQL on the store, skipping the test where the database
// does not allow it.
func breakTable(t *testing.T, s *restSetup, sql string) {
	t.Helper()
	if _, err := s.st.DB().ExecContext(context.Background(), sql); err != nil {
		t.Skipf("cannot break the store: %v", err)
	}
}

// A step that declares nothing, or a workflow that does not exist, is
// refused before the infrastructure is touched.
func TestWorkflowInfraBadRequests(t *testing.T) {
	s := restServer(t)
	wf := domain.Workflow{WorkspaceID: s.ws, Name: "Empty step", Graph: domain.Graph{Nodes: []domain.Node{
		{ID: "c", Type: "infra.config", Name: "Blank", Params: map[string]any{"resource": "  "}},
	}, Edges: []domain.Edge{}}}
	if err := s.st.CreateWorkflow(context.Background(), &wf); err != nil {
		t.Fatal(err)
	}
	code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/infra/plan", s.editor, "")
	restWant(t, code, body, 400, `declares no config`, `"results":[]`)

	code, body = s.restDo(t, "POST", "/workflows/nope/infra/plan", s.editor, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "GET", "/workflows/nope/infra", s.viewer, "")
	restWant(t, code, body, 404)
}

// Without the infrastructure manager the lists are empty, a workflow is
// deleted as before, and only one that declares resources is refused.
func TestWorkflowInfraWithoutManager(t *testing.T) {
	s := restServer(t)
	wf := infraWorkflow(t, s, "Shop")
	plain := domain.Workflow{WorkspaceID: s.ws, Name: "Plain", Graph: domain.Graph{Nodes: []domain.Node{
		{ID: "t", Type: "trigger.manual", Name: "Start"},
	}, Edges: []domain.Edge{}}}
	if err := s.st.CreateWorkflow(context.Background(), &plain); err != nil {
		t.Fatal(err)
	}
	s.api.Infra = nil

	code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/infra/plan", s.editor, "")
	if code < 400 || !strings.Contains(body, `"results":[]`) {
		t.Fatalf("plan without a manager: %d %s", code, body)
	}
	code, body = s.restDo(t, "POST", "/workflows/"+plain.ID+"/infra/plan", s.editor, "")
	restWant(t, code, body, 200, `"results":[]`)
	code, body = s.restDo(t, "GET", "/workflows/"+wf.ID+"/infra", s.viewer, "")
	restWant(t, code, body, 200, `[]`)
	code, body = s.restDo(t, "GET", "/infra/orphans", s.viewer, "")
	restWant(t, code, body, 200, `[]`)
	code, body = s.restDo(t, "DELETE", "/workflows/"+wf.ID, s.editor, "")
	if code != 204 && code != 200 {
		t.Fatalf("delete without a manager: %d %s", code, body)
	}
}

// The store failing while the workflow's resources are listed or let go
// is an internal error that says nothing of the database.
func TestWorkflowInfraStoreErrors(t *testing.T) {
	t.Run("lists", func(t *testing.T) {
		s := restServer(t)
		wf := infraWorkflow(t, s, "Shop")
		breakTable(t, s, "ALTER TABLE infra_resources RENAME TO infra_resources_gone")
		for _, req := range []struct{ method, path string }{
			{"GET", "/workflows/" + wf.ID + "/infra"},
			{"GET", "/infra/orphans"},
			{"DELETE", "/workflows/" + wf.ID},
		} {
			code, body := s.restDo(t, req.method, req.path, s.editor, "")
			restWant(t, code, body, 500, "internal")
			if strings.Contains(body, "infra_resources") {
				t.Fatalf("%s %s leaked the database: %s", req.method, req.path, body)
			}
		}
	})
	t.Run("release", func(t *testing.T) {
		s := restServer(t)
		wf := infraWorkflow(t, s, "Shop")
		code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/publish", s.editor, `{}`)
		restWant(t, code, body, 200)
		breakTable(t, s, "CREATE TRIGGER no_owner_change BEFORE UPDATE ON infra_resources BEGIN SELECT RAISE(ABORT, 'refused'); END")
		code, body = s.restDo(t, "DELETE", "/workflows/"+wf.ID+"?resources=keep", s.editor, "")
		restWant(t, code, body, 500, "internal")
		// The workflow is still there.
		code, body = s.restDo(t, "GET", "/workflows/"+wf.ID+"/infra", s.viewer, "")
		restWant(t, code, body, 200, `"name":"cfg-shop"`)
	})
	t.Run("publish", func(t *testing.T) {
		s := restServer(t)
		wf := infraWorkflow(t, s, "Shop")
		// The dry run writes nothing and passes; the real one fails.
		breakTable(t, s, "CREATE TRIGGER no_new_resource BEFORE INSERT ON infra_resources BEGIN SELECT RAISE(ABORT, 'refused'); END")
		code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/publish", s.editor, `{}`)
		if code < 400 {
			t.Fatalf("published with the store refusing: %d %s", code, body)
		}
		if vs, err := s.st.ListVersions(context.Background(), wf.ID); err == nil && len(vs) != 0 {
			t.Fatalf("a version was published: %+v", vs)
		}
	})
}

// A workflow's resources list its infrastructure with whether each exists
// and its state.
func TestWorkflowResourcesInfraState(t *testing.T) {
	s := restServer(t)
	wf := infraWorkflow(t, s, "Shop", domain.Node{ID: "a", Type: "infra.action", Name: "Restart",
		Params: map[string]any{"kind": "container", "name": "ghost", "action": "restart"}})
	code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/publish", s.editor, `{}`)
	restWant(t, code, body, 200)
	code, body = s.restDo(t, "GET", "/workflows/"+wf.ID+"/resources", s.viewer, "")
	restWant(t, code, body, 200, `"name":"cfg-shop"`, `"name":"data-shop"`, `"name":"ghost"`)
	var res struct {
		Infra []linked `json:"infra"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	seen := map[string]linked{}
	for _, it := range res.Infra {
		seen[it.Kind+"/"+it.Name] = it
	}
	if !seen["config/cfg-shop"].Exists || !seen["volume/data-shop"].Exists || seen["container/ghost"].Exists {
		t.Fatalf("infra = %+v", res.Infra)
	}
	stated := false
	for _, it := range res.Infra {
		stated = stated || it.State != ""
	}
	if !stated {
		t.Fatalf("no state for any resource: %+v", res.Infra)
	}
}

// A container whose step is gone goes on running, with no owner; the
// publish turns it off when asked to, and never deletes it.
func TestPublishLeavesWhatLostItsStep(t *testing.T) {
	s := restServer(t)
	s.api.Infra.Orch = orchestrator.New(s.st, nil, s.api.Log)
	ctx := context.Background()
	step := func(name string) domain.Node {
		return domain.Node{ID: name, Type: "infra.container", Name: name, Params: map[string]any{"resource": "name: " + name + "\nimage: nginx:1"}}
	}
	wf := infraWorkflow(t, s, "Shop", step("keep-on"), step("turn-off"))
	path := "/workflows/" + wf.ID
	code, body := s.restDo(t, "POST", path+"/publish", s.editor, `{}`)
	restWant(t, code, body, 200, `"released":[]`)

	cur, err := s.st.Workflow(ctx, s.ws, wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	g := cur.Graph.Clone()
	g.Nodes = slices.DeleteFunc(g.Nodes, func(n domain.Node) bool { return n.Type == "infra.container" })
	if _, err := s.st.SaveWorkflowGraph(ctx, wf.ID, cur.Revision, g); err != nil {
		t.Fatal(err)
	}
	code, body = s.restDo(t, "POST", path+"/infra/plan", s.viewer, "")
	restWant(t, code, body, 200, `"action":"released"`, "would stay as it is, with no owner")
	// Naming one that still has a step, or another's, turns nothing off.
	code, body = s.restDo(t, "POST", path+"/publish", s.editor, `{"turnOff":["turn-off","cfg-shop","elsewhere"]}`)
	restWant(t, code, body, 200, `"name":"keep-on"`, `"name":"turn-off"`)

	code, body = s.restDo(t, "GET", "/infra/container/keep-on", s.viewer, "")
	restWant(t, code, body, 200, `"releasedFrom":"Shop"`)
	if strings.Contains(body, `"state":"stopped"`) || strings.Contains(body, `"state":"off"`) {
		t.Fatalf("turned off without being asked: %s", body)
	}
	code, body = s.restDo(t, "GET", "/infra/container/turn-off", s.viewer, "")
	restWant(t, code, body, 200, `"releasedFrom":"Shop"`, `"state":"stopped"`)
}

// The MCP tools delete a workflow with its resources and explain the
// infrastructure.
func TestMCPDeleteWorkflowWithResources(t *testing.T) {
	s := restServer(t)
	mcp := s.restMCP(t, s.ctlFixture.admin.ID)
	wf := infraWorkflow(t, s, "Shop")
	code, body := s.restDo(t, "POST", "/workflows/"+wf.ID+"/publish", s.editor, `{}`)
	restWant(t, code, body, 200)

	out, err := mcp("delete_workflow", map[string]any{"workflow": "Shop", "confirm_name": "Shop"})
	restFails(t, out, err, "resources=keep or resources=delete")
	out, err = mcp("delete_workflow", map[string]any{"workflow": "Shop", "confirm_name": "Shop", "resources": "delete"})
	restHas(t, out, err, `deleted workflow "Shop"`)
	code, body = s.restDo(t, "GET", "/infra/config/cfg-shop", s.viewer, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "GET", "/infra/volume/data-shop", s.viewer, "")
	restWant(t, code, body, 200)

	for _, topic := range []string{"infra", "domains", "jobs"} {
		out, err = mcp("explain", map[string]any{"topic": topic})
		restHas(t, out, err, "(kind: domain)")
	}
}

// stoppedEngine has one stopped container.
type stoppedEngine struct {
	container.Engine
	ws string
}

func (e stoppedEngine) Inspect(context.Context, string) (container.Info, error) {
	return container.Info{ID: "c1", Name: "web-1", State: "exited", Labels: map[string]string{container.LabelWorkspace: e.ws}}, nil
}

// A stopped container has no terminal.
func TestContainerTerminalNotRunning(t *testing.T) {
	s := restServer(t)
	s.api.Containers = stoppedEngine{ws: s.ws}
	code, body := s.restDo(t, "GET", "/containers/web-1/shell", s.editor, "")
	restWant(t, code, body, 409, "not_running", "the container is not running")
}

// The exported RealIP believes X-Forwarded-For only from a trusted proxy.
func TestRealIPExported(t *testing.T) {
	s := &Server{trusted: parseProxies([]string{"203.0.113.0/24"}, nil)}
	seen, peer := "", ""
	h := s.RealIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen, peer = clientIP(r), domain.Peer(r.Context())
	}))
	for _, c := range []struct{ peer, want string }{
		{"203.0.113.7:4000", "198.51.100.4"},
		{"192.0.2.1:4000", "192.0.2.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		r.Header.Set("X-Forwarded-For", "198.51.100.4")
		h.ServeHTTP(httptest.NewRecorder(), r)
		if seen != c.want {
			t.Errorf("peer %s: got %s, want %s", c.peer, seen, c.want)
		}
		// The connection's own address is kept for the firewalls.
		if peer != c.peer {
			t.Errorf("peer kept: %q, want %q", peer, c.peer)
		}
	}
}

// Every kind of error has its status and its body.
func TestErrorStatusAndBody(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		body string
		msg  string
	}{
		{fmt.Errorf("chat: %w", llm.ErrNoProvider), 409, "no_provider", ""},
		{domain.ErrUnavailable, 503, "restarting", domain.ErrUnavailable.Error()},
		{fmt.Errorf("x: %w", domain.ErrForbidden), 403, "forbidden", "not allowed"},
		{fmt.Errorf("x: %w", domain.ErrUnauthorized), 401, "unauthorized", "sign in to continue"},
		{fmt.Errorf("x: %w", domain.ErrConflict), 409, "conflict", ""},
		{errors.New("disk on fire"), 500, "internal", "something went wrong; check the server logs"},
	} {
		if got := statusOf(c.err); got != c.code {
			t.Errorf("%v: status %d, want %d", c.err, got, c.code)
		}
		b := errorBody(c.err)
		if b["code"] != c.body {
			t.Errorf("%v: code %v, want %s", c.err, b["code"], c.body)
		}
		if c.msg != "" && b["message"] != c.msg {
			t.Errorf("%v: message %v, want %s", c.err, b["message"], c.msg)
		}
	}
}
