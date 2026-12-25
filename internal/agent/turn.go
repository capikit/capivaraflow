package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/llm"
)

// host is everything one turn's model loop needs from the server. The loop
// (runTurn) talks to the model and decides what to do next; the server
// keeps the conversation, runs the tools and tells the people watching.
// Nothing else crosses between them, so the loop can run in the server's
// process (local) or in a process of its own (the assistant role).
type host interface {
	// Ctx ends when the turn is stopped.
	Ctx() context.Context
	// Plan says which model answers this turn and what it is told.
	Plan() (plan, error)
	// History is the conversation as the model sees it now.
	History() ([]llm.Message, error)
	// Compact summarises older messages when the conversation nears the
	// model's window (fixed: the size of the prompt and tools), or at once
	// when force is set (the model refused the conversation as too long).
	Compact(fixed int, force bool) error
	// Save adds a message to the conversation.
	Save(role string, parts []llm.Part, kind, model string, u llm.Usage) error
	// Emit tells the people watching what is happening.
	Emit(event string, payload map[string]any)
	// Call runs a tool and returns its result; cutOff marks a call the
	// model's answer was cut before completing.
	Call(c llm.Part, cutOff bool) llm.Part
	// Left is what the turn still owes when the model says it is done.
	Left() (owed, error)
	// Warn logs something that went wrong without ending the turn.
	Warn(msg string, args ...any)
}

// owed is what the model is asked, without the person seeing it, when it
// says it is done. The zero value lets the turn end.
type owed struct {
	Ask string `json:"ask,omitempty"`
	// Look: it is to look over what it did. When all is well it says so and
	// the turn ends with the message it had already written; the person sees
	// nothing of it.
	Look bool `json:"look,omitempty"`
	// Wrong: something is known to be wrong, so words alone count too: they
	// tell the person what the first message left out.
	Wrong bool `json:"wrong,omitempty"`
}

// plan is what a turn runs with.
type plan struct {
	Provider llm.Provider
	Kind     string // the provider's kind, kept with each answer
	Model    string
	System   string
	Tools    []llm.Tool
	MaxIts   int
	MaxOut   int
	// Small is the most a request may hold, in tokens, when that is little: a
	// small local model's window, or what the account's plan takes (0
	// otherwise). The history is cut to fit.
	Small int
	// Effort is what the model is asked for; Reasoning what the person chose.
	Effort, Reasoning string
	// Sub marks a subagent's turn: no summaries, no closing message.
	Sub bool
}

// local is the host of a turn that runs in the server's own process.
type local struct {
	r        *run
	provider llm.Provider
	info     llm.Info
	model    string
	window   int  // the model's context window
	small    bool // it runs compact
}

func (l *local) Ctx() context.Context { return l.r.ctx }

func (l *local) Plan() (plan, error) {
	r := l.r
	p := plan{Provider: l.provider, Kind: l.info.Kind, Model: l.model, System: r.system(), Tools: r.tools(),
		MaxIts: r.a.maxIts, MaxOut: 64000, Effort: r.effort(), Reasoning: r.opts.Effort, Sub: r.sub != nil}
	if r.sub != nil {
		p.System, p.MaxIts = r.sub.role.system(), 25
	}
	if n := r.compactFor(l.provider, l.model); n > 0 {
		tighten(&p, n)
		l.small = true
	}
	l.window = r.contextWindow(l.provider, l.info.Kind, l.model)
	return p, nil
}

func (l *local) History() ([]llm.Message, error) { return l.r.history() }

func (l *local) Compact(fixed int, force bool) error {
	r := l.r
	if !force {
		return r.autoCompact(l.provider, l.info, l.model, l.window, fixed)
	}
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return err
	}
	return r.compact(l.provider, l.info, l.model, l.window, buildHistory(msgs), true, true, "")
}

func (l *local) Save(role string, parts []llm.Part, kind, model string, u llm.Usage) error {
	return l.r.save(role, parts, kind, model, u)
}

func (l *local) Emit(event string, payload map[string]any) { l.r.emit(event, payload) }

