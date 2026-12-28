package api

import (
	"context"
	"testing"

	"capivaraflow/internal/domain"
)

// Whoever hears that a version is published may call its address at once:
// that version is the one that runs. One that is switched off starts no
// more, from the moment the answer says so.
func TestAPublishedVersionRunsAtOnce(t *testing.T) {
	f := ctlServer(t)
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Orders", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "a", Type: "trigger.webhook", Name: "Order", Params: map[string]any{"path": "orders"}}},
	}}
	if err := f.st.CreateWorkflow(context.Background(), wf); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if code := f.post(t, "/workflows/"+wf.ID+"/publish", map[string]any{}); code != 200 {
			t.Fatalf("publish: %d", code)
		}
		h, ok := f.api.Scheduler.Webhook("orders")
		now, err := f.st.Workflow(context.Background(), f.ws, wf.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || now.PublishedVersionID == nil || h.VersionID != *now.PublishedVersionID {
			t.Fatalf("published %v, and a call runs %q", now.PublishedVersionID, h.VersionID)
		}
	}
	if code := f.post(t, "/workflows/"+wf.ID+"/activate", map[string]any{"active": false}); code != 200 {
		t.Fatalf("switching it off: %d", code)
	}
	if _, ok := f.api.Scheduler.Webhook("orders"); ok {
		t.Error("switched off, and a call still starts it")
	}
}
