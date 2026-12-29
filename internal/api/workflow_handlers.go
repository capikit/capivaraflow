package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

func (s *Server) nodeTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Engine.Registry().List())
}

func (s *Server) credentialTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Engine.Registry().Credentials())
}

func (s *Server) loadWorkflow(w http.ResponseWriter, r *http.Request) (domain.Workflow, bool) {
	wf, err := s.Store.Workflow(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return wf, false
	}
	return wf, true
}

func (s *Server) listWorkflows(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListWorkflows(r.Context(), wsID(r), r.URL.Query().Get("projectId"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.WorkflowSummary{}
	}
	for i, wf := range list {
		list[i].Failing = s.failing(r, wf.ID, wf.Active, wf.Failing)
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createWorkflow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Graph       *domain.Graph `json:"graph"`
		ProjectID   string        `json:"projectId"`
		FolderID    string        `json:"folderId"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "Untitled workflow"
	}
	pid, fid, err := s.location(r.Context(), wsID(r), in.ProjectID, in.FolderID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	wf := &domain.Workflow{WorkspaceID: wsID(r), ProjectID: pid, FolderID: fid, Name: strings.TrimSpace(in.Name), Description: in.Description, CreatedBy: userFrom(r).ID}
	if in.Graph != nil {
		if err := in.Graph.Validate(); err != nil {
			s.fail(w, r, err)
			return
		}
		wf.Graph = in.Graph.Clone()
		if err := s.keepSecrets(&wf.Graph, nil); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Store.CreateWorkflow(r.Context(), wf); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditWorkflow(r, "workflow.create", *wf, nil)
	writeJSON(w, http.StatusCreated, s.redactWorkflow(*wf))
}

// failing adds what only the scheduler knows to a workflow's failed runs:
// when its schedule tries again, or that its checks for news fail.
func (s *Server) failing(r *http.Request, id string, active bool, runs *store.Failing) *store.Failing {
	if runs != nil {
		runs.NextTry = s.Scheduler.NextTry(r.Context(), id)
		return runs
	}
	if !active {
		return nil
	}
	return s.Scheduler.ChecksFailing(id)
}

func (s *Server) getWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	out := struct {
		domain.Workflow
		// Failing is set while the published version keeps failing.
		Failing *store.Failing `json:"failing,omitempty"`
	}{Workflow: s.redactWorkflow(wf), Failing: s.failing(r, wf.ID, wf.Active, s.Store.FailingOf(r.Context(), wf.ID, wf.Active, wf.PublishedVersionID))}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) updateWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		ProjectID   *string `json:"projectId"`
		FolderID    *string `json:"folderId"`
		// ErrorWorkflowID names the workflow called when a run fails ("" clears).
		ErrorWorkflowID *string `json:"errorWorkflowId"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ErrorWorkflowID != nil {
		id := strings.TrimSpace(*in.ErrorWorkflowID)
		if id == wf.ID {
			s.fail(w, r, domain.Invalid("errorWorkflowId", "a workflow cannot be its own error workflow"))
			return
		}
		if id != "" {
			if _, err := s.Store.Workflow(r.Context(), wsID(r), id); err != nil {
				s.fail(w, r, domain.Invalid("errorWorkflowId", "the error workflow is not a workflow of this workspace"))
				return
			}
		}
		if err := s.Store.SetErrorWorkflow(r.Context(), wf.ID, id); err != nil {
			s.fail(w, r, err)
			return
		}
		wf.ErrorWorkflowID = id
	}
	if in.ProjectID != nil || in.FolderID != nil {
		pid, fid := wf.ProjectID, wf.FolderID
		if in.ProjectID != nil {
			pid, fid = *in.ProjectID, ""
		}
		if in.FolderID != nil {
			fid = *in.FolderID
		}
		pid, fid, err := s.location(r.Context(), wsID(r), pid, fid)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if err := s.Store.MoveWorkflow(r.Context(), wsID(r), wf.ID, pid, fid); err != nil {
			s.fail(w, r, err)
			return
		}
		wf.ProjectID, wf.FolderID = pid, fid
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		wf.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		wf.Description = *in.Description
	}
	if err := s.Store.UpdateWorkflowMeta(r.Context(), wf.ID, wf.Name, wf.Description); err != nil {
		s.fail(w, r, err)
		return
	}
	changes := map[string]any{}
	if in.ProjectID != nil || in.FolderID != nil {
		changes["projectId"], changes["folderId"] = wf.ProjectID, wf.FolderID
	}
	if in.Name != nil {
		changes["name"] = wf.Name
	}
	if in.Description != nil {
		changes["description"] = true
	}
	if in.ErrorWorkflowID != nil {
		changes["errorWorkflowId"] = wf.ErrorWorkflowID
	}
	s.auditWorkflow(r, "workflow.update", wf, changes)
	s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.meta", map[string]any{"name": wf.Name, "description": wf.Description, "errorWorkflowId": wf.ErrorWorkflowID})
	writeJSON(w, http.StatusOK, s.redactWorkflow(wf))
}

func (s *Server) deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	if !s.releaseInfra(w, r, wf) {
		return
	}
	if err := s.Store.DeleteWorkflow(r.Context(), wsID(r), wf.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditWorkflow(r, "workflow.delete", wf, nil)
	s.reloadTriggers()
	w.WriteHeader(http.StatusNoContent)
}

// saveGraph replaces the draft (used by manual edits in the canvas).
func (s *Server) saveGraph(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision int          `json:"revision"`
		Graph    domain.Graph `json:"graph"`
	}
	if !decode(w, r, &in) {
		return
	}
	g := in.Graph.Clone()
	if err := s.keepSecrets(&g, &wf.Graph); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := g.Validate(); err != nil {
		s.fail(w, r, err)
		return
	}
	rev, err := s.Store.SaveWorkflowGraph(r.Context(), wf.ID, in.Revision, g)
	if errors.Is(err, domain.ErrConflict) {
		cur, _ := s.Store.Workflow(r.Context(), wsID(r), wf.ID)
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "conflict",
			"message": "the workflow changed in the meantime"}, "workflow": s.redactWorkflow(cur)})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditWorkflow(r, "workflow.save", wf, map[string]any{"revision": rev, "nodes": len(g.Nodes)})
	s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.updated", map[string]any{"graph": s.redactGraph(g), "revision": rev, "by": "user", "userId": userFrom(r).ID})
	writeJSON(w, http.StatusOK, map[string]any{"revision": rev, "graph": s.redactGraph(g)})
}