func (l *local) Call(c llm.Part, cutOff bool) llm.Part {
	r := l.r
	if cutOff {
		return llm.Part{Type: "tool_result", ID: c.ID, Name: c.Name, IsError: true,
			Content: "Your response was cut off before this tool call was complete. Send it again, smaller."}
	}
	r.emit("agent.tool", map[string]any{"id": c.ID, "name": c.Name, "status": "running"})
	out, isErr := r.call(c)
	status := "done"
	if isErr {
		status = "error"
	}
	r.emit("agent.tool", map[string]any{"id": c.ID, "name": c.Name, "status": status})
	return llm.Part{Type: "tool_result", ID: c.ID, Name: c.Name, Content: out, IsError: isErr, Meta: r.takeSubMeta(c.ID)}
}

func (l *local) Left() (owed, error) {
	if next := l.r.docsNext(); next != "" {
		return owed{Ask: next}, nil
	}
	return l.r.lookOver(l.small), nil
}

func (l *local) Warn(msg string, args ...any) {
	l.r.a.log.Warn(msg, append([]any{"conversation", l.r.conv.ID}, args...)...)
}

// maxStalls is how many times one turn asks a step again after its answer
// stopped coming half way.
const maxStalls = 3

// maxSilent is how many times one turn asks a step again after no model
// of the list began to answer (a hosted queue that is full for a while).
const maxSilent = 3

// maxShrinks is how many times one turn makes its requests smaller for a
// provider that refuses them as too large.
const maxShrinks = 3

