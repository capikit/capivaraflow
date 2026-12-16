package scheduler

import (
	"capivaraflow/internal/mailbox"
	"context"
	"fmt"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/store"
)

// Form is a published hosted form (a trigger.form step of an active
// workflow).
type Form struct {
	WorkspaceID string
	WorkflowID  string
	VersionID   string
	NodeID      string
	Params      map[string]any
	Graph       domain.Graph
}

// Form looks up a published form by path.
func (s *Scheduler) Form(path string) (Form, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.forms[NormalizePath(path)]
	return f, ok
}

func numParam(p map[string]any, k string, def float64) float64 {
	switch v := p[k].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case string:
		var f float64
		if _, err := fmt.Sscan(v, &f); err == nil {
			return f
		}
	}
	return def
}

// pollFeed checks a trigger.feed step's feed and starts a run with the
// entries it has not seen. The ids it saw are kept in the database, so a
// restart does not start runs for old entries again.
func (s *Scheduler) pollFeed(aw store.ActiveWorkflow, n domain.Node) {
	key := aw.Workflow.ID + "/" + n.ID
	if _, busy := s.polls.LoadOrStore(key, true); busy {
		return // the previous check is still running
	}
	defer s.polls.Delete(key)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	url := param(n.Params, "url", "")
	state, err := s.store.TriggerState(ctx, aw.Workflow.ID, n.ID)
	if err != nil {
		s.log.Warn("feed state", "workflow", aw.Workflow.ID, "error", err)
		return
	}
	f, err := core.FetchFeed(ctx, url)
	if err != nil {
		s.log.Warn("feed check failed", "workflow", aw.Workflow.ID, "node", n.Name, "error", err)
		return
	}
	var seen []string
	firstCheck := state == nil || state["url"] != url
	if !firstCheck {
		if list, ok := state["seen"].([]any); ok {
			for _, v := range list {
				seen = append(seen, fmt.Sprint(v))
			}
		}
	}
	fresh, remember := core.NewFeedEntries(f, url, seen, int(numParam(n.Params, "maxPerCheck", 20)))
	if err := s.store.SaveTriggerState(ctx, aw.Workflow.ID, n.ID, map[string]any{"url": url, "seen": remember}); err != nil {
		s.log.Warn("feed state", "workflow", aw.Workflow.ID, "error", err)
		return
	}
	if len(fresh) == 0 || (firstCheck && param(n.Params, "firstCheck", "skip") == "skip") {
		return
	}
	entries := make([]any, len(fresh))
	for i, e := range fresh {
		entries[i] = e
	}
	vid := aw.Version.ID
	ex := &domain.Execution{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: &vid,
		Mode: domain.ModeSchedule, Graph: aw.Version.Graph, StartNode: n.ID,
		TriggerData: map[string]any{"entries": entries, "feed": map[string]any{"title": f.Title, "url": url}}}
	if err := s.sub.Submit(context.Background(), ex); err != nil {
		s.log.Error("feed execution failed to queue", "workflow", aw.Workflow.ID, "error", err)
	}
}

// telegramWait is how long one check waits for a message.
var telegramWait = 20 * time.Second

// pollTelegram reads the new messages of a trigger.telegram step's bot and
// starts one run for each. The number of the last update read is kept in the
// database, so no message starts two runs and none is lost in a restart.
// The first check only notes where the bot's messages are, so what was
// written before the workflow was active starts nothing.
func (s *Scheduler) pollTelegram(aw store.ActiveWorkflow, n domain.Node) {
	key := aw.Workflow.ID + "/" + n.ID
	if _, busy := s.polls.LoadOrStore(key, true); busy {
		return
	}
	defer s.polls.Delete(key)
	if s.Secrets == nil || n.Credential == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), telegramWait+30*time.Second)
	defer cancel()
	fail := func(what string, err error) {
		s.log.Warn("telegram trigger: "+what, "workflow", aw.Workflow.ID, "node", n.Name, "error", err)
		time.Sleep(10 * time.Second) // not every tick while it fails
	}
	cred, err := s.Secrets(ctx, aw.Workflow.WorkspaceID, n.Credential)
	if err != nil {
		fail("connection", err)
		return
	}
	token, _ := cred["token"].(string)
	state, err := s.store.TriggerState(ctx, aw.Workflow.ID, n.ID)
	if err != nil {
		fail("state", err)
		return
	}
	save := func(offset int64) bool {
		err := s.store.SaveTriggerState(ctx, aw.Workflow.ID, n.ID, map[string]any{"credential": n.Credential, "offset": float64(offset)})
		if err != nil {
			fail("state", err)
		}
		return err == nil
	}
	if state == nil || state["credential"] != n.Credential {
		ups, err := native.TelegramUpdates(ctx, token, -1, 0)
		if err != nil {
			fail("first check", err)
			return
		}
		next := int64(1)
		if len(ups) > 0 {
			next = native.TelegramUpdateID(ups[len(ups)-1]) + 1
		}
		save(next)
		return
	}
	offset := int64(numParam(state, "offset", 0))
	ups, err := native.TelegramUpdates(ctx, token, offset, telegramWait)
	if err != nil {
		fail("check", err)
		return
	}
	only := param(n.Params, "chatId", "")
	for _, u := range ups {
		// Saved before the run is queued: a message may be missed in a
		// crash, never answered twice.
		if !save(native.TelegramUpdateID(u) + 1) {
			return
		}
		item, ok := native.TelegramMessage(u)
		if !ok || (only != "" && item["chatId"] != only) {
			continue
		}
		vid := aw.Version.ID
		ex := &domain.Execution{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: &vid,
			Mode: domain.ModeSchedule, Graph: aw.Version.Graph, StartNode: n.ID, TriggerData: item}
		if err := s.sub.Submit(context.Background(), ex); err != nil {
			s.log.Error("telegram execution failed to queue", "workflow", aw.Workflow.ID, "error", err)
		}
	}
}

