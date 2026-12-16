package scheduler

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/mailbox"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/store"
)

// The mailbox trigger starts nothing for mail that was already there, one
// run for what arrives after, never twice, and starts over when the server
// renumbers the folder.
func TestEmailTrigger(t *testing.T) {
	box := struct {
		validity uint32
		uids     []uint32
	}{validity: 9, uids: []uint32{1, 2}}
	old := native.ReadMail
	defer func() { native.ReadMail = old }()
	native.ReadMail = func(_ context.Context, a mailbox.Account, q mailbox.Query) (mailbox.Result, error) {
		if a.Host != "mail.example.test" || q.Folder != "Orders" {
			t.Errorf("read %q on %q", q.Folder, a.Host)
		}
		res := mailbox.Result{Validity: box.validity}
		for _, u := range box.uids {
			res.LastUID = u
			if u > q.AfterUID {
				res.Messages = append(res.Messages, map[string]any{"uid": float64(u), "subject": "n"})
			}
		}
		return res, nil
	}
	st, q := &memStore{}, &queued{}
	s := New(st, q, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Secrets = func(context.Context, string, string) (map[string]any, error) {
		return map[string]any{"host": "mail.example.test", "username": "u", "password": "p"}, nil
	}
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	n := domain.Node{ID: "t", Type: "trigger.email", Credential: "c1", Params: map[string]any{"folder": "Orders"}}

	s.pollEmail(aw, n) // first check: only notes where the folder is
	s.pollEmail(aw, n) // nothing new
	if len(q.runs) != 0 {
		t.Fatalf("old mail started %d runs", len(q.runs))
	}
	box.uids = append(box.uids, 3, 4)
	s.pollEmail(aw, n)
	if len(q.runs) != 1 {
		t.Fatalf("new mail: %d runs", len(q.runs))
	}
	if msgs, _ := q.runs[0].TriggerData["messages"].([]any); len(msgs) != 2 || q.runs[0].StartNode != "t" {
		t.Fatalf("run: %+v", q.runs[0].TriggerData)
	}
	s.pollEmail(aw, n)
	if len(q.runs) != 1 {
		t.Fatalf("the same mail started a second run")
	}
	// The server renumbers the folder: nothing starts, the new place is kept.
	box.validity, box.uids = 10, []uint32{1}
	s.pollEmail(aw, n)
	box.uids = append(box.uids, 2)
	s.pollEmail(aw, n)
	if len(q.runs) != 2 {
		t.Fatalf("after renumbering: %d runs", len(q.runs))
	}
}