// patchGraph applies patch operations from the UI with automatic retry on
// concurrent changes (the agent may be editing at the same time).
func (s *Server) patchGraph(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Operations []domain.PatchOp `json:"operations"`
		// DryRun applies the operations to Graph (or to the saved draft when
		// absent) and answers the result without saving: the editor uses it
		// while auto-save is off, so the rules of a patch live in one place.
		DryRun bool          `json:"dryRun"`
		Graph  *domain.Graph `json:"graph"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DryRun {
		wf, ok := s.loadWorkflow(w, r)
		if !ok {
			return
		}
		base := wf.Graph
		if in.Graph != nil {
			base = in.Graph.Clone()
		}
		s.Engine.Registry().Imply(base, in.Operations, s.workflowRef(r.Context(), wsID(r)))
		next, res, err := domain.ApplyPatch(base, in.Operations, s.Engine.Registry().Ports)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		// A graph the editor sent holds only what the editor already has
		// (stored secrets come to it as the mark): answering it as it is keeps
		// a newly typed secret for the save that follows. The saved draft is
		// the server's, so its secrets are hidden.
		if in.Graph == nil {
			next = s.redactGraph(next)
		}
		writeJSON(w, http.StatusOK, map[string]any{"revision": wf.Revision, "graph": next, "created": res.CreatedNodeIDs})
		return
	}
	for attempt := 0; attempt < 3; attempt++ {
		wf, ok := s.loadWorkflow(w, r)
		if !ok {
			return
		}
		s.Engine.Registry().Imply(wf.Graph, in.Operations, s.workflowRef(r.Context(), wsID(r))) // cron alone means mode cron
		next, res, err := domain.ApplyPatch(wf.Graph, in.Operations, s.Engine.Registry().Ports)
		if err == nil {
			err = s.keepSecrets(&next, &wf.Graph)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		rev, err := s.Store.SaveWorkflowGraph(r.Context(), wf.ID, wf.Revision, next)
		if errors.Is(err, domain.ErrConflict) {
			continue
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		ops := make([]string, 0, len(in.Operations))
		for _, o := range in.Operations {
			ops = append(ops, string(o.Op))
		}
		s.auditWorkflow(r, "workflow.patch", wf, map[string]any{"revision": rev, "ops": ops})
		s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.updated", map[string]any{"graph": s.redactGraph(next), "revision": rev, "by": "user", "userId": userFrom(r).ID})
		writeJSON(w, http.StatusOK, map[string]any{"revision": rev, "graph": s.redactGraph(next), "created": res.CreatedNodeIDs})
		return
	}
	writeError(w, http.StatusConflict, "conflict", "the workflow kept changing; try again")
}

// reloadTriggers puts in force which workflows start, and in which version.
// The answer waits for it: whoever hears that a version is published may call
// its address at once, and one that was switched off starts no more.
func (s *Server) reloadTriggers() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.Scheduler.Reload(ctx); err != nil {
		s.Log.Error("reload triggers", "error", err)
	}
}

func (s *Server) publish(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	var in struct {
		Message  string `json:"message"`
		Activate *bool  `json:"activate"`
		// TurnOff names containers no step declares any more, to turn off
		// instead of leaving them running.
		TurnOff []string `json:"turnOff"`
	}
	if !decodeOptional(w, r, &in) {
		return
	}
	v, left, err := s.publishWorkflow(r, &wf, in.Message, in.Activate == nil || *in.Activate, in.TurnOff...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": s.redactVersion(v), "workflow": s.redactWorkflow(wf), "released": nonNil(left)})
}

// publishWorkflow snapshots the draft as a new version and, when asked,
// activates its triggers. left are the resources its steps no longer
// declare, which stay; the containers turnOff names among them are turned
// off.
func (s *Server) publishWorkflow(r *http.Request, wf *domain.Workflow, message string, activate bool, turnOff ...string) (v domain.WorkflowVersion, left []infra.Outcome, err error) {
	if len(wf.Graph.Nodes) == 0 {
		return v, nil, domain.Invalid("graph", "an empty workflow cannot be published")
	}
	if err := wf.Graph.Validate(); err != nil {
		return v, nil, err
	}
	for _, n := range wf.Graph.Nodes {
		node, ok := s.Engine.Registry().Get(n.Type)
		if !ok {
			if reg := s.Engine.Registry(); nodes.Retired(n.Type) || reg.ShelvedModule(n.Type) != "" {
				return v, nil, domain.Invalid("graph", fmt.Sprintf("step %q: %v", n.Name, reg.UnknownType(n.Type)))
			}
			return v, nil, domain.Invalid("graph", fmt.Sprintf("step %q uses an unknown type %s", n.Name, n.Type))
		}
		// A setting the step cannot read, or code that does not parse, would
		// run "successfully" without doing what was asked: refuse it here.
		if probs := nodes.CheckParams(node.Descriptor(), n.Params); len(probs) > 0 && !n.Disabled {
			return v, nil, domain.Invalid("graph", fmt.Sprintf("step %q: %s", n.Name, strings.Join(probs, "; ")))
		}
	}
	if err := s.complete(r.Context(), wf.WorkspaceID, wf.Graph); err != nil {
		return v, nil, err
	}
	if activate || wf.Active {
		if err := s.addressesFree(r.Context(), userFrom(r).ID, *wf, wf.Graph); err != nil {
			return v, nil, err
		}
	}
	// Its infrastructure first: checked whole, then applied; a workflow
	// whose resources cannot be made is not published.
	if _, err := s.declareInfra(r, *wf, true); err != nil {
		return v, nil, err
	}
	out, err := s.declareInfra(r, *wf, false)
	if err != nil {
		return v, nil, err
	}
	for _, o := range out {
		if o.Action != infra.ActReleased {
			continue
		}
		left = append(left, o)
		if o.Kind == "container" && slices.Contains(turnOff, o.Name) {
			if err := s.Infra.TurnOff(infraCtx(r), wsID(r), wfRef(*wf), o.Name, s.infraOpts(r, false)); err != nil {
				return v, left, err
			}
			s.auditOutcome(r, infra.Outcome{Kind: o.Kind, Name: o.Name, Action: "stop"}, "workflow")
		}
	}
	v, err = s.Store.PublishWorkflow(r.Context(), *wf, message, userFrom(r).ID)
	if err != nil {
		return v, left, err
	}
	if activate {
		if err := s.Store.SetWorkflowActive(r.Context(), wf.ID, true); err != nil {
			return v, left, err
		}
		wf.Active = true
	}
	s.auditWorkflow(r, "workflow.publish", *wf, map[string]any{"version": v.Number, "message": message})
	s.reloadTriggers()
	wf.PublishedVersionID = &v.ID
	wf.PublishedRevision = wf.Revision
	s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.published", map[string]any{"version": s.redactVersion(v), "active": wf.Active, "revision": wf.Revision})
	return v, left, nil
}

func (s *Server) activate(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	var in struct {
		Active bool `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Active && wf.PublishedVersionID == nil {
		s.fail(w, r, domain.Invalid("active", "publish the workflow before activating it"))
		return
	}
	if in.Active && !wf.Active {
		v, err := s.Store.Version(r.Context(), *wf.PublishedVersionID)
		if err == nil {
			err = s.addressesFree(r.Context(), userFrom(r).ID, wf, v.Graph)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Store.SetWorkflowActive(r.Context(), wf.ID, in.Active); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditWorkflow(r, "workflow.activate", wf, map[string]any{"active": in.Active})
	s.reloadTriggers()
	s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.activated", map[string]any{"active": in.Active})
	writeJSON(w, http.StatusOK, map[string]any{"active": in.Active})
}

func (s *Server) listVersions(w http.ResponseWriter, r *http.Request) {
	// The workflow is loaded scoped to the workspace first: membership of {ws}
	// says nothing about whether {id} belongs to it.
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	vs, err := s.Store.ListVersions(r.Context(), wf.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if vs == nil {
		vs = []domain.WorkflowVersion{}
	}
	for i := range vs {
		vs[i] = s.redactVersion(vs[i])
	}
	writeJSON(w, http.StatusOK, vs)
}

func (s *Server) restoreVersion(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	v, err := s.Store.Version(r.Context(), chi.URLParam(r, "vid"))
	if err != nil || v.WorkflowID != wf.ID {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	rev, err := s.Store.SaveWorkflowGraph(r.Context(), wf.ID, wf.Revision, v.Graph)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditWorkflow(r, "workflow.restore", wf, map[string]any{"version": v.Number})
	s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.updated", map[string]any{"graph": s.redactGraph(v.Graph), "revision": rev, "by": "user"})
	writeJSON(w, http.StatusOK, map[string]any{"revision": rev, "graph": s.redactGraph(v.Graph)})
}

func (s *Server) runWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	var in struct {
		StartNode   string         `json:"startNode"`
		TriggerData map[string]any `json:"triggerData"`
		UpTo        string         `json:"upTo"`  // the last step to run: what leads to it, and nothing after it
		Check       bool           `json:"check"` // a check run: change nothing, answer with a plan
	}
	if !decodeOptional(w, r, &in) {
		return
	}
	if len(wf.Graph.Nodes) == 0 {
		s.fail(w, r, domain.Invalid("graph", "add nodes before running the workflow"))
		return
	}
	graph := wf.Graph
	if in.UpTo != "" {
		if graph.Node(in.UpTo) == nil {
			s.fail(w, r, domain.Invalid("upTo", graph.NoStep(in.UpTo).Error()))
			return
		}
		graph = s.Engine.UpTo(graph, in.UpTo)
	}
	if in.StartNode != "" {
		n := graph.Node(in.StartNode)
		if n == nil {
			s.fail(w, r, domain.Invalid("startNode", graph.NoStep(in.StartNode).Error()))
			return
		}
		in.StartNode = n.ID
	}
	ex := &domain.Execution{WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, Mode: domain.ModeManual, Graph: graph,
		StartNode: in.StartNode, TriggerData: in.TriggerData, Check: in.Check, CreatedBy: userFrom(r).ID}
	if err := s.Engine.SubmitNow(r.Context(), ex); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "execution.start", Target: wf.ID, TargetName: wf.Name, WorkflowID: wf.ID,
		ProjectID: wf.ProjectID, ExecutionID: ex.ID, Details: map[string]any{"startNode": in.StartNode, "check": in.Check}})
	writeJSON(w, http.StatusAccepted, map[string]any{"executionId": ex.ID})
}

// --- conversation -----------------------------------------------------------

// conversationOf finds what an assistant request is about: the workflow
// (empty for the workspace assistant) and the person's conversation.
type conversationOf func(w http.ResponseWriter, r *http.Request) (domain.Workflow, domain.Conversation, bool)

// workflowConversation is the conversation in a workflow's editor.
func (s *Server) workflowConversation(w http.ResponseWriter, r *http.Request) (domain.Workflow, domain.Conversation, bool) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return wf, domain.Conversation{}, false
	}
	conv, err := s.Store.ConversationForWorkflow(r.Context(), wf, userFrom(r).ID)
	return wf, conv, s.succeeded(w, r, err)
}

