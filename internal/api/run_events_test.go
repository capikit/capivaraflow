package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// follow opens the live events of the workspace's runs and hands over what
// it tells, until the test ends.
func (f *ctlFixture) follow(t *testing.T, ctx context.Context, token string) <-chan map[string]string {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/executions/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%v %v", err, res)
	}
	out := make(chan map[string]string, 64)
	go func() {
		defer res.Body.Close()
		for lines := bufio.NewScanner(res.Body); lines.Scan(); {
			var ev struct {
				Type string            `json:"type"`
				Data map[string]string `json:"data"`
			}
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && json.Unmarshal([]byte(data), &ev) == nil && ev.Type == "execution.changed" {
				out <- ev.Data
			}
		}
	}()
	return out
}

// Whoever has the list of runs open is told when one of them, of any
// workflow, is queued, begins, waits for somebody and ends. By then the list
// already says so.
func TestTheListOfRunsIsTold(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	called := &domain.Workflow{WorkspaceID: f.ws, Name: "Tell the store", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.called", Name: "Start"}, {ID: "n", Type: "core.noop", Name: "Tell"}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "n", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, called); err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Buy beans", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
			{ID: "a", Type: "core.approval", Name: "Ask Ana", Params: map[string]any{"message": "Buy 5 kg?"}},
			{ID: "c", Type: "flow.call", Name: "Tell them", Params: map[string]any{"workflowId": called.ID}}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "a", TargetPort: "main"},
			{ID: "2", Source: "a", SourcePort: "approved", Target: "c", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	viewer := &domain.User{ID: domain.NewID(), Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(ctx, viewer); err != nil {
		t.Fatal(err)
	}
	if err := f.st.UpsertMember(ctx, f.ws, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	told := f.follow(t, ctx, f.key(t, viewer.ID, "viewer"))

	if code := f.post(t, "/workflows/"+wf.ID+"/run", map[string]any{}); code >= 300 {
		t.Fatalf("run: %d", code)
	}
	seen := map[string][]string{}
	for end := time.After(20 * time.Second); !slices.Contains(seen[wf.ID], "success"); {
		select {
		case ev := <-told:
			seen[ev["workflowId"]] = append(seen[ev["workflowId"]], ev["status"])
			var list []struct{ ID, Status string }
			f.get(t, "/executions", &list)
			if !slices.ContainsFunc(list, func(e struct{ ID, Status string }) bool { return e.ID == ev["executionId"] }) {
				t.Errorf("told of a run the list does not have: %v", ev)
			}
			if ev["status"] != "waiting" {
				continue
			}
			if list[0].Status != "waiting" {
				t.Errorf("the list says %s", list[0].Status)
			}
			if code := f.post(t, "/waits/"+f.api.Engine.Waits(f.ws, "")[0].ID, map[string]any{"decision": "approved"}); code >= 300 {
				t.Fatalf("the answer: %d", code)
			}
		case <-end:
			t.Fatalf("told only %v", seen)
		}
	}
	if got := strings.Join(seen[wf.ID], " "); got != "queued running waiting running success" {
		t.Errorf("the run: %s", got)
	}
	if got := strings.Join(seen[called.ID], " "); got != "running success" {
		t.Errorf("the workflow it called: %s", got)
	}
}

// The runs of a workspace are told to its members only.
func TestRunsAreToldToMembers(t *testing.T) {
	f := ctlServer(t)
	other := &domain.User{ID: domain.NewID(), Email: "ana@example.com", Name: "Ana Lima"}
	if err := f.st.CreateUser(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	at := f.server + "/api/v1/workspaces/" + f.ws + "/executions/events"
	for who, c := range map[string]struct {
		token string
		want  []int
	}{"nobody": {"", []int{401}}, "somebody else": {f.key(t, other.ID, "other"), []int{403, 404}}} {
		if code, body := send(t, "GET", at, "", bearer(c.token)); !slices.Contains(c.want, code) {
			t.Errorf("%s: %d %s", who, code, body)
		}
	}
}
