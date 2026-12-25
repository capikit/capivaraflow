package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/rolelink"
)

// The assistant role: the model loop of a turn (runTurn) in a process of
// its own. The server listens on a local socket; the assistant process
// connects and waits. For each turn the server sends "start" with the plan;
// the assistant runs the loop and asks the server for everything the host
// interface names (history, save, emit, call…); it ends with "done". One
// JSON object per line, in both directions.

// The wire is shared with the other roles (internal/rolelink).
type (
	frame = rolelink.Frame
	wire  = rolelink.Wire
)

var (
	newWire = rolelink.NewWire
	body    = rolelink.Body
)

// What crosses in each message.
type (
	wirePlan struct {
		Spec      llm.Spec   `json:"spec"`
		Kind      string     `json:"kind"`
		Model     string     `json:"model"`
		System    string     `json:"system"`
		Tools     []llm.Tool `json:"tools"`
		MaxIts    int        `json:"maxIts"`
		MaxOut    int        `json:"maxOut"`
		Small     int        `json:"small"`
		Effort    string     `json:"effort"`
		Reasoning string     `json:"reasoning"`
	}
	wireCompact struct {
		Fixed int  `json:"fixed"`
		Force bool `json:"force"`
	}
	wireSave struct {
		Role  string     `json:"role"`
		Parts []llm.Part `json:"parts"`
		Kind  string     `json:"kind"`
		Model string     `json:"model"`
		Usage llm.Usage  `json:"usage"`
	}
	wireEmit struct {
		Event   string         `json:"event"`
		Payload map[string]any `json:"payload"`
	}
	wireCall struct {
		Call   llm.Part `json:"call"`
		CutOff bool     `json:"cutOff"`
	}
	wireDone struct {
		Error    string `json:"error,omitempty"`
		Problem  string `json:"problem,omitempty"`
		Canceled bool   `json:"canceled,omitempty"`
	}
)

// --- the server's side -------------------------------------------------------

// Assistants is the server's end of the link to the assistant process.
type Assistants struct {
	log   *slog.Logger
	mu    sync.Mutex
	link  *wire
	turns map[string]*remoteTurn
}

type remoteTurn struct {
	host host
	done chan wireDone
	// in holds the turn's requests in the order they came: what is saved
	// and shown keeps its order. Tool calls alone run beside it.
	in chan frame
	// ended is closed when the server stops serving the turn.
	ended chan struct{}
	// calls counts the tool calls still running for it (a turn is not
	// over, and its conversation not free, while one is).
	calls sync.WaitGroup
}

// NewAssistants makes the server's end; Serve accepts the assistant process.
func NewAssistants(log *slog.Logger) *Assistants {
	return &Assistants{log: log, turns: map[string]*remoteTurn{}}
}

// Connected reports whether an assistant process is there to run turns.
func (s *Assistants) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link != nil
}

// Close ends the link to the assistant process, if there is one.
func (s *Assistants) Close() {
	s.mu.Lock()
	w := s.link
	s.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

// Serve accepts assistant processes on l until it is closed. One runs the
// turns at a time: a new one takes over from the one before.
func (s *Assistants) Serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go s.attach(c)
	}
}

func (s *Assistants) attach(c io.ReadWriteCloser) {
	w := newWire(c)
	s.mu.Lock()
	old := s.link
	s.link = w
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	s.log.Info("the assistant process is connected")
	for {
		f, err := w.Read()
		if err != nil {
			break
		}
		s.mu.Lock()
		t := s.turns[f.Turn]
		s.mu.Unlock()
		if t == nil {
			continue
		}
		if f.Op == "call" {
			// Tool calls take long and run side by side.
			s.mu.Lock()
			live := s.turns[f.Turn] == t // not a turn that is ending
			if live {
				t.calls.Add(1)
			}
			s.mu.Unlock()
			if !live {
				continue
			}
			go func() { defer t.calls.Done(); sendReply(w, s.answer(t.host, f)) }()
			continue
		}
		select {
		case t.in <- f:
		case <-t.ended:
		}
	}
	w.Leave()
	c.Close()
	s.mu.Lock()
	if s.link == w {
		s.link = nil
	}
	s.mu.Unlock()
	s.log.Warn("the assistant process went away")
}