// succeeded answers with err when there is one, and says whether there was none.
func (s *Server) succeeded(w http.ResponseWriter, r *http.Request, err error) bool {
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// workspaceConversation is the person's conversation with the workspace
// assistant, opened from any other screen: it belongs to no workflow.
func (s *Server) workspaceConversation(w http.ResponseWriter, r *http.Request) (domain.Workflow, domain.Conversation, bool) {
	wf := domain.Workflow{WorkspaceID: wsID(r)}
	conv, err := s.Store.ConversationForWorkspace(r.Context(), wf.WorkspaceID, userFrom(r).ID)
	return wf, conv, s.succeeded(w, r, err)
}

func (s *Server) getConversation(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wf, conv, ok := of(w, r)
		if !ok {
			return
		}
		msgs, err := s.Store.Messages(r.Context(), conv.ID)
		if !s.succeeded(w, r, err) {
			return
		}
		pending := s.Agent.PendingConversation(conv.ID)
		if wf.ID != "" {
			pending = s.Agent.Pending(wf.ID)
		}
		// The last turns say when the assistant worked and why it stopped:
		// they are stored, so they outlive a restart and the next message.
		turns, lastError := s.Agent.Turns(conv.ID, 10), ""
		if len(turns) > 0 && (turns[0].Status == domain.TurnFailed || turns[0].Status == domain.TurnInterrupted) {
			lastError = turns[0].Error
		}
		// Its test runs are in the messages.
		s.writeRun(w, r, map[string]any{"conversation": conv, "messages": msgs, "busy": s.Agent.Busy(conv.ID),
			"pending": pending, "lastError": lastError, "turns": turns})
	}
}

