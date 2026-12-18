package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// Long conversations are summarised instead of cut: older turns become one
// summary message, recent turns stay word for word. Small models (a window
// under compactBelow) summarise earlier and shorter, since every token of
// their window is precious and their summaries get worse when long; large
// models wait longer, keep more recent turns and write a structured summary.
//
// The summary is appended to the conversation as a "summary" part, so the
// stored history stays append-only and the user still sees every message;
// only what is sent to the model changes (see buildHistory).

const summaryPart = "summary"

// summaryMeta is stored in the summary part's Meta.
type summaryMeta struct {
	KeepFrom string `json:"keepFrom,omitempty"` // first message kept word for word
	Auto     bool   `json:"auto"`
	Messages int    `json:"messages"` // how many messages it replaced
	Focus    string `json:"focus,omitempty"`
}

// compactPolicy says when and how a conversation is summarised.
type compactPolicy struct {
	trigger float64 // share of the window that starts a summary
	keep    int     // tokens of recent turns kept word for word
	words   int     // summary length
	maxOut  int     // output tokens for the summary call
}

func policyFor(window int) compactPolicy {
	if window < compactBelow {
		return compactPolicy{trigger: 0.6, keep: window / 6, words: 150, maxOut: 600}
	}
	return compactPolicy{trigger: 0.8, keep: min(window/4, 40000), words: 900, maxOut: 4000}
}

// tokens estimates tokens from characters of JSON (about 3.5 a token).
func tokens(chars int) int { return chars * 2 / 7 }

func toolsSize(tools []llm.Tool) int {
	b, _ := json.Marshal(tools)
	return len(b)
}

// contextWindow is the model's window: asked from local servers, otherwise
// a safe value for the provider kind.
func (r *run) contextWindow(p llm.Provider, kind, model string) int {
	if cs, ok := p.(llm.ContextSizer); ok {
		if n := cs.ContextWindow(r.ctx, llm.FirstModel(model)); n > 0 {
			return n
		}
	}
	switch kind {
	case "anthropic":
		return 200000
	case "openai":
		return 272000
	}
	return 128000
}

// view is the part of a conversation the model sees.
type view struct {
	summary string           // the latest summary, if any
	msgs    []domain.Message // messages after it, plus those it kept
	parts   [][]llm.Part     // decoded parts of msgs
}

// buildHistory finds the latest summary and keeps only what follows it (and
// the recent turns it chose to keep).
func buildHistory(msgs []domain.Message) view {
	decoded := make([][]llm.Part, len(msgs))
	at, keepFrom := -1, ""
	var v view
	for i, m := range msgs {
		_ = json.Unmarshal(m.Parts, &decoded[i])
		for _, p := range decoded[i] {
			if p.Type == summaryPart {
				var meta summaryMeta
				_ = json.Unmarshal(p.Meta, &meta)
				at, keepFrom, v.summary = i, meta.KeepFrom, p.Text
			}
		}
	}
	start := at + 1
	if at >= 0 && keepFrom != "" {
		for j := at - 1; j >= 0; j-- {
			if msgs[j].ID == keepFrom {
				start = j
				break
			}
		}
	}
	for i := start; i < len(msgs); i++ {
		if i == at || decoded[i] == nil {
			continue
		}
		v.msgs = append(v.msgs, msgs[i])
		v.parts = append(v.parts, decoded[i])
	}
	return v
}

const summaryIntro = "Summary of the earlier conversation (older messages were summarised to save space):\n\n"

// models turns the view into model messages; the summary opens it as a user
// message, merged with the next one when that is also from the user.
func (v view) models() []llm.Message {
	out := make([]llm.Message, 0, len(v.msgs)+1)
	if v.summary != "" {
		out = append(out, llm.Message{Role: "user", Parts: []llm.Part{{Type: "text", Text: summaryIntro + v.summary}}})
	}
	for i, m := range v.msgs {
		if n := len(out); n > 0 && m.Role == "user" && out[n-1].Role == "user" && plainUser(llm.Message{Role: "user", Parts: v.parts[i]}) {
			out[n-1].Parts = append(append([]llm.Part(nil), out[n-1].Parts...), v.parts[i]...)
			continue
		}
		out = append(out, llm.Message{Role: m.Role, Parts: v.parts[i]})
	}
	return closeCalls(out)
}