// answer does what the assistant asked of the turn's host.
func (s *Assistants) answer(h host, f frame) frame {
	out := frame{Op: "reply", Turn: f.Turn, ID: f.ID}
	fail := func(err error) frame {
		if err != nil {
			out.Err = err.Error()
		}
		return out
	}
	switch f.Op {
	case "history":
		hist, err := h.History()
		out.Body = body(hist)
		return fail(err)
	case "compact":
		var in wireCompact
		if err := json.Unmarshal(f.Body, &in); err != nil {
			return fail(err)
		}
		return fail(h.Compact(in.Fixed, in.Force))
	case "save":
		var in wireSave
		if err := json.Unmarshal(f.Body, &in); err != nil {
			return fail(err)
		}
		return fail(h.Save(in.Role, in.Parts, in.Kind, in.Model, in.Usage))
	case "left":
		next, err := h.Left()
		out.Body = body(next)
		return fail(err)
	case "emit":
		var in wireEmit
		if err := json.Unmarshal(f.Body, &in); err != nil {
			return fail(err)
		}
		h.Emit(in.Event, in.Payload)
	case "call":
		var in wireCall
		if err := json.Unmarshal(f.Body, &in); err != nil {
			return fail(err)
		}
		out.Body = body(h.Call(in.Call, in.CutOff))
	case "warn":
		var in wireEmit
		if err := json.Unmarshal(f.Body, &in); err == nil {
			h.Warn(in.Event, "detail", in.Payload)
		}
	default:
		return fail(fmt.Errorf("unknown request %q", f.Op))
	}
	return out
}

// errAssistantGone ends a turn whose assistant process stopped.
var errAssistantGone = errors.New("the assistant process stopped while working; send the message again")

// run has the assistant process run a turn and serves it until it ends.
// started is false when the turn never reached the process (the caller
// then runs it itself).
func (s *Assistants) run(l *local, spec llm.Spec) (started bool, err error) {
	p, err := l.Plan()
	if err != nil {
		return true, err
	}
	s.mu.Lock()
	w := s.link
	id := domain.NewID()
	t := &remoteTurn{host: l, done: make(chan wireDone, 1), in: make(chan frame, 256), ended: make(chan struct{})}
	if w != nil {
		s.turns[id] = t
	}
	s.mu.Unlock()
	if w == nil {
		return false, nil
	}
	defer func() {
		s.mu.Lock()
		delete(s.turns, id) // no new call is taken for it after this
		s.mu.Unlock()
		// As when it runs in the server, the turn ends after its tool calls
		// have: a stopped one is not followed by a new turn while a call
		// of it still unwinds. A call that ignores the stop is not waited
		// for forever.
		waited := make(chan struct{})
		go func() { t.calls.Wait(); close(waited) }()
		select {
		case <-waited:
		case <-time.After(callUnwind):
		}
	}()
	start := wirePlan{Spec: spec, Kind: p.Kind, Model: p.Model, System: p.System, Tools: p.Tools, MaxIts: p.MaxIts,
		MaxOut: p.MaxOut, Small: p.Small, Effort: p.Effort, Reasoning: p.Reasoning}
	if err := w.Send(frame{Op: "start", Turn: id, Body: body(start)}); err != nil {
		return false, nil
	}
	ctx := l.Ctx()
	ended := t.ended
	defer close(ended)
	go func() { // the turn's requests, in order
		for {
			select {
			case f := <-t.in:
				if f.Op == "done" { // after everything the turn sent before it
					var d wireDone
					json.Unmarshal(f.Body, &d)
					t.done <- d
					return
				}
				reply := s.answer(l, f)
				if f.ID != 0 {
					sendReply(w, reply)
				}
			case <-ended:
				return
			}
		}
	}()
	select {
	case d := <-t.done:
		return true, d.err()
	case <-ctx.Done():
		w.Send(frame{Op: "stop", Turn: id})
		return true, ctx.Err()
	case <-w.Gone:
		return true, errAssistantGone
	}
}

// callUnwind is how long an ended turn waits for its tool calls to return.
var callUnwind = 30 * time.Second

// sendReply answers a request of the assistant process. An answer too
// large for the link (a very long conversation) becomes an error for that
// request: the process is told, instead of waiting for what cannot come
// or losing the link with every other turn on it.
func sendReply(w *rolelink.Wire, reply frame) {
	if err := w.Send(reply); err != nil && !errors.Is(err, net.ErrClosed) {
		w.Send(frame{Op: reply.Op, Turn: reply.Turn, ID: reply.ID, Err: "the answer could not be sent to the assistant process: " + err.Error()})
	}
}

func (d wireDone) err() error {
	switch {
	case d.Canceled:
		return context.Canceled
	case d.Error == "":
		return nil
	case d.Problem != "":
		return &llm.CLIError{Problem: d.Problem, Msg: d.Error} // the same words as when the turn runs in the server
	}
	return errors.New(d.Error)
}

// --- the assistant process's side ---------------------------------------------

