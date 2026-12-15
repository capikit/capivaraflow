package scheduler

import (
	"context"
	"fmt"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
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