// interrupted is the result given to a tool call that never got one: the
// turn was stopped while the tool ran or waited for the person (who wrote a
// new message instead of answering a question, for one).
const interrupted = "interrupted: this did not finish. The user stopped the turn or sent a new message instead of answering; do not repeat it unless the new message asks for it."

// closeCalls gives every tool call a result. Providers refuse a
// conversation where a call has none, and a model that sees one hanging
// takes it as still open.
func closeCalls(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for i, m := range msgs {
		out = append(out, m)
		if m.Role != "assistant" {
			continue
		}
		answered := map[string]bool{}
		if i+1 < len(msgs) && msgs[i+1].Role == "user" {
			for _, p := range msgs[i+1].Parts {
				if p.Type == "tool_result" {
					answered[p.ID] = true
				}
			}
		}
		var missing []llm.Part
		for _, p := range m.Parts {
			if p.Type == "tool_call" && !answered[p.ID] {
				missing = append(missing, llm.Part{Type: "tool_result", ID: p.ID, Content: interrupted, IsError: true})
			}
		}
		if len(missing) == 0 {
			continue
		}
		if i+1 < len(msgs) && msgs[i+1].Role == "user" {
			// Results first: they answer the message before this one.
			msgs[i+1].Parts = append(missing, msgs[i+1].Parts...)
		} else {
			out = append(out, llm.Message{Role: "user", Parts: missing})
		}
	}
	return out
}

// autoCompact summarises when the conversation passes the policy's share
// of the window. A failed summary is logged and the turn goes on: small
// models still have fitHistory.
func (r *run) autoCompact(p llm.Provider, info llm.Info, model string, window, fixed int) error {
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return err
	}
	v := buildHistory(msgs)
	pol := policyFor(window)
	if tokens(fixed+size(v.models())) < int(pol.trigger*float64(window)) {
		return nil
	}
	if err := r.compact(p, info, model, window, v, true, false, ""); err != nil {
		if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		r.a.log.Warn("conversation summary failed", "conversation", r.conv.ID, "error", err)
	}
	return nil
}

// compactNow summarises on request, whatever the conversation's size.
func (r *run) compactNow(focus string) error {
	p, info, model, err := r.provider(r.opts.ProviderID, r.opts.Model)
	if err != nil {
		return err
	}
	if _, ok := p.(llm.ExternalAgent); ok {
		return domain.Invalid("providerId", info.Name+" keeps its own conversation; pick another model to summarise")
	}
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return err
	}
	return r.compact(p, info, model, r.contextWindow(p, info.Kind, model), buildHistory(msgs), false, true, focus)
}

// compact writes a summary of the view's older turns and stores it. auto
// marks it as the assistant's own; force summarises even when no turn is old
// enough to leave out (on request, or when the model refused the length).
func (r *run) compact(p llm.Provider, info llm.Info, model string, window int, v view, auto, force bool, focus string) error {
	pol := policyFor(window)
	// Keep the latest turns that fit pol.keep, starting at a user message
	// so tool calls keep their results. A turn too big to keep (a long run
	// of tool calls) is summarised too.
	keep := len(v.msgs)
	for i := len(v.msgs) - 1; i >= 0; i-- {
		if tokens(size(view{msgs: v.msgs[i:], parts: v.parts[i:]}.models())) > pol.keep {
			break
		}
		if plainUser(llm.Message{Role: v.msgs[i].Role, Parts: v.parts[i]}) {
			keep = i
		}
	}
	switch {
	case force && auto:
		keep = len(v.msgs) // the model refused the length: summarise it all
	case keep == 0 && !force:
		return nil // nothing old enough to summarise
	case keep == 0:
		keep = len(v.msgs)
	}
	if keep == 0 && v.summary == "" {
		return domain.Invalid("conversation", "there is nothing to summarise yet")
	}
	r.emit("agent.compacting", map[string]any{"auto": auto})
	// Room for the transcript: the window minus the answer and the prompt.
	budget := max(4000, (window-pol.maxOut-600)*7/2)
	text := transcript(v.summary, v.msgs[:keep], v.parts[:keep], budget, window < compactBelow)
	resp, err := r.stream(p, llm.Request{Model: model, System: summarySystem,
		Messages:  []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: summaryAsk(text, pol, window < compactBelow, focus)}}}},
		MaxTokens: pol.maxOut, Effort: "low", Reasoning: offFor(r.opts.Effort)}, func(llm.Event) {})
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(resp.Message.Text())
	if summary == "" {
		return fmt.Errorf("the model returned an empty summary")
	}
	meta := summaryMeta{Auto: auto, Messages: keep, Focus: focus}
	if keep < len(v.msgs) {
		meta.KeepFrom = v.msgs[keep].ID
	}
	mb, _ := json.Marshal(meta)
	return r.save("user", []llm.Part{{Type: summaryPart, Text: summary, Meta: mb}}, info.Kind, model, resp.Usage)
}

