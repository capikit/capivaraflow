package scheduler

import (
	"io"
	"log/slog"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

// A paused scheduler starts nothing by itself, and still knows the addresses
// that calls and forms arrive at.
func TestPausedStartsNothingByItself(t *testing.T) {
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	aw.Version.Graph.Nodes = []domain.Node{
		{ID: "clock", Type: "trigger.schedule", Params: map[string]any{"mode": "interval", "minutes": 1.0}},
		{ID: "feed", Type: "trigger.feed", Params: map[string]any{"minutes": 1.0, "url": "http://feed.invalid/x"}},
		{ID: "mail", Type: "trigger.email", Credential: "c1"},
		{ID: "chat", Type: "trigger.telegram", Credential: "c1"},
		{ID: "hook", Type: "trigger.webhook", Params: map[string]any{"path": "orders", "method": "POST"}},
	}
	for _, paused := range []bool{false, true} {
		s := New(&memStore{active: []store.ActiveWorkflow{aw}}, &queued{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		s.Paused = paused
		s.Poller = func(typ string) nodes.PollTrigger {
			if typ != "trigger.telegram" {
				return nil
			}
			return &newsTrigger{}
		}
		if err := s.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		entries := len(s.cron.Entries())
		s.cron.Stop()
		if _, ok := s.Webhook("orders"); !ok {
			t.Errorf("paused %v: the address orders is not answered", paused)
		}
		if paused && (entries != 0 || s.NextTry(t.Context(), "wf") != nil) {
			t.Errorf("paused: %d things still start by themselves", entries)
		}
		if !paused && entries < 3 {
			t.Errorf("not paused: only %d things start by themselves", entries)
		}
	}
}
