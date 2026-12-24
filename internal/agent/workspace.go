package agent

import (
	"fmt"
	"strings"
	"time"
)

// The workspace assistant is the same assistant opened from any screen but
// a workflow's editor: its conversation belongs to no workflow, so the
// tools that change "the current workflow" are left out and the screen the
// person talks from (Options.Page) says what "this app" or "this table" is.

// workflowTools act on the conversation's workflow.
var workflowTools = map[string]bool{
	"get_workflow": true, "apply_patch": true, "set_workflow_info": true, "pin_data": true, "run_workflow": true,
}

// allows says whether this run may use a tool: a subagent its role's, a
// conversation without a workflow none of the workflow's.
func (r *run) allows(tool string) bool {
	if r.wfID == "" && workflowTools[tool] {
		return false
	}
	return r.sub == nil || r.sub.role.allows(tool)
}

// workspacePrompt is added to the system prompt when no workflow is open.
const workspacePrompt = `

## No workflow is open
This conversation is the workspace assistant, opened from a screen of the panel that is not a workflow's editor: the tools that change a workflow (get_workflow, apply_patch, run_workflow…) are not here. The context note says which screen the person is on (an app, a table, the infrastructure…): "this app" or "this table" means that one. Help with what that screen holds: read and change apps with get_app/save_app, tables with list_tables/create_table/query_table, infrastructure with list_infra/get_infra/create_infra/edit_infra/apply_infra, projects with list_projects/create_project, past runs and why they failed with list_executions/get_execution, and explain anything about capivaraflow from product_docs. The screen shows the change as soon as it is saved; say what changed and where to look. To build or change a workflow, find it with list_workflows and give its address (/workflow/<id>): the assistant in its editor builds it there; for a new one the person starts it on the Automations page.`

// system is the system prompt of this run.
func (r *run) system() string {
	if r.wfID == "" {
		return systemPrompt + workspacePrompt
	}
	return systemPrompt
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
	server := ""
	if r.a.publicURL != "" {
		server = "; this server's address: " + r.a.publicURL
	}
	return fmt.Sprintf("[context: mode=%s; workspace assistant, no workflow open; screen: %s; user: %s; today: %s%s]",
		r.opts.Mode, where, r.user.Name, time.Now().Format("2006-01-02"), server)
}

// clip keeps a value from the browser short and on one line.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}