const summarySystem = `You summarise a conversation between a user and an assistant that builds automations (workflows) in capivaraflow, so the assistant can continue the work without the original messages. Write only the summary.`

func summaryAsk(transcript string, pol compactPolicy, small bool, focus string) string {
	var b strings.Builder
	b.WriteString("<conversation>\n")
	b.WriteString(transcript)
	b.WriteString("\n</conversation>\n\n")
	if small {
		fmt.Fprintf(&b, "In at most %d words, write: what the user wants; what is already built (step names and key settings); errors still open; the next step. Plain sentences.", pol.words)
	} else {
		fmt.Fprintf(&b, `Summarise the conversation above in at most %d words, with these sections:
## Goal: what the user wants, in their words where it matters.
## Decisions: choices made, preferences, things the user asked to avoid.
## Current state: the workflow's steps and key settings as last changed, tables, connections, ids and values that matter.
## Done: what was built and tested, with the results.
## Open: errors not yet solved, questions waiting for the user.
## Next step: what the assistant was about to do.
Be specific (names, ids, values, URLs) and leave out pleasantries.`, pol.words)
	}
	b.WriteString(" Write in the language the user writes in.")
	if focus = strings.TrimSpace(focus); focus != "" {
		fmt.Fprintf(&b, "\nKeep in detail: %s", focus)
	}
	return b.String()
}

// transcript renders messages as plain text the summariser reads (no tool
// formats, so any model can read it). Tool results are cut; when it is still
// longer than budget, the oldest lines go (the previous summary stays).
func transcript(prev string, msgs []domain.Message, parts [][]llm.Part, budget int, small bool) string {
	resultCut, inputCut := 1500, 800
	if small {
		resultCut, inputCut = 300, 300
	}
	var lines []string
	for i, m := range msgs {
		for _, p := range parts[i] {
			switch {
			case p.Type == "text" && !p.Hidden && strings.TrimSpace(p.Text) != "":
				who := "Assistant"
				if m.Role == "user" {
					who = "User"
				}
				lines = append(lines, who+": "+strings.TrimSpace(p.Text))
			case p.Type == "tool_call":
				lines = append(lines, fmt.Sprintf("Assistant called %s %s", p.Name, truncate(string(p.Input), inputCut)))
			case p.Type == "tool_result":
				state := "result"
				if p.IsError {
					state = "error"
				}
				lines = append(lines, fmt.Sprintf("  %s %s: %s", p.Name, state, truncate(p.Content, resultCut)))
			}
		}
	}
	head := ""
	if prev != "" {
		head = "Earlier summary:\n" + prev + "\n\n"
	}
	total := len(head)
	for _, l := range lines {
		total += len(l) + 1
	}
	for len(lines) > 1 && total > budget {
		total -= len(lines[0]) + 1
		lines = lines[1:]
	}
	return head + strings.Join(lines, "\n")
}

