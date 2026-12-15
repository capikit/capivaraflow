package scheduler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/store"
)

type memStore struct {
	mu    sync.Mutex
	state map[string]any
}

func (m *memStore) ActiveWorkflows(context.Context) ([]store.ActiveWorkflow, error) { return nil, nil }
func (m *memStore) TriggerState(context.Context, string, string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, nil
}
func (m *memStore) SaveTriggerState(_ context.Context, _, _ string, st map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = st
	return nil
}

type queued struct{ runs []*domain.Execution }

func (q *queued) Submit(_ context.Context, ex *domain.Execution) error {
	q.runs = append(q.runs, ex)
	return nil
}

// The first check only notes where the bot's messages are; after it each
// new message starts one run, once, and only from the chosen chat.
func TestTelegramTrigger(t *testing.T) {
	msg := func(id int, chat int, text string) map[string]any {
		return map[string]any{"update_id": id, "message": map[string]any{"message_id": id, "text": text,
			"chat": map[string]any{"id": chat, "type": "private"}, "from": map[string]any{"id": chat, "first_name": "Ana"}}}
	}
	pending := []map[string]any{msg(10, 7, "old")}
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off := r.URL.Query().Get("offset")
		offsets = append(offsets, off)
		var out []map[string]any
		for _, u := range pending {
			if off == "-1" || off == "" || float64(u["update_id"].(int)) >= atof(off) {
				out = append(out, u)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": out})
	}))
	defer srv.Close()
	old, oldWait := native.TelegramAPI, telegramWait
	native.TelegramAPI, telegramWait = srv.URL, 0
	defer func() { native.TelegramAPI, telegramWait = old, oldWait }()

	st, q := &memStore{}, &queued{}
	s := New(st, q, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Secrets = func(context.Context, string, string) (map[string]any, error) {
		return map[string]any{"token": "T"}, nil
	}
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	n := domain.Node{ID: "t", Type: "trigger.telegram", Credential: "c1", Params: map[string]any{"chatId": "7"}}

	s.pollTelegram(aw, n)
	if len(q.runs) != 0 || st.state["offset"] != float64(11) {
		t.Fatalf("first check: runs=%d state=%v", len(q.runs), st.state)
	}
	pending = append(pending, msg(11, 7, "hello"), msg(12, 8, "someone else"))
	s.pollTelegram(aw, n)
	if len(q.runs) != 1 || q.runs[0].TriggerData["text"] != "hello" || q.runs[0].TriggerData["chatId"] != "7" || q.runs[0].StartNode != "t" {
		t.Fatalf("runs: %+v", q.runs)
	}
	if st.state["offset"] != float64(13) {
		t.Fatalf("offset %v", st.state["offset"])
	}
	s.pollTelegram(aw, n)
	if len(q.runs) != 1 {
		t.Fatal("a message started two runs")
	}
	_ = time.Second
}

func atof(s string) float64 {
	var f float64
	_ = json.Unmarshal([]byte(s), &f)
	return f
}
