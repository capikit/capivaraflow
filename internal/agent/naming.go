package agent

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// A workflow made without a name gets one from its conversation, as chat
// applications title a conversation: one small call to the model, beside the
// turn. It is tried at each message the person sends while the workflow is
// still unnamed, with what they asked so far and the steps it already has,
// because a first message is often only a greeting; the model answers "-"
// until it can tell what the automation does. A workflow somebody named (or
// the assistant did meanwhile, with set_workflow_info) is left alone.

// unnamed are the names the interface gives a new workflow, in its languages.
var unnamed = map[string]bool{"untitled workflow": true, "fluxo sem nome": true, "flujo sin nombre": true}

// Unnamed reports whether name is still the one a new workflow starts with.
func Unnamed(name string) bool { return unnamed[strings.ToLower(strings.TrimSpace(name))] }

const nameSystem = `You name automations. You get what a person asked so far and the steps the automation has. Answer with a name for the automation and nothing else: 2 to 5 words, in the language the person wrote in, like a title a person would give it (for example "Daily sales report"). No quotes, no final period, no emoji, no explanation. If it is not clear yet what the automation does (only a greeting or a question), answer only: -`

// nameWorkflow names the run's workflow from what the person asked so far
// (oldest first) and its steps. It runs beside the turn with its own
// deadline; any failure, or a model that cannot tell yet, leaves the
// workflow as it was.
func (r *run) nameWorkflow(asked []string, needSteps bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if wf, err := r.a.store.Workflow(ctx, r.wsID, r.wfID); err != nil || !Unnamed(wf.Name) {
		return // named already: no call to the model
	}
	steps := r.stepsOf(ctx)
	if needSteps && len(steps) == 0 {
		return // nothing new since the message was read
	}
	provider, _, model, err := r.provider(r.opts.ProviderID, r.opts.Model)
	if err != nil {
		return
	}
	text := namingInput(asked, steps)
	resp, err := llm.StreamModels(ctx, provider, llm.Request{Model: model, System: nameSystem,
		Messages:  []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: text}}}},
		MaxTokens: 400, Effort: "low", Reasoning: offFor(r.opts.Effort)}, func(llm.Event) {})
	if err != nil || resp == nil {
		r.a.log.Debug("naming the workflow failed", "workflow", r.wfID, "error", err)
		return
	}
	name := cleanName(resp.Message.Text())
	if name == "-" || name == "" {
		return
	}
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
	if strings.Trim(s, " -–—") == "" && strings.ContainsAny(s, "-–—") {
		return "-" // the model cannot tell yet
	}
	s = strings.Trim(s, " \t\"'`*#“”‘’«».")
	if s == "" || utf8.RuneCountInString(s) > 60 || len(strings.Fields(s)) > 8 {
		return ""
	}
	return s
}

// userTexts are the visible texts of the person's messages, oldest first.
func userTexts(msgs []domain.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		var parts []llm.Part
		if json.Unmarshal(m.Parts, &parts) != nil {
			continue
		}
		for _, p := range parts {
			if p.Type == "text" && !p.Hidden && strings.TrimSpace(p.Text) != "" {
				out = append(out, p.Text)
			}
		}
	}
	return out
}

// stepsOf lists the workflow's steps as "name (type)".
func (r *run) stepsOf(ctx context.Context) []string {
	wf, err := r.a.store.Workflow(ctx, r.wsID, r.wfID)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range wf.Graph.Nodes {
		out = append(out, n.Name+" ("+n.Type+")")
	}
	return out
}

// namingInput is what the naming call reads: the person's requests, newest
// kept when they are long, then the steps.
func namingInput(asked, steps []string) string {
	const limit = 3000
	var b strings.Builder
	b.WriteString("What the person asked, oldest first:\n")
	req := strings.Join(asked, "\n---\n")
	if len(req) > limit {
		req = req[len(req)-limit:]
		for !utf8.ValidString(req) && len(req) > 0 {
			req = req[1:]
		}
	}
	b.WriteString(req)
	if len(steps) > 0 {
		if len(steps) > 30 {
			steps = steps[:30]
		}
		b.WriteString("\n\nSteps the automation has:\n- " + strings.Join(steps, "\n- "))
	}
	return b.String()
}