// effort is the reasoning effort of this run.
func (r *run) effort() string {
	switch r.opts.Effort {
	case "":
		return "high"
	case "off":
		return "low" // the newest Claude models always think a little
	}
	return r.opts.Effort
}

func validEffort(e string) bool {
	switch e {
	case "", "off", "low", "medium", "high", "max":
		return true
	}
	return false
}

// offFor keeps a summary call from thinking when the user turned thinking off.
func offFor(e string) string {
	if e == "off" {
		return "off"
	}
	return ""
}

// ContextInfo is how full the model's context window is.
type ContextInfo struct {
	Model     string `json:"model"`
	Used      int    `json:"used"`      // estimated tokens of the next call (prompt, tools, history)
	Window    int    `json:"window"`    // the model's context window
	CompactAt int    `json:"compactAt"` // tokens at which older turns get summarised
	Small     bool   `json:"small"`     // compact mode for small models
	External  bool   `json:"external,omitempty"`
}

// ContextUsage estimates what the next call to the model in opts would
// send, with the same measure that starts automatic summaries.
func (a *Agent) ContextUsage(ctx context.Context, user domain.User, wf domain.Workflow, conv domain.Conversation, opts Options) (ContextInfo, error) {
	r := &run{a: a, ctx: ctx, user: user, wsID: wf.WorkspaceID, wfID: wf.ID, conv: conv, opts: opts, inspected: map[string]bool{}}
	p, info, model, err := r.provider(opts.ProviderID, opts.Model)
	if errors.Is(err, llm.ErrProviderNotFound) {
		// A provider remembered by the browser that was removed since.
		return ContextInfo{}, domain.Invalid("providerId", "the chosen AI provider no longer exists: pick another one in the model menu")
	}
	if err != nil {
		return ContextInfo{}, err
	}
	if _, ok := p.(llm.ExternalAgent); ok {
		return ContextInfo{Model: model, External: true}, nil
	}
	tools, system := r.tools(), r.system()
	window := r.contextWindow(p, info.Kind, model)
	small := r.compactFor(p, model) > 0
	if small {
		tools, system = compactToolList(tools), compactPrompt
	}
	msgs, err := a.store.Messages(ctx, conv.ID)
	if err != nil {
		return ContextInfo{}, err
	}
	used := tokens(len(system) + toolsSize(tools) + size(buildHistory(msgs).models()))
	return ContextInfo{Model: model, Used: used, Window: window,
		CompactAt: int(policyFor(window).trigger * float64(window)), Small: small}, nil
}

// retries is how many times a model call is sent at most.
const retries = 5

// stream calls the model, trying again with growing waits when the
// provider is rate limited, overloaded or briefly unreachable, and tells
// the user about each wait (agent.retry). A call that already produced
// output is never repeated.
func (r *run) stream(p llm.Provider, req llm.Request, onEvent func(llm.Event)) (*llm.Response, error) {
	return llm.Retry(r.ctx, retries, func() (*llm.Response, bool, error) {
		started := false
		resp, err := llm.StreamModels(r.ctx, p, req, func(ev llm.Event) {
			started = true
			onEvent(ev)
		})
		return resp, started, err
	}, func(n int, wait time.Duration, err error) {
		r.a.log.Warn("model call failed; trying again", "conversation", r.conv.ID, "attempt", n, "wait", wait, "error", err)
		r.emit("agent.retry", map[string]any{"reason": retryReason(err), "attempt": n, "max": retries - 1,
			"seconds": int(wait.Round(time.Second) / time.Second)})
	})
}

// retryReason names why a call is sent again, for the user.
func retryReason(err error) string {
	switch why := llm.Problem(err); why {
	case llm.ProblemRateLimit, llm.ProblemOverloaded, llm.ProblemServer:
		return why
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "rate limit") || strings.Contains(msg, "429"):
		return llm.ProblemRateLimit
	case strings.Contains(msg, "overloaded") || strings.Contains(msg, "529"):
		return llm.ProblemOverloaded
	case strings.Contains(msg, "http 5") || strings.Contains(msg, "500 internal"):
		return llm.ProblemServer
	}
	return llm.ProblemNetwork
}
