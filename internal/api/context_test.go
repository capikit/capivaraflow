package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// A workspace without an AI provider is an ordinary state: asking how full
// the model's context is answers "nothing to measure", not a server error.
func TestContextWithoutProvider(t *testing.T) {
	f := ctlServer(t)
	call := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "W", CreatedBy: f.admin.ID}
	if err := f.st.CreateWorkflow(t.Context(), wf); err != nil {
		t.Fatal(err)
	}
	res := call("GET", "/workflows/"+wf.ID+"/conversation/context", "")
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("context without a provider: %d, want 204", res.StatusCode)
	}
}

// The workspace assistant answers on its own routes, about no workflow.
func TestWorkspaceAssistantRoutes(t *testing.T) {
	f := ctlServer(t)
	call := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	var conv struct {
		Conversation domain.Conversation `json:"conversation"`
		Messages     []domain.Message    `json:"messages"`
		Busy         bool                `json:"busy"`
	}
	res := call("GET", "/assistant/conversation", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("conversation: %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&conv); err != nil || conv.Conversation.ID == "" || conv.Conversation.WorkflowID != "" {
		t.Fatalf("conversation %+v (%v)", conv.Conversation, err)
	}
	// A turn that failed is told with the conversation, from the database.
	turn := domain.AgentTurn{WorkspaceID: f.ws, ConversationID: conv.Conversation.ID, UserID: f.admin.ID}
	if err := f.st.StartAgentTurn(t.Context(), &turn); err != nil {
		t.Fatal(err)
	}
	if err := f.st.EndAgentTurn(t.Context(), turn.ID, domain.TurnFailed, "the answer stopped coming", "silent"); err != nil {
		t.Fatal(err)
	}
	var told struct {
		LastError string             `json:"lastError"`
		Turns     []domain.AgentTurn `json:"turns"`
	}
	if err := json.NewDecoder(call("GET", "/assistant/conversation", "").Body).Decode(&told); err != nil ||
		told.LastError != "the answer stopped coming" || len(told.Turns) != 1 || told.Turns[0].Reason != "silent" {
		t.Fatalf("turns with the conversation: %+v (%v)", told, err)
	}
	if err := f.st.ClearConversation(t.Context(), conv.Conversation.ID); err != nil {
		t.Fatal(err)
	}
	if res := call("GET", "/assistant/conversation/context", ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("context without a provider: %d, want 204", res.StatusCode)
	}
	if res := call("POST", "/assistant/conversation/messages", `{"text":"  "}`); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty message: %d, want 400", res.StatusCode)
	}
	if res := call("POST", "/assistant/conversation/messages", `{"text":"hi","page":{"kind":"table","name":"orders"}}`); res.StatusCode != http.StatusAccepted {
		t.Fatalf("send: %d, want 202", res.StatusCode)
	}
	if res := call("POST", "/assistant/conversation/stop", `{}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("stop: %d", res.StatusCode)
	}
	if res := call("POST", "/assistant/conversation/compact", `{}`); res.StatusCode >= 500 {
		t.Fatalf("compact: %d", res.StatusCode)
	}
	cleared := false
	for i := 0; i < 100 && !cleared; i++ {
		cleared = call("POST", "/assistant/conversation/clear", `{}`).StatusCode == http.StatusNoContent
		if !cleared {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !cleared {
		t.Fatal("clear never succeeded")
	}
	// What does not resolve stops each route early, with a 4xx and no change.
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/workflows/no-such-workflow/conversation", ""},
		{"GET", "/workflows/no-such-workflow/conversation/context", ""},
		{"POST", "/workflows/no-such-workflow/conversation/messages", `{"text":"hi"}`},
		{"POST", "/workflows/no-such-workflow/conversation/compact", `{}`},
		{"POST", "/workflows/no-such-workflow/conversation/stop", `{}`},
		{"POST", "/workflows/no-such-workflow/conversation/clear", `{}`},
		{"POST", "/assistant/conversation/messages", `{"text":`},
		{"POST", "/assistant/conversation/compact", `{"focus":`},
		{"POST", "/assistant/conversation/messages", `{"text":"hi","providerId":"no-such-provider"}`},
		{"POST", "/assistant/conversation/compact", `{"providerId":"no-such-provider"}`},
		{"GET", "/assistant/conversation/context?providerId=no-such-provider", ""},
	} {
		if res := call(c.method, c.path, c.body); res.StatusCode < 400 || res.StatusCode >= 500 {
			t.Errorf("%s %s %s: %d, want a 4xx", c.method, c.path, c.body, res.StatusCode)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/assistant/events", nil)
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
	if ev, err := http.DefaultClient.Do(req); err != nil || ev.StatusCode != http.StatusOK {
		t.Fatalf("events: %v %v", ev, err)
	} else {
		ev.Body.Close()
	}
}
