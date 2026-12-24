package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/mailbox"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/store"
)

// A trigger that cannot look for news starts no run: the workflow says so
// after a while, without the connection's values, until a check works.
func TestFailingChecksAreSaid(t *testing.T) {
	oldPause, oldMail := pollPause, native.ReadMail
	pollPause = 0
	defer func() { pollPause, native.ReadMail = oldPause, oldMail }()
	var mu sync.Mutex // the mailbox is also looked at when loaded
	var broken error
	set := func(err error) { mu.Lock(); broken = err; mu.Unlock() }
	native.ReadMail = func(context.Context, mailbox.Account, mailbox.Query) (mailbox.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		return mailbox.Result{Validity: 1, LastUID: 1}, broken
	}
	trig := &newsTrigger{}
	aw := store.ActiveWorkflow{Workflow: domain.Workflow{ID: "wf", WorkspaceID: "ws"}, Version: domain.WorkflowVersion{ID: "v1"}}
	mail := domain.Node{ID: "m", Type: "trigger.email", Credential: "c", Params: map[string]any{"minutes": 60.0}}
	chat := domain.Node{ID: "t", Type: "trigger.telegram", Credential: "c"}
	feed := domain.Node{ID: "f", Type: "trigger.feed", Params: map[string]any{"url": "http://127.0.0.1:1/feed"}}
	for _, c := range []struct {
		name string
		node domain.Node
		poll func(*Scheduler)
	}{
		{"mailbox", mail, func(s *Scheduler) { s.pollEmail(aw, mail) }},
		{"module", chat, func(s *Scheduler) { s.pollModule(aw, chat) }},
		{"feed", feed, func(s *Scheduler) { s.pollFeed(aw, feed) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			set(nil)
			aw.Version.Graph.Nodes = []domain.Node{c.node}
			s := New(&memStore{active: []store.ActiveWorkflow{aw}}, &queued{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			s.Secrets = func(context.Context, string, string) (map[string]any, error) {
				return map[string]any{"token": "made-up-token"}, nil
			}
			s.Poller = func(typ string) nodes.PollTrigger {
				if typ == "trigger.telegram" {
					return trig
				}
				return nil
			}
			if err := s.Reload(context.Background()); err != nil {
				t.Fatal(err)
			}
			s.cron.Stop()
			time.Sleep(20 * time.Millisecond) // the mailbox is looked at once when loaded
			down := errors.New("https://api.example.com/made-up-token/news: " + strings.Repeat("no answer ", 60))
			set(down)
			trig.err = down
			for range 4 {
				c.poll(s)
			}
			if s.ChecksFailing("wf") != nil {
				t.Error("said after a moment")
			}
			v, ok := s.checks.Load("wf/" + c.node.ID)
			if !ok {
				t.Fatal("not noted")
			}
			f := v.(store.Failing)
			f.Since = f.Since.Add(-checksAlert)
			s.checks.Store("wf/"+c.node.ID, f)
			got := s.ChecksFailing("wf")
			if got == nil || got.Runs != 4 || !got.Check || got.Error == "" || strings.Contains(got.Error, "made-up-token") || len([]rune(got.Error)) > maxCheckError+1 {
				t.Fatalf("%+v", got)
			}
			if s.ChecksFailing("other") != nil {
				t.Error("another workflow")
			}
			if c.name == "feed" {
				return // nothing answers at that address
			}
			set(nil)
			trig.err = nil
			c.poll(s)
			if s.ChecksFailing("wf") != nil {
				t.Error("still said after a check that worked")
			}
		})
	}
}
