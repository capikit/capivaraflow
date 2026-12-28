package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

type memStore struct {
	mu     sync.Mutex
	state  map[string]any
	active []store.ActiveWorkflow
}

func (m *memStore) FailureStreak(context.Context, string, string, string) (store.Failing, error) {
	return store.Failing{}, nil
}
func (m *memStore) ActiveWorkflows(context.Context) ([]store.ActiveWorkflow, error) {
	return m.active, nil
}
func (m *memStore) TriggerState(context.Context, string, string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, nil
}
func (m *memStore) SaveTriggerState(_ context.Context, _, _ string, st map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// As it comes back from the database.
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	m.state = nil
	return json.Unmarshal(b, &m.state)
}

type queued struct{ runs []*domain.Execution }

func (q *queued) Submit(_ context.Context, ex *domain.Execution) error {
	q.runs = append(q.runs, ex)
	return nil
}

// newsTrigger answers what the test gives it and keeps the state it was asked with.
type newsTrigger struct {
	nodes.Node
	news  []nodes.News
	err   error
	asked []map[string]any
}

func (n *newsTrigger) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "trigger.telegram", Credentials: []string{"telegramApi"}}
}
func (n *newsTrigger) Poll(_ context.Context, _, _, state map[string]any) ([]nodes.News, error) {
	n.asked = append(n.asked, state)
	return n.news, n.err
}

// The first check with a connection only notes where the news are; after it
// each event starts one run, and what the trigger remembers is saved first.
func TestModuleTriggerAsksForNews(t *testing.T) {
	old := pollPause
	pollPause = 0
	defer func() { pollPause = old }()
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	n := domain.Node{ID: "t", Type: "trigger.telegram", Credential: "c1"}
	aw.Version.Graph.Nodes = []domain.Node{n}
	st, q, trig := &memStore{active: []store.ActiveWorkflow{aw}}, &queued{}, &newsTrigger{}
	s := New(st, q, slog.New(slog.NewTextHandler(io.Discard, nil)))
	secrets := error(nil)
	s.Secrets = func(context.Context, string, string) (map[string]any, error) {
		return map[string]any{"token": "T"}, secrets
	}
	s.Poller = func(typ string) nodes.PollTrigger {
		if typ != "trigger.telegram" {
			return nil
		}
		return trig
	}
	news := func(offset float64, text string) nodes.News {
		x := nodes.News{State: map[string]any{"offset": offset}}
		if text != "" {
			x.Event = domain.Item{"text": text}
		}
		return x
	}

	trig.news = []nodes.News{news(11, "from before")}
	s.pollModule(aw, n)
	if len(q.runs) != 0 || trig.asked[0] != nil || st.state["offset"] != 11.0 || st.state["credential"] != "c1" {
		t.Fatalf("first check: runs=%d asked=%v state=%v", len(q.runs), trig.asked, st.state)
	}
	trig.news = []nodes.News{news(12, "hello"), news(13, "")}
	s.pollModule(aw, n)
	if len(q.runs) != 1 || q.runs[0].TriggerData["text"] != "hello" || q.runs[0].StartNode != "t" || st.state["offset"] != 13.0 {
		t.Fatalf("runs=%+v state=%v", q.runs, st.state)
	}
	// The state saved before Telegram was a module is the same one.
	if trig.asked[1]["offset"] != 11.0 {
		t.Errorf("asked with %v", trig.asked[1])
	}

	// Another connection starts from where that account is now.
	other := n
	other.Credential = "c2"
	trig.news = []nodes.News{news(90, "someone else's")}
	s.pollModule(aw, other)
	if len(q.runs) != 1 || trig.asked[2] != nil || st.state["credential"] != "c2" {
		t.Errorf("another connection: runs=%d state=%v", len(q.runs), st.state)
	}

	// Failures start nothing and keep what is remembered.
	trig.err = errors.New("no answer")
	s.pollModule(aw, other)
	secrets = errors.New("gone")
	s.pollModule(aw, other)
	n.Credential = ""
	s.pollModule(aw, n) // no connection chosen: not asked
	if len(q.runs) != 1 || len(trig.asked) != 4 || st.state["offset"] != 90.0 {
		t.Errorf("after failures: runs=%d asked=%d state=%v", len(q.runs), len(trig.asked), st.state)
	}

	// An active workflow keeps the trigger's module from being removed.
	if err := s.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.HooksInUse([]string{"trigger.telegram"}); got != 1 {
		t.Errorf("in use: %d", got)
	}
}
