package scheduler

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// slowStore answers with the version published when it was asked, and gives
// the first answer only when told to.
type slowStore struct {
	memStore
	mu      sync.Mutex
	version string
	asks    int
	asked   chan struct{} // the first question arrived
	answer  chan struct{} // the first answer may go
}

func (m *slowStore) publish(version string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.version = version
}

func (m *slowStore) ActiveWorkflows(context.Context) ([]store.ActiveWorkflow, error) {
	m.mu.Lock()
	aw := store.ActiveWorkflow{}
	aw.Workflow.ID, aw.Workflow.WorkspaceID, aw.Version.ID = "wf", "ws", m.version
	aw.Version.Graph.Nodes = []domain.Node{{ID: "a", Type: "trigger.webhook", Params: map[string]any{"path": "orders"}}}
	m.asks++
	first := m.asks == 1
	m.mu.Unlock()
	if first {
		close(m.asked)
		<-m.answer
	}
	return []store.ActiveWorkflow{aw}, nil
}

// Two versions published close to each other: the last one is what runs, also
// when reading the triggers for the first one takes longer.
func TestTheLastPublishedRuns(t *testing.T) {
	st := &slowStore{version: "v1", asked: make(chan struct{}), answer: make(chan struct{})}
	s := New(st, &queued{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer func() { s.cron.Stop() }()
	reload := func(done chan<- error) { done <- s.Reload(context.Background()) }

	first, second := make(chan error, 1), make(chan error, 1)
	go reload(first)
	<-st.asked
	st.publish("v2")
	go reload(second)
	select {
	case err := <-second:
		second <- err
	case <-time.After(100 * time.Millisecond): // it waits for the first
	}
	close(st.answer)
	for _, done := range []chan error{first, second} {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if h, ok := s.Webhook("orders"); !ok || h.VersionID != "v2" {
		t.Errorf("a call runs %q, want v2", h.VersionID)
	}
}