// runTurn is the model loop of one turn: ask the model, run the tools it
// calls, give it the results, until it answers without calling any.
func runTurn(h host) error {
	p, err := h.Plan()
	if err != nil {
		return err
	}
	ctx := h.Ctx()
	overflowed := false
	empty := 0
	stalled, silent, shrunk := 0, 0, 0
	// The provider said lately that this account's plan takes only small
	// requests: do not send a large one to hear it again.
	if n := llm.RequestLimit(p.Provider, p.Model); n > 0 && (p.Small == 0 || n < p.Small) {
		tighten(&p, n)
	}
	same := &repeats{}
	stuck := 0
	var look owed // what this step was asked beside the conversation, not kept unless it leads to something
	for it := 0; it < p.MaxIts; it++ {
		// Summarise older turns when the conversation nears the window.
		if !p.Sub {
			if err := h.Compact(len(p.System)+toolsSize(p.Tools), false); err != nil {
				return err
			}
		}
		hist, err := h.History()
		if err != nil {
			return err
		}
		if look.Ask != "" {
			hist = append(hist, llm.Message{Role: "user", Parts: hidden(look.Ask)})
			h.Emit("agent.checking", map[string]any{})
		}
		if p.Small > 0 {
			hist = fitHistory(hist, smallBudget(p))
		}
		// Models send a few characters at a time; batch them so the event bus,
		// which drops events for slow listeners, never loses text.
		text, thinking := newCoalescer(h.Emit, "agent.delta"), newCoalescer(h.Emit, "agent.thinking")
		req := llm.Request{Model: p.Model, System: p.System, Messages: hist, Tools: p.Tools,
			MaxTokens: p.MaxOut, Effort: p.Effort, Reasoning: p.Reasoning}
		// What a look says is shown once it is known to say something, and a
		// busy provider is waited for once: the person has the message.
		quiet, tries := look.Ask != "", retries
		if quiet && !look.Wrong {
			tries = 2
		}
		resp, err := streamRetrying(h, p.Provider, req, tries, func(ev llm.Event) {
			switch ev.Type {
			case "text_delta":
				thinking.flush()
				if !quiet {
					text.add(ev.Text)
				}
			case "thinking_delta":
				if !quiet {
					thinking.add(ev.Text)
				}
			case "tool_start":
				thinking.flush()
				text.flush()
				h.Emit("agent.tool", map[string]any{"name": ev.Name, "status": "preparing"})
			}
		})
		thinking.flush()
		text.flush()
		// A look at work with nothing known to be wrong is not worth a failed
		// turn.
		if err != nil && quiet && !look.Wrong && ctx.Err() == nil {
			h.Warn("looking over the work failed; the turn ends with what it has", "error", err)
			return nil
		}
		// Longer than the model takes (our estimate was off, or the server's
		// window is smaller than it said): summarise everything once and
		// send again.
		if err != nil && llm.ContextOverflow(err) && !overflowed && !p.Sub {
			overflowed = true
			h.Emit("agent.retry", map[string]any{"reason": "context", "attempt": 1, "max": 1, "seconds": 0})
			if cerr := h.Compact(0, true); cerr != nil {
				return fmt.Errorf("%w (and summarising the conversation failed: %v)", err, cerr)
			}
			it--
			continue
		}
		// More than the account's plan takes at once: send a smaller request,
		// smaller again if our estimate was off.
		if limit, large := llm.TooLarge(err); large && shrunk < maxShrinks && ctx.Err() == nil {
			if p.Small > 0 && limit >= p.Small {
				limit = p.Small * 3 / 4
			}
			shrunk++
			h.Warn("the request is larger than the provider's plan takes; sending a smaller one", "limit", limit, "error", err)
			h.Emit("agent.retry", map[string]any{"reason": "smaller", "attempt": shrunk, "max": maxShrinks, "seconds": 0})
			tighten(&p, limit)
			it--
			continue
		}
		// The answer began and then stopped coming: nothing of it was kept,
		// so the same step is asked again (what was already done in this
		// turn stays done) instead of ending the turn half way.
		var stall *llm.StallError
		if err != nil && errors.As(err, &stall) && stalled < maxStalls && ctx.Err() == nil {
			stalled++
			h.Warn("the model's answer stalled; asking again", "attempt", stalled, "error", err)
			h.Emit("agent.retry", map[string]any{"reason": "stalled", "attempt": stalled, "max": maxStalls, "seconds": 0})
			it--
			continue
		}
		// No model began to answer. Hosted queues fill up for minutes at a
		// time: the step is asked again rather than leaving the work half done.
		var mute *llm.SilentError
		if err != nil && errors.As(err, &mute) && silent < maxSilent && ctx.Err() == nil {
			silent++
			h.Warn("no model answered; asking again", "attempt", silent, "error", err)
			h.Emit("agent.retry", map[string]any{"reason": "silent", "attempt": silent, "max": maxSilent, "seconds": 0})
			it--
			continue
		}
		if err != nil {
			return err
		}
		// Some models now and then answer with nothing (no text, no tool
		// call): the turn would end in silence with the work half done.
		// Ask again; if it stays empty, say so.
		if look.Ask != "" {
			if nothingToAdd(resp, look) {
				return nil
			}
			if err := h.Save("user", hidden(look.Ask), "", "", llm.Usage{}); err != nil {
				return err
			}
			look = owed{}
		}
		if emptyAnswer(resp) {
			if empty++; empty > 2 {
				return errors.New("the model answered with nothing, three times in a row; send the message again or choose another model")
			}
			h.Emit("agent.retry", map[string]any{"reason": "empty", "attempt": empty, "max": 2, "seconds": 0})
			it--
			continue
		}
		// The model that answered, not the list it was chosen from.
		answered := resp.Model
		if answered == "" {
			answered = p.Model
		}
		if err := h.Save("assistant", resp.Message.Parts, p.Kind, answered, resp.Usage); err != nil {
			return err
		}
		var calls []llm.Part
		for _, part := range resp.Message.Parts {
			if part.Type == "tool_call" {
				calls = append(calls, part)
			}
		}
		if resp.StopReason == "refusal" {
			return nil
		}
		if len(calls) == 0 {
			next, err := h.Left()
			if err != nil || next.Ask == "" {
				return err
			}
			if next.Look {
				look = next
				continue
			}
			if err := h.Save("user", hidden(next.Ask), "", "", llm.Usage{}); err != nil {
				return err
			}
			continue
		}
		cutOff := resp.StopReason == "max_tokens"
		results := make([]llm.Part, len(calls))
		var wg sync.WaitGroup
		var refused atomic.Int32
		exec := func(i int, c llm.Part) {
			if cutOff {
				results[i] = h.Call(c, true)
				return
			}
			wait, no := same.before(c)
			if no != "" {
				refused.Add(1)
				results[i] = llm.Part{Type: "tool_result", ID: c.ID, Name: c.Name, Content: no, IsError: true}
				return
			}
			pause(ctx, wait)
			res := h.Call(c, false)
			res.Content = same.note(c, res)
			results[i] = res
		}
		// Delegated tasks run in parallel; everything else in order.
		for i, c := range calls {
			if c.Name == "delegate_task" && !cutOff {
				wg.Add(1)
				go func() { defer wg.Done(); exec(i, c) }()
			}
		}
		for i, c := range calls {
			if ctx.Err() != nil {
				break
			}
			if c.Name != "delegate_task" || cutOff {
				exec(i, c)
			}
		}
		wg.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := h.Save("user", results, "", "", llm.Usage{}); err != nil {
			return err
		}
		if int(refused.Load()) < len(calls) {
			stuck = 0
		} else if stuck++; stuck == maxStuck {
			wrapUp(h, p, "You keep making calls that were already answered")
			return errors.New("the agent kept repeating the same calls, so this message ends here; say it in other words or choose another model")
		}
	}
	wrapUp(h, p, "You reached the step limit for this message")
	return errors.New("the agent reached its step limit for this message; send another message to continue")
}

