package agent

import (
	"fmt"
	"strings"
	"time"
)

// The workspace assistant is the same assistant opened from any screen but
// a workflow's editor: its conversation belongs to no workflow, it opens the
// one it works on (openflow.go), and the screen the person talks from
// (Options.Page) says what "this app" or "this table" is.

// workflowTools act on the workflow at hand.
var workflowTools = map[string]bool{
	"get_workflow": true, "apply_patch": true, "set_workflow_info": true, "pin_data": true, "run_workflow": true,
}

// openTools choose the workflow at hand: only the workspace assistant's, as a
// workflow's own conversation is about that one.
var openTools = map[string]bool{"open_workflow": true, "create_workflow": true}

// allows says whether this run may use a tool: a subagent its role's, a
// workflow's conversation all but those that open another.
func (r *run) allows(tool string) bool {
	if r.sub != nil {
		return r.sub.role.allows(tool)
	}
	return r.wfID == "" || !openTools[tool]
}

// workspacePrompt is added to the system prompt when no workflow is open.
const workspacePrompt = `

## Where you are
This conversation is the workspace assistant, opened from a screen of the panel that is not a workflow's editor. The context note says which screen the person is on (an app, a table, the infrastructure…): "this app" or "this table" means that one, and the screen shows what you save at once.
To build or change a workflow, first open it with open_workflow, or make it with create_workflow, named in the user's words. get_workflow, apply_patch and run_workflow then work on that one until you open another; the context note says which one is still open from before. When something needs two workflows (one that a button calls, one on a schedule), make each in turn. Finish with the address of each workflow, as the tools returned it: the user publishes it there.`

// system is the system prompt of this run.
func (r *run) system() string {
	base := systemPrompt
	if r.a != nil && r.a.eng != nil {
		base += stepIndex(r.a.eng.Registry())
	}
	if r.wfID == "" {
		return base + workspacePrompt
	}
	return base
}

// workspaceNote is the hidden context note of a message to the workspace
// assistant: the mode, the screen and who is asking.
func (r *run) workspaceNote() string {
	where := "the panel"
	if p := r.opts.Page; p != nil && p.Kind != "" {
		where = clip(p.Kind, 40)
		if p.Name != "" {
			where += fmt.Sprintf(" %q", clip(p.Name, 200))
		}
		if p.ID != "" {
			where += " (id " + clip(p.ID, 80) + ")"
		}
		if p.Path != "" {
			where += " at " + clip(p.Path, 300)
		}
	}
	open := "no workflow open"
	if id := r.flow(); id != "" {
		if wf, err := r.a.store.Workflow(r.ctx, r.wsID, id); err == nil {
			open = fmt.Sprintf("workflow still open: %q (id %s, %d steps)", clip(wf.Name, 200), wf.ID, len(wf.Graph.Nodes))
		}
	}
	server := ""
	if r.a.publicURL != "" {
		server = "; this server's address: " + r.a.publicURL
	}
	return fmt.Sprintf("[context: mode=%s; workspace assistant, %s; screen: %s; user: %s; now: %s%s]",
		r.opts.Mode, open, where, r.user.Name, r.clock(time.Now()), server)
}

// clip keeps a value from the browser short and on one line.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}
