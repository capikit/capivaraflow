package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// tool calls a tool of the MCP endpoint as an external agent does.
func (f *ctlFixture) tool(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(context.Background(), f.admin.ID, "agent", token[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	return f.toolAs(t, token, name, args)
}

// toolAs is tool with a key the test made.
func (f *ctlFixture) toolAs(t *testing.T, token, name string, args map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	req, _ := http.NewRequest("POST", f.server+"/mcp", strings.NewReader(string(b)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	var got struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	text := string(out)
	if _, data, sse := strings.Cut(text, "data: "); sse {
		text = data
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &got); err != nil || len(got.Result.Content) == 0 || got.Result.IsError {
		t.Fatalf("%s: %d %s", name, res.StatusCode, out)
	}
	return got.Result.Content[0].Text
}

// A run that waits for a person shows what it did and what it waits for,
// before it ends: over the API, in the terminal and to an external agent.
func TestPausedRunShowsItsSteps(t *testing.T) {
	f := ctlServer(t)
	f.api.MCP = true
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Buy", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
			{ID: "p", Type: "core.set", Name: "Prepare", Params: map[string]any{"fields": []any{map[string]any{"name": "total", "value": "900"}}}},
			{ID: "a", Type: "core.approval", Name: "Ask the boss", Params: map[string]any{"message": "Buy it?"}},
			{ID: "d", Type: "core.noop", Name: "Done"}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "p", TargetPort: "main"},
			{ID: "2", Source: "p", SourcePort: "main", Target: "a", TargetPort: "main"},
			{ID: "3", Source: "a", SourcePort: "approved", Target: "d", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	// Whoever answers, once the run waits: what it shows meanwhile.
	answered := make(chan string, 1)
	answer := func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			ws := f.api.Engine.Waits(f.ws, "")
			if len(ws) == 0 {
				continue
			}
			time.Sleep(700 * time.Millisecond) // the terminal has looked once more
			var ex struct {
				Status   string `json:"status"`
				NodeRuns []struct {
					NodeName string           `json:"nodeName"`
					Status   string           `json:"status"`
					Output   map[string][]any `json:"output"`
				} `json:"nodeRuns"`
			}
			f.get(t, "/executions/"+ws[0].ExecutionID, &ex)
			var steps []string
			for _, n := range ex.NodeRuns {
				steps = append(steps, n.NodeName+" "+n.Status)
			}
			if code := f.post(t, "/waits/"+ws[0].ID, map[string]any{"decision": "approved"}); code != http.StatusOK && code != http.StatusNoContent {
				t.Errorf("the answer: %d", code)
			}
			answered <- strings.Join(steps, ", ")
			return
		}
		answered <- "never paused"
	}

	go answer()
	out := ctlOK(t, "workflow", "run", "Buy")
	if got := <-answered; got != "Start success, Prepare success, Ask the boss waiting" {
		t.Errorf("over the API: %s", got)
	}
	has(t, out, "wait Ask the boss", "waits for a person: capi workflow execution wait approve ", "ok   Prepare", "ok   Done")
	if strings.Count(out, "ok   Prepare") != 1 || strings.Count(out, "wait Ask the boss") != 1 {
		t.Errorf("a step was told twice:\n%s", out)
	}

	began := time.Now()
	told := f.tool(t, "run_workflow", map[string]any{"workflow": "Buy"})
	has(t, told, `"step": "Prepare"`, `"status": "waiting"`, `"for": "a person to approve or reject"`, `"asks": "Buy it?"`, "/approval/")
	if time.Since(began) > 20*time.Second {
		t.Errorf("the agent was left waiting %s", time.Since(began))
	}
	go answer()
	<-answered
}

// The addresses that answer a paused run go to whoever may answer it. A
// read-only key, and a member who only looks, read the same run without them,
// whatever the steps did with the address.
func TestAddressesOfAPausedRunGoToWhoMayAnswer(t *testing.T) {
	f := ctlServer(t)
	f.api.MCP = true
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Buy", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
			{ID: "p", Type: "core.set", Name: "Write the e-mail", Params: map[string]any{"fields": []any{
				map[string]any{"name": "text", "value": "Buy it? {{ $execution.approvalUrl }}"},
				map[string]any{"name": "share", "value": "https://chat.example.com/?text={{ encodeURIComponent($execution.approvalUrl) }}"}}}},
			{ID: "a", Type: "core.approval", Name: "Ask the boss", Params: map[string]any{"message": "Buy it?", "showData": true}}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "p", TargetPort: "main"},
			{ID: "2", Source: "p", SourcePort: "main", Target: "a", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	if code := f.post(t, "/workflows/"+wf.ID+"/run", map[string]any{}); code != http.StatusAccepted {
		t.Fatalf("run: %d", code)
	}
	var id string
	for i := 0; id == ""; i++ {
		if ws := f.api.Engine.Waits(f.ws, ""); len(ws) > 0 {
			id = ws[0].ExecutionID
		} else if i > 400 {
			t.Fatal("the run never paused")
		}
		time.Sleep(10 * time.Millisecond)
	}
	secret := f.api.Engine.LinkToken(id)

	looker := &domain.User{Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(ctx, looker); err != nil {
		t.Fatal(err)
	}
	if err := f.st.UpsertMember(ctx, f.ws, looker.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	mint := func(user string, scopes []string, readOnly bool) string {
		token, hash, err := auth.NewToken("lf_")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.CreateAPIKey(ctx, user, "k", token[:10], hash, scopes, readOnly); err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, c := range []struct {
		who, user string
		readOnly  bool
		gets      bool
	}{{"the owner", f.admin.ID, false, true}, {"the owner's read-only key", f.admin.ID, true, false}, {"a viewer", looker.ID, false, false}} {
		for _, path := range []string{"/executions/" + id, "/waits?execution=" + id} {
			req, _ := http.NewRequest("GET", f.server+"/api/v1/workspaces/"+f.ws+path, nil)
			req.Header.Set("Authorization", "Bearer "+mint(c.user, []string{"api"}, c.readOnly))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != http.StatusOK || !json.Valid(b) || !strings.Contains(string(b), "/approval/"+id+"/") {
				t.Errorf("%s, %s: %d %s", c.who, path, res.StatusCode, b)
			}
			if got := strings.Contains(string(b), secret); got != c.gets {
				t.Errorf("%s, %s: has the address %v\n%s", c.who, path, got, b)
			}
		}
		told := f.toolAs(t, mint(c.user, []string{"mcp"}, c.readOnly), "get_execution", map[string]any{"execution": id})
		if got := strings.Contains(told, secret); got != c.gets || !strings.Contains(told, "a person to approve or reject") {
			t.Errorf("%s, over MCP: has the address %v\n%s", c.who, got, told)
		}
	}
	var ex struct {
		NodeRuns []struct {
			StartedAt string `json:"startedAt"`
		} `json:"nodeRuns"`
	}
	f.get(t, "/executions/"+id, &ex)
	for _, n := range ex.NodeRuns {
		if !strings.HasSuffix(n.StartedAt, "Z") {
			t.Errorf("a step of a run under way started at %s, not in UTC", n.StartedAt)
		}
	}
	if len(ex.NodeRuns) != 3 {
		t.Errorf("%d steps", len(ex.NodeRuns))
	}
}

// An external agent that saves an app is told what its visitors would miss: a
// link that leads nowhere, words in a setting no block reads, a table nobody
// made.
func TestAppsOfExternalAgentsAreLookedAt(t *testing.T) {
	f := ctlServer(t)
	f.api.MCP = true
	app := func(props map[string]any) map[string]any {
		return map[string]any{"app": map[string]any{"name": "Handbook", "pages": []any{map[string]any{"title": "Home", "path": "", "blocks": []any{
			map[string]any{"type": "card", "x": 0, "y": 0, "w": 6, "h": 3, "props": props},
		}}}}}
	}
	out := f.tool(t, "save_app", app(map[string]any{"title": "Steps", "summary": "What they do", "link": "/steps"}))
	for _, want := range []string{`"saved": "handbook"`, `a card has no \"summary\", so nobody sees it`, "/steps leads nowhere"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
	if out := f.tool(t, "save_app", app(map[string]any{"title": "Steps", "text": "What they do"})); strings.Contains(out, "look") {
		t.Errorf("nothing is wrong now: %s", out)
	}
	count := map[string]any{"app": map[string]any{"name": "Counts", "pages": []any{map[string]any{"title": "Home", "path": "", "blocks": []any{
		map[string]any{"type": "stat", "x": 0, "y": 0, "w": 4, "h": 2, "props": map[string]any{"label": "Orders", "table": "orders", "op": "count"}},
	}}}}}
	if out := f.tool(t, "save_app", count); !strings.Contains(out, `there is no table \"orders\" in this workspace`) {
		t.Errorf("nothing about the table: %s", out)
	}
	ctlOK(t, "table", "create", "orders", "--column", "total:number")
	if out := f.tool(t, "save_app", count); strings.Contains(out, "look") {
		t.Errorf("the table is there now: %s", out)
	}
}