// hidden is text for the model that the person is not shown.
func hidden(text string) []llm.Part { return []llm.Part{{Type: "text", Text: text, Hidden: true}} }

// nothingToAdd reports whether a model asked to look over its work found it
// well: it said so, or said something that is only the message the person
// already has.
func nothingToAdd(resp *llm.Response, look owed) bool {
	var said strings.Builder
	for _, p := range resp.Message.Parts {
		switch p.Type {
		case "tool_call":
			return false
		case "text":
			said.WriteString(p.Text)
		}
	}
	text := strings.ToLower(strings.Trim(strings.TrimSpace(said.String()), "*_`.!\"' "))
	return !look.Wrong || text == "" || strings.HasPrefix(text, "ok") && len(text) < 40
}

// wrapUp leaves the person a message when a turn is ended for the model: what
// was done, what works, what is left. Without it the turn ends on a tool
// result and the conversation looks abandoned (the error itself is kept
// with the turn, not in the conversation).
func wrapUp(h host, p plan, why string) {
	if p.Sub || h.Ctx().Err() != nil {
		return
	}
	note := why + ": no more tool calls. Write the user a short summary in their language: what you built or changed, what works, what failed and why, and what is left (what they can do, or what to ask you next)."
	text := ""
	if hist, err := h.History(); err == nil {
		// The last turn holds the tool results: the note goes with them
		// (some providers refuse two user turns in a row).
		ask := llm.Part{Type: "text", Text: note, Hidden: true}
		if n := len(hist); n > 0 && hist[n-1].Role == "user" {
			hist[n-1].Parts = append(append([]llm.Part{}, hist[n-1].Parts...), ask)
		} else {
			hist = append(hist, llm.Message{Role: "user", Parts: []llm.Part{ask}})
		}
		req := llm.Request{Model: p.Model, System: p.System, Messages: hist, Tools: p.Tools, MaxTokens: min(p.MaxOut, 4000), Effort: p.Effort, Reasoning: p.Reasoning}
		if resp, err := streamRetrying(h, p.Provider, req, retries, func(llm.Event) {}); err == nil {
			for _, part := range resp.Message.Parts {
				if part.Type == "text" {
					text += part.Text
				}
			}
		}
	}
	if strings.TrimSpace(text) == "" {
		text = "I stopped here before finishing (I reached the step limit for one message, or went round in circles). What I built so far stays as it is. Send another message to go on, or tell me what to change."
	}
	h.Save("assistant", []llm.Part{{Type: "text", Text: strings.TrimSpace(text)}}, "", p.Model, llm.Usage{})
}

// streamRetrying calls the model, trying again with growing waits when the
// provider is rate limited, overloaded or briefly unreachable, and tells
// the user about each wait (agent.retry). A call that already produced
// output is never repeated. tries is how many times it is sent at most.
func streamRetrying(h host, p llm.Provider, req llm.Request, tries int, onEvent func(llm.Event)) (*llm.Response, error) {
	return llm.Retry(h.Ctx(), tries, func() (*llm.Response, bool, error) {
		started := false
		resp, err := llm.StreamModels(h.Ctx(), p, req, func(ev llm.Event) {
			started = true
			onEvent(ev)
		})
		return resp, started, err
	}, func(n int, wait time.Duration, err error) {
		h.Warn("model call failed; trying again", "attempt", n, "wait", wait, "error", err)
		h.Emit("agent.retry", map[string]any{"reason": retryReason(err), "attempt": n, "max": tries - 1,
			"seconds": int(wait.Round(time.Second) / time.Second)})
	})
}
