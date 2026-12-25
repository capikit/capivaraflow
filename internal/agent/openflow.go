package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/store"
)

// A workflow's conversation works on that workflow. The workspace assistant
// belongs to none: it opens the one it is to work on, or makes a new one, and
// the tools that read, change and test a workflow then work on it.

// flow is the workflow the tools work on; "" when none is open.
func (r *run) flow() string {
	if r.wfID != "" {
		return r.wfID
	}
	r.openMu.Lock()
	defer r.openMu.Unlock()
	return r.opened
}

func (r *run) open(id string) {
	r.openMu.Lock()
	defer r.openMu.Unlock()
	r.opened = id
}

// noneOpen answers a tool that needs a workflow when none is open.
func noneOpen(map[string]any) (any, error) {
	return nil, errors.New("no workflow is open: call open_workflow with its name or id (list_workflows has them), or create_workflow for a new one, and then send this again")
}

// workflowNamed is the id of the workflow a step's setting names.
func (r *run) workflowNamed(ref string) (string, error) {
	names, err := r.a.store.WorkflowNames(r.ctx, r.wsID)
	if err != nil {
		return "", err
	}
	return names.ID(ref)
}

// findWorkflow finds a workflow by its id, by its exact name or, when only
// one fits, by words of it.
func (r *run) findWorkflow(want string) (store.WorkflowSummary, error) {
	var none store.WorkflowSummary
	ws, err := r.a.store.ListWorkflows(r.ctx, r.wsID, "")
	if err != nil {
		return none, err
	}
	for _, w := range ws {
		if w.ID == want || strings.EqualFold(w.Name, want) {
			return w, nil
		}
	}
	if found := rankByWords(ws, want, func(w store.WorkflowSummary) string { return w.Name }); len(found) == 1 {
		return found[0], nil
	}
	names := make([]string, 0, len(ws))
	for _, w := range ws[:min(len(ws), 50)] {
		names = append(names, w.Name)
	}
	return none, fmt.Errorf("no single workflow is called %q; the workflows: %s", want, strings.Join(names, "; "))
}

func (r *run) openWorkflow(in map[string]any) (any, error) {
	want := strings.TrimSpace(s(in, "workflow"))
	if want == "" {
		return nil, errors.New("say which workflow: its name or id, from list_workflows")
	}
	w, err := r.findWorkflow(want)
	if err != nil {
		return nil, err
	}
	r.open(w.ID)
	out, err := r.getWorkflow(nil)
	if m, ok := out.(map[string]any); ok {
		m["id"], m["address"], m["published"] = w.ID, r.a.link("/workflow/"+w.ID), w.PublishedVersionID != nil
	}
	return out, err
}

func (r *run) createWorkflow(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	name, err := domain.ValidName("name", s(in, "name"))
	if err != nil {
		return nil, err
	}
	list, err := r.a.store.ListWorkflows(r.ctx, r.wsID, "")
	if err != nil {
		return nil, err
	}
	for _, w := range list {
		if strings.EqualFold(w.Name, name) {
			return nil, fmt.Errorf("there is a workflow named %q already (id %s): open it with open_workflow to change it, or give this one another name", w.Name, w.ID)
		}
	}
	project, err := r.projectID(in)
	if err != nil {
		return nil, err
	}
	if project == "" {
		p, err := r.a.store.DefaultProject(r.ctx, r.wsID)
		if err != nil {
			return nil, err
		}
		project = p.ID
	}
	wf := &domain.Workflow{WorkspaceID: r.wsID, ProjectID: project, Name: name, Description: strings.TrimSpace(s(in, "description")), CreatedBy: r.user.ID}
	if err := r.a.store.CreateWorkflow(r.ctx, wf); err != nil {
		return nil, err
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "workflow.create", Target: wf.ID, TargetName: wf.Name, WorkflowID: wf.ID, ProjectID: project, Via: "assistant"})
	r.open(wf.ID)
	r.did.changing(*wf)
	return map[string]any{"id": wf.ID, "name": wf.Name, "address": r.a.link("/workflow/" + wf.ID), "open": true}, nil
}

// reopen opens again what the workspace assistant last had open in this
// conversation, so that "now make it run at 9" needs no search.
func (r *run) reopen() {
	if r.wfID != "" {
		return
	}
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		var parts []llm.Part
		if json.Unmarshal(msgs[i].Parts, &parts) != nil {
			continue
		}
		for j := len(parts) - 1; j >= 0; j-- {
			p := parts[j]
			if p.Type != "tool_result" || p.IsError || !openTools[p.Name] {
				continue
			}
			var was struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal([]byte(p.Content), &was)
			if wf, err := r.a.store.Workflow(r.ctx, r.wsID, was.ID); err == nil {
				r.open(wf.ID)
			}
			return
		}
	}
}
