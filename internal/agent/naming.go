package agent

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// A workflow made without a name gets one from the first message of its
// conversation, as chat applications title a conversation: one small call to
// the model, beside the turn, and only that once. A workflow somebody named
// (or the assistant did meanwhile, with set_workflow_info) is left alone.

// unnamed are the names the interface gives a new workflow, in its languages.
var unnamed = map[string]bool{"untitled workflow": true, "fluxo sem nome": true, "flujo sin nombre": true}

// Unnamed reports whether name is still the one a new workflow starts with.
func Unnamed(name string) bool { return unnamed[strings.ToLower(strings.TrimSpace(name))] }

const nameSystem = `You name automations. Answer with a name for the automation the user asks for and nothing else: 2 to 5 words, in the language the user wrote in, like a title a person would give it (for example "Daily sales report"). No quotes, no final period, no emoji, no explanation.`

// nameWorkflow names the run's workflow from the person's first message.
// It runs beside the turn with its own deadline; any failure leaves the
// workflow as it was.
func (r *run) nameWorkflow(text string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	provider, _, model, err := r.provider(r.opts.ProviderID, r.opts.Model)
	if err != nil {
		return
	}
	if len(text) > 2000 {
		text = text[:2000]
	}
	resp, err := llm.StreamModels(ctx, provider, llm.Request{Model: model, System: nameSystem,
		Messages:  []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: text}}}},
		MaxTokens: 400, Effort: "low", Reasoning: offFor(r.opts.Effort)}, func(llm.Event) {})
	if err != nil || resp == nil {
		r.a.log.Debug("naming the workflow failed", "workflow", r.wfID, "error", err)
		return
	}
	name := cleanName(resp.Message.Text())
	if name == "" {
		return
	}
	wf, err := r.a.store.Workflow(ctx, r.wsID, r.wfID)
	if err != nil || !Unnamed(wf.Name) {
		return // named meanwhile
	}
	if err := r.a.store.UpdateWorkflowMeta(ctx, wf.ID, name, wf.Description); err != nil {
		return
	}
	r.a.bus.Publish(eventbus.WorkflowTopic(r.wfID), "workflow.meta", map[string]any{"name": name, "description": wf.Description})
}

// cleanName keeps the first line of what the model answered, without the
// quotes, markdown and final period some models add, and refuses what is not
// a name (empty, or a paragraph).
func cleanName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.Trim(s, " \t\"'`*#“”‘’«».")
	if s == "" || utf8.RuneCountInString(s) > 60 || len(strings.Fields(s)) > 8 {
		return ""
	}
	return s
}
