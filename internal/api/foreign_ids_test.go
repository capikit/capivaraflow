package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/oauthconn"
	"capivaraflow/internal/orchestrator"
)

// tenant is a workspace with one object of each kind, by the name of the
// path parameter that carries it in the reference.
type tenant struct {
	ws, token string
	ids       map[string]string // "/projects/{pid}" → id
	secret    string            // a word every object holds
}

func (f *ctlFixture) tenant(t *testing.T, name string, u *domain.User) *tenant {
	t.Helper()
	ctx := context.Background()
	if err := f.st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	ws, err := f.st.CreateWorkspace(ctx, name, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	x := &tenant{ws: ws.ID, token: f.key(t, u.ID, name), ids: map[string]string{}, secret: name}
	make := func(param, path string, body map[string]any) string {
		t.Helper()
		code, b := x.call(t, f.server, "POST", path, body)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		for _, k := range []string{"room", "participant", "message", "link"} {
			if in, ok := out[k].(map[string]any); ok && out["id"] == nil {
				out = in
			}
		}
		id, _ := out["id"].(string)
		if code >= 300 || id == "" {
			t.Fatalf("POST %s: %d %s", path, code, b)
		}
		x.ids[param] = id
		return id
	}
	pid := make("/projects/{pid}", "/projects", map[string]any{"name": name + " project"})
	make("/folders/{fid}", "/projects/"+pid+"/folders", map[string]any{"name": name + " folder"})
	make("/credentials/{id}", "/credentials", map[string]any{"type": "smtp", "name": name + " lab", "data": map[string]any{"host": "mail.example.com", "username": "ana", "password": "made-up", "from": "ana@example.com"}})
	make("/providers/{id}", "/providers", map[string]any{"kind": "ollama", "name": name + " models", "baseUrl": "http://127.0.0.1:1"})
	wf := make("/workflows/{id}", "/workflows", map[string]any{"name": name + " flow", "projectId": pid})
	w, err := f.st.Workflow(ctx, ws.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.st.PublishWorkflow(ctx, w, name, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	x.ids["/versions/{vid}"] = v.ID
	e := &domain.Execution{WorkspaceID: ws.ID, WorkflowID: wf, Status: domain.StatusSuccess, Mode: "manual", Error: name}
	if err := f.st.CreateExecution(ctx, e); err != nil {
		t.Fatal(err)
	}
	x.ids["/executions/{id}"] = e.ID
	app := make("/apps/{app}", "/apps", map[string]any{"name": name + " app"})
	make("/links/{link}", "/apps/"+app+"/links", map[string]any{"label": name})
	x.ids["/versions/{version}"] = "1" // an app's versions go by number
	room := make("/rooms/{rid}", "/rooms", map[string]any{"name": name + " room"})
	make("/participants/{pid}", "/rooms/"+room+"/participants", map[string]any{"name": name, "providerId": x.ids["/providers/{id}"], "model": "m"})
	msg := &domain.RoomMessage{RoomID: room, AuthorKind: "person", AuthorID: u.ID, AuthorName: name, Text: name, Kind: "message"}
	if err := f.st.AddRoomMessage(ctx, ws.ID, msg); err != nil {
		t.Fatal(err)
	}
	x.ids["/messages/{mid}"] = msg.ID
	task := &domain.RoomTask{RoomID: room, AssigneeID: x.ids["/participants/{pid}"], Scope: name, State: "proposed", CreatedBy: u.ID}
	if err := f.st.CreateRoomTask(ctx, ws.ID, task); err != nil {
		t.Fatal(err)
	}
	x.ids["/tasks/{tid}"] = task.ID
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 1, 1)))
	it, err := f.api.Media.Add(ctx, ws.ID, u.ID, name+".png", &pic)
	if err != nil {
		t.Fatal(err)
	}
	x.ids["/media/{id}"] = it.ID
	table := name + "_orders"
	if code, b := x.call(t, f.server, "POST", "/tables", map[string]any{"name": table, "columns": []any{map[string]any{"name": "item", "type": "text"}}}); code >= 300 {
		t.Fatalf("table: %d %s", code, b)
	}
	x.ids["/tables/{table}"], x.ids["/rows/{rid}"] = table, "1"
	if code, b := x.call(t, f.server, "POST", "/tables/"+table+"/rows", map[string]any{"item": name}); code >= 300 {
		t.Fatalf("row: %d %s", code, b)
	}
	x.ids["/members/{userId}"] = u.ID
	// Infrastructure goes by name, unique within its workspace.
	for kind, spec := range map[string]map[string]any{
		"secret": {"data": map[string]any{"k": name}}, "config": {"data": map[string]any{"k": name}}, "volume": {}, "network": {},
		"domain": {"to": "app/" + name + "-app"},
	} {
		if code, b := x.call(t, f.server, "POST", "/infra/"+kind, map[string]any{"name": objectName(name, kind), "spec": spec}); code >= 300 {
			t.Fatalf("%s: %d %s", kind, code, b)
		}
	}
	x.ids["/volumes/{vol}"] = name + "-volume"
	if _, _, err := f.st.SaveService(ctx, domain.Service{WorkspaceID: ws.ID, Name: name + "-container", Image: "example.com/app:1", Network: "default", Replicas: 1, Restart: "always", Stopped: true}); err != nil {
		t.Fatal(err)
	}
	return x
}