// pollEmail reads what arrived in a trigger.email step's folder since the
// last check and starts one run with it. The last message seen is kept in
// the database. The first check only notes where the folder is, so mail
// that was there before the workflow was active starts nothing.
func (s *Scheduler) pollEmail(aw store.ActiveWorkflow, n domain.Node) {
	key := aw.Workflow.ID + "/" + n.ID
	if _, busy := s.polls.LoadOrStore(key, true); busy {
		return
	}
	defer s.polls.Delete(key)
	if s.Secrets == nil || n.Credential == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	warn := func(what string, err error) {
		s.log.Warn("mailbox trigger: "+what, "workflow", aw.Workflow.ID, "node", n.Name, "error", err)
	}
	cred, err := s.Secrets(ctx, aw.Workflow.WorkspaceID, n.Credential)
	if err != nil {
		warn("connection", err)
		return
	}
	state, err := s.store.TriggerState(ctx, aw.Workflow.ID, n.ID)
	if err != nil {
		warn("state", err)
		return
	}
	folder := param(n.Params, "folder", "INBOX")
	acc := native.MailAccount(cred)
	save := func(validity, last uint32) bool {
		err := s.store.SaveTriggerState(ctx, aw.Workflow.ID, n.ID, map[string]any{"credential": n.Credential, "folder": folder,
			"validity": float64(validity), "last": float64(last)})
		if err != nil {
			warn("state", err)
		}
		return err == nil
	}
	known := state != nil && state["credential"] == n.Credential && state["folder"] == folder
	if !known {
		res, err := native.ReadMail(ctx, acc, mailbox.Query{Folder: folder, AfterUID: ^uint32(0) - 1})
		if err != nil {
			warn("first check", err)
			return
		}
		save(res.Validity, res.LastUID)
		return
	}
	last := uint32(numParam(state, "last", 0))
	res, err := native.ReadMail(ctx, acc, mailbox.Query{Folder: folder, AfterUID: last, Limit: int(numParam(n.Params, "maxPerCheck", 20))})
	if err != nil {
		warn("check", err)
		return
	}
	if res.Validity != uint32(numParam(state, "validity", 0)) {
		// The server renumbered the folder: start again from where it is now.
		save(res.Validity, res.LastUID)
		return
	}
	if len(res.Messages) == 0 {
		return
	}
	newest := last
	msgs := make([]any, len(res.Messages))
	for i, m := range res.Messages {
		msgs[i] = m
		if uid, _ := m["uid"].(float64); uint32(uid) > newest {
			newest = uint32(uid)
		}
	}
	// Saved before the run is queued: a message may be missed in a crash,
	// never started twice.
	if !save(res.Validity, newest) {
		return
	}
	vid := aw.Version.ID
	ex := &domain.Execution{WorkspaceID: aw.Workflow.WorkspaceID, WorkflowID: aw.Workflow.ID, VersionID: &vid,
		Mode: domain.ModeSchedule, Graph: aw.Version.Graph, StartNode: n.ID, TriggerData: map[string]any{"messages": msgs}}
	if err := s.sub.Submit(context.Background(), ex); err != nil {
		s.log.Error("mailbox execution failed to queue", "workflow", aw.Workflow.ID, "error", err)
	}
}