// conversationContext reports how full the model's context window is for
// the model in ?providerId= and ?model= (the workspace default otherwise).
func (s *Server) conversationContext(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wf, conv, ok := of(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		// Without a provider there is no model whose window could fill up.
		info, err := s.Agent.ContextUsage(r.Context(), userFrom(r), wf, conv, agent.Options{ProviderID: q.Get("providerId"), Model: q.Get("model")})
		if errors.Is(err, llm.ErrNoProvider) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	}
}

func (s *Server) sendMessage(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
			// ReplaceFrom is the id of an earlier message of the person: it
			// and what followed leave the conversation, and this text takes
			// its place (an edited message, or an answer asked for again).
			ReplaceFrom string `json:"replaceFrom"`
			agent.Options
		}
		if !decode(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.Text) == "" {
			s.fail(w, r, domain.Invalid("text", "write a message"))
			return
		}
		wf, conv, ok := of(w, r)
		if !ok {
			return
		}
		msg, err := s.Agent.SendFrom(userFrom(r), wf, conv, in.ReplaceFrom, strings.TrimSpace(in.Text), in.Options)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusAccepted, msg)
	}
}

// compactConversation summarises the conversation's older messages now.
func (s *Server) compactConversation(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Focus string `json:"focus"`
			agent.Options
		}
		if !decode(w, r, &in) {
			return
		}
		wf, conv, ok := of(w, r)
		if !ok {
			return
		}
		if err := s.Agent.Compact(userFrom(r), wf, conv, strings.TrimSpace(in.Focus), in.Options); err != nil {
			s.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}