// objectName is the name of a tenant's resource of a kind.
func objectName(tenant, kind string) string {
	if kind == "domain" {
		return tenant + ".localhost"
	}
	return tenant + "-" + kind
}

// call asks for a path of the tenant's own workspace.
func (x *tenant) call(t *testing.T, server, method, path string, body any) (int, []byte) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(method, server+"/api/v1/workspaces/"+x.ws+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+x.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b
}

// sweepBodies are what a route needs to get as far as looking the object up.
var sweepBodies = map[string]map[string]any{
	"PATCH /members/{userId}":                    {"role": "viewer"},
	"PUT /apps/{app}":                            {"name": "Mine"},
	"POST /apps/{app}/links":                     {"label": "mine"},
	"POST /tables/{table}/rows":                  {"item": "mine"},
	"PATCH /infra/{kind}/{name}":                 {"spec": map[string]any{}},
	"POST /credentials/{id}/oauth/start":         {"origin": ""},
	"POST /workflows/{id}/conversation/messages": {"text": "mine"},
	"POST /rooms/{rid}/messages":                 {"text": "mine"},
	"POST /workflows/{id}/activate":              {"active": true},
}

// Each object of a workspace, asked for by someone who owns another one,
// under their own workspace: it does not exist there. Every documented route
// that names an object takes part, so a new one does too.
func TestObjectsStayInTheirWorkspace(t *testing.T) {
	f := restServer(t).ctlFixture
	f.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	f.api.Infra.Orch = orchestrator.New(f.st, nil, f.api.Log)
	f.api.OAuth = &oauthconn.Service{Store: f.st}
	theirs := f.tenant(t, "theirs", &domain.User{Email: "ana@example.com", Name: "Ana"})
	mine := f.tenant(t, "mine", &domain.User{Email: "bia@example.com", Name: "Bia"})
	// Containers need an engine: infra/overview_test.go has them. What a run
	// waits for is in memory: TestWaitsStayInTheirWorkspace, and
	// TestAnswersStayInTheirWorkspace in internal/agent.
	elsewhere := []string{"/containers/", "/waits/", "/interactions/", "/infra/{kind}/actions/"}
	before := snapshot(t, f, theirs)
	asked := 0
	for _, e := range reference {
		path, ok := strings.CutPrefix(e.Path, "/workspaces/{ws}")
		if !ok || !strings.Contains(path, "{") || path == "/infra/{kind}" {
			continue
		}
		skip := false
		for _, p := range elsewhere {
			skip = skip || strings.HasPrefix(path, p)
		}
		if skip {
			continue
		}
		var tries []string
		if strings.HasPrefix(path, "/infra/{kind}/") {
			for kind, action := range map[string]string{"secret": "detach", "config": "detach", "volume": "files", "network": "detach", "domain": "check", "container": "restart"} {
				// Only containers have what runs inside.
				if inside := path[strings.LastIndex(path, "/"):]; (inside == "/logs" || inside == "/exec" || inside == "/shell" || inside == "/port-forward") && action != "restart" {
					continue
				}
				tries = append(tries, strings.NewReplacer("{kind}", kind, "{name}", objectName("theirs", kind), "{action}", action).Replace(path))
			}
		} else {
			params := pathParam.FindAllString(path, -1)
			// Theirs all the way; then, for an object inside another, theirs
			// inside mine.
			for from := range params {
				p, ok := path, true
				for i, param := range params {
					at := strings.Index(path, param)
					seg := path[strings.LastIndex(path[:at-1], "/"):at] + param
					who := theirs
					if i < from {
						who = mine
					}
					id := who.ids[seg]
					if id == "" {
						t.Errorf("%s %s: make one %s in tenant() and give its id", e.Method, e.Path, seg)
						ok = false
					}
					p = strings.Replace(p, seg, strings.TrimSuffix(seg, param)+url.PathEscape(id), 1)
				}
				// Rows count from 1 in each table, and versions in each app.
				if ok && !(from > 0 && (strings.HasPrefix(path, "/tables/") || strings.Contains(path, "/versions/{version}"))) {
					tries = append(tries, p)
				}
			}
		}
		for _, p := range tries {
			asked++
			body := sweepBodies[e.Method+" "+path]
			if body == nil {
				body = map[string]any{}
			}
			if _, ok := body["origin"]; ok {
				body["origin"] = f.server
			}
			// What a request to a file or a port needs besides its body.
			code, b := mine.call(t, f.server, e.Method, p+"?path=x&port=80", body)
			if code != http.StatusNotFound {
				t.Errorf("%s %s answered %d %.200s, want 404", e.Method, p, code, b)
			}
		}
	}
	if asked < 80 {
		t.Errorf("only %d requests: the reference changed shape", asked)
	}
	if after := snapshot(t, f, theirs); after != before {
		t.Errorf("the other workspace changed:\n%s\n%s", before, after)
	}
}