// RunAssistant runs turns for the server at the other end of c until the
// connection ends or ctx does.
func RunAssistant(ctx context.Context, c io.ReadWriteCloser, log *slog.Logger) error {
	w := newWire(c)
	var mu sync.Mutex
	stops := map[string]context.CancelFunc{}
	waits := map[uint64]chan frame{}
	var seq atomic.Uint64
	go func() { <-ctx.Done(); c.Close() }()
	ask := func(tctx context.Context, turn, op string, in any) (frame, error) {
		id := seq.Add(1)
		ch := make(chan frame, 1)
		mu.Lock()
		waits[id] = ch
		mu.Unlock()
		defer func() { mu.Lock(); delete(waits, id); mu.Unlock() }()
		if err := w.Send(frame{Op: op, Turn: turn, ID: id, Body: body(in)}); err != nil {
			return frame{}, err
		}
		select {
		case f := <-ch:
			if f.Err != "" {
				return f, errors.New(f.Err)
			}
			return f, nil
		case <-tctx.Done():
			return frame{}, tctx.Err()
		}
	}
	tell := func(turn, op string, in any) { w.Send(frame{Op: op, Turn: turn, Body: body(in)}) }
	for {
		f, err := w.Read()
		if err != nil {
			mu.Lock()
			for _, stop := range stops {
				stop()
			}
			mu.Unlock()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		switch f.Op {
		case "reply":
			mu.Lock()
			ch := waits[f.ID]
			mu.Unlock()
			if ch != nil {
				ch <- f
			}
		case "stop":
			mu.Lock()
			if stop := stops[f.Turn]; stop != nil {
				stop()
			}
			mu.Unlock()
		case "start":
			var wp wirePlan
			if err := json.Unmarshal(f.Body, &wp); err != nil {
				w.Send(frame{Op: "done", Turn: f.Turn, Body: body(wireDone{Error: "assistant: " + err.Error()})})
				continue
			}
			tctx, stop := context.WithCancel(ctx)
			mu.Lock()
			stops[f.Turn] = stop
			mu.Unlock()
			go func(turn string) {
				defer func() { stop(); mu.Lock(); delete(stops, turn); mu.Unlock() }()
				h := &remoteHost{ctx: tctx, turn: turn, plan: wp, ask: ask, tell: tell}
				var d wireDone
				if err := runTurn(h); err != nil {
					d = wireDone{Error: err.Error(), Problem: llm.Problem(err), Canceled: errors.Is(err, context.Canceled)}
				}
				if err := w.Send(frame{Op: "done", Turn: turn, Body: body(d)}); err != nil {
					log.Warn("telling the server a turn ended", "error", err)
				}
			}(f.Turn)
		}
	}
}

// remoteHost is the host of a turn that runs in the assistant process: each
// method asks the server.
type remoteHost struct {
	ctx  context.Context
	turn string
	plan wirePlan
	ask  func(ctx context.Context, turn, op string, in any) (frame, error)
	// tell sends without waiting for an answer (progress, log lines).
	tell func(turn, op string, in any)
}

func (h *remoteHost) Ctx() context.Context { return h.ctx }

func (h *remoteHost) Plan() (plan, error) {
	p, err := h.plan.Spec.Build()
	if err != nil {
		return plan{}, err
	}
	w := h.plan
	return plan{Provider: p, Kind: w.Kind, Model: w.Model, System: w.System, Tools: w.Tools, MaxIts: w.MaxIts,
		MaxOut: w.MaxOut, Small: w.Small, Effort: w.Effort, Reasoning: w.Reasoning}, nil
}

func (h *remoteHost) History() ([]llm.Message, error) {
	f, err := h.ask(h.ctx, h.turn, "history", nil)
	if err != nil {
		return nil, err
	}
	var hist []llm.Message
	return hist, json.Unmarshal(f.Body, &hist)
}

func (h *remoteHost) Compact(fixed int, force bool) error {
	_, err := h.ask(h.ctx, h.turn, "compact", wireCompact{Fixed: fixed, Force: force})
	return err
}

func (h *remoteHost) Save(role string, parts []llm.Part, kind, model string, u llm.Usage) error {
	_, err := h.ask(h.ctx, h.turn, "save", wireSave{Role: role, Parts: parts, Kind: kind, Model: model, Usage: u})
	return err
}

func (h *remoteHost) Left() (owed, error) {
	var next owed
	f, err := h.ask(h.ctx, h.turn, "left", nil)
	if err != nil {
		return next, err
	}
	err = json.Unmarshal(f.Body, &next)
	return next, err
}

func (h *remoteHost) Emit(event string, payload map[string]any) {
	h.tell(h.turn, "emit", wireEmit{Event: event, Payload: payload})
}

func (h *remoteHost) Call(c llm.Part, cutOff bool) llm.Part {
	res := llm.Part{Type: "tool_result", ID: c.ID, Name: c.Name, IsError: true}
	f, err := h.ask(h.ctx, h.turn, "call", wireCall{Call: c, CutOff: cutOff})
	if err != nil {
		res.Content = "the tool could not be reached: " + err.Error()
		return res
	}
	if err := json.Unmarshal(f.Body, &res); err != nil {
		res.Content = "the tool's result could not be read: " + err.Error()
	}
	return res
}

func (h *remoteHost) Warn(msg string, args ...any) {
	h.tell(h.turn, "warn", wireEmit{Event: msg, Payload: map[string]any{"args": fmt.Sprint(args...)}})
}