func (s *Server) stopAgent(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, conv, ok := of(w, r); ok {
			s.Agent.Stop(conv.ID)
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func (s *Server) clearConversation(of conversationOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, conv, ok := of(w, r)
		if !ok {
			return
		}
		if s.Agent.Busy(conv.ID) {
			s.fail(w, r, fmt.Errorf("%w: stop the agent first", domain.ErrConflict))
			return
		}
		if s.succeeded(w, r, s.Store.ClearConversation(r.Context(), conv.ID)) {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

// assistantEvents streams the workspace assistant's events (agent.*) to
// the person whose conversation it is.
func (s *Server) assistantEvents(w http.ResponseWriter, r *http.Request) {
	if _, conv, ok := s.workspaceConversation(w, r); ok {
		s.stream(w, r, eventbus.ConversationTopic(conv.ID), asReader)
	}
}

func (s *Server) resolveInteraction(w http.ResponseWriter, r *http.Request) {
	var in agent.Answer
	if !decode(w, r, &in) {
		return
	}
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	in.ManagesConnections = role.Can(domain.ActManageCreds)
	in.UserID, in.Admin = userFrom(r).ID, role.Can(domain.ActManageMembers)
	if err := s.Agent.Resolve(wsID(r), chi.URLParam(r, "iid"), in); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- executions -------------------------------------------------------------

func (s *Server) listExecutions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ExecutionFilter{WorkspaceID: wsID(r), WorkflowID: q.Get("workflowId"), Status: q.Get("status")}
	fmt.Sscan(q.Get("limit"), &f.Limit)
	if b := q.Get("before"); b != "" {
		if t, err := time.Parse(time.RFC3339Nano, b); err == nil {
			f.Before = &t
		}
	}
	list, err := s.Store.ListExecutions(r.Context(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getExecution(w http.ResponseWriter, r *http.Request) {
	ex, err := s.Engine.Execution(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ex.Graph = s.redactGraph(ex.Graph)
	s.writeRun(w, r, ex)
}

func (s *Server) stopExecution(w http.ResponseWriter, r *http.Request) {
	ex, err := s.Store.Execution(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stopped := s.Engine.Cancel(ex.ID)
	if stopped {
		s.auditEvent(r, domain.AuditEvent{Action: "execution.stop", Target: ex.ID, WorkflowID: ex.WorkflowID, ExecutionID: ex.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped": stopped})
}

// --- events (SSE) -----------------------------------------------------------

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	s.stream(w, r, eventbus.WorkflowTopic(wf.ID), asReader)
}

// runEvents tells that runs of the workspace changed: for a list of them.
func (s *Server) runEvents(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, eventbus.WorkspaceTopic(wsID(r)), asReader)
}

// stream sends a topic's events as server-sent events until the client
// leaves or the server shuts down; as, when given, is what the caller gets of
// each.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, topic string, as func(*http.Request, []byte) []byte) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "no_stream", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, cancel := s.Bus.Subscribe(topic)
	defer cancel()
	all, cancelAll := s.Bus.Subscribe(eventbus.ServerTopic)
	defer cancelAll()
	send := func(ev eventbus.Event) {
		if b, err := json.Marshal(ev); err == nil {
			if as != nil {
				b = as(r, b)
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
	fmt.Fprint(w, "retry: 2000\n\n")
	flusher.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Closing:
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			send(ev)
		case ev, ok := <-all:
			if !ok {
				return
			}
			send(ev)
		}
	}
}

var _ = nodes.RiskRead

// conversationRoutes are the assistant's routes for one kind of conversation.
func (s *Server) conversationRoutes(r chi.Router, of conversationOf) {
	r.Get("/conversation", s.need(domain.ActView, s.getConversation(of)))
	r.Get("/conversation/context", s.need(domain.ActView, s.conversationContext(of)))
	r.Post("/conversation/messages", s.need(domain.ActEdit, s.sendMessage(of)))
	r.Post("/conversation/stop", s.need(domain.ActEdit, s.stopAgent(of)))
	r.Post("/conversation/clear", s.need(domain.ActEdit, s.clearConversation(of)))
	r.Post("/conversation/compact", s.need(domain.ActEdit, s.compactConversation(of)))
}