// snapshot is what a workspace's lists show.
func snapshot(t *testing.T, f *ctlFixture, x *tenant) string {
	t.Helper()
	var all strings.Builder
	for _, p := range []string{"/projects", "/credentials", "/providers", "/workflows", "/executions", "/apps", "/rooms", "/rooms/" + x.ids["/rooms/{rid}"], "/tables",
		"/tables/" + x.ids["/tables/{table}"] + "/rows", "/media", "/members", "/infra/secret", "/infra/config", "/infra/volume", "/infra/network", "/infra/domain", "/infra/container"} {
		code, b := x.call(t, f.server, "GET", p, nil)
		if code != http.StatusOK || !strings.Contains(string(b), x.secret) && p != "/members" {
			t.Fatalf("GET %s: %d %s", p, code, b)
		}
		all.Write(b)
	}
	return all.String()
}

// An object of another workspace is not accepted as part of one's own.
func TestReferencesStayInTheirWorkspace(t *testing.T) {
	f := restServer(t).ctlFixture
	f.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	f.api.Infra.Orch = orchestrator.New(f.st, nil, f.api.Log)
	f.api.OAuth = &oauthconn.Service{Store: f.st}
	theirs := f.tenant(t, "theirs", &domain.User{Email: "ana@example.com", Name: "Ana"})
	mine := f.tenant(t, "mine", &domain.User{Email: "bia@example.com", Name: "Bia"})
	wf, app, room := "/workflows/"+mine.ids["/workflows/{id}"], "/apps/"+mine.ids["/apps/{app}"], "/rooms/"+mine.ids["/rooms/{rid}"]
	for _, c := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/workflows", map[string]any{"name": "x", "projectId": theirs.ids["/projects/{pid}"]}},
		{"PATCH", wf, map[string]any{"projectId": theirs.ids["/projects/{pid}"]}},
		{"PATCH", wf, map[string]any{"folderId": theirs.ids["/folders/{fid}"]}},
		{"PATCH", wf, map[string]any{"errorWorkflowId": theirs.ids["/workflows/{id}"]}},
		{"POST", app + "/move", map[string]any{"projectId": theirs.ids["/projects/{pid}"]}},
		{"POST", "/rooms", map[string]any{"name": "x", "workflowId": theirs.ids["/workflows/{id}"]}},
		{"POST", room + "/participants", map[string]any{"name": "x", "providerId": theirs.ids["/providers/{id}"], "model": "m"}},
		{"POST", "/projects/" + mine.ids["/projects/{pid}"] + "/folders", map[string]any{"name": "x", "parentId": theirs.ids["/folders/{fid}"]}},
		{"POST", "/infra/domain", map[string]any{"name": "x.localhost", "spec": map[string]any{"to": "app/theirs-app"}}},
	} {
		if code, b := mine.call(t, f.server, c.method, c.path, c.body); code < 400 || code >= 500 {
			t.Errorf("%s %s %v answered %d %.200s", c.method, c.path, c.body, code, b)
		}
	}
}

// A paused run is answered from its own workspace only.
func TestWaitsStayInTheirWorkspace(t *testing.T) {
	f := restServer(t).ctlFixture
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.api.Engine.Start(ctx)
	theirs := f.tenant(t, "theirs", &domain.User{Email: "ana@example.com", Name: "Ana"})
	mine := f.tenant(t, "mine", &domain.User{Email: "bia@example.com", Name: "Bia"})
	g := domain.Graph{Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
		{ID: "w", Type: "core.approval", Name: "Ask", Params: map[string]any{"message": "Go on?"}}},
		Edges: []domain.Edge{{ID: "e", Source: "t", SourcePort: "main", Target: "w", TargetPort: "main"}}}
	ex := &domain.Execution{WorkspaceID: theirs.ws, WorkflowID: theirs.ids["/workflows/{id}"], Mode: domain.ModeManual, Graph: g}
	if err := f.api.Engine.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	var id string
	for end := time.Now().Add(10 * time.Second); id == ""; time.Sleep(20 * time.Millisecond) {
		if ws := f.api.Engine.Waits(theirs.ws, ""); len(ws) > 0 {
			id = ws[0].ID
		} else if time.Now().After(end) {
			t.Fatal("the run did not pause")
		}
	}
	answer := map[string]any{"decision": "approved"}
	if code, b := mine.call(t, f.server, "POST", "/waits/"+id, answer); code != http.StatusNotFound {
		t.Errorf("answered from another workspace: %d %s", code, b)
	}
	if code, b := mine.call(t, f.server, "GET", "/waits", nil); code != http.StatusOK || strings.Contains(string(b), id) {
		t.Errorf("listed in another workspace: %d %s", code, b)
	}
	if code, b := theirs.call(t, f.server, "POST", "/waits/"+id, answer); code >= 300 {
		t.Errorf("answered from its own workspace: %d %s", code, b)
	}
}
