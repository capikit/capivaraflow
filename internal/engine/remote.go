package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/rolelink"
	"capivaraflow/internal/script"
)

// The worker role: steps that only compute (shape data, evaluate code,
// call an HTTP address) run in a process of their own, so a script that
// eats memory or a huge payload takes down that process and not the
// server. The server keeps everything else of a run: the order of the
// steps, what is stored, the events, pauses, and every step that needs
// something only the server has (containers, tables, infrastructure,
// other workflows, a person's answer).
//
// For each such step the server sends "run" with the step, its input and
// what the expressions may read; the worker executes it and answers "done"
// with the output and the log. What it asks the server for on the way is the
// step's connection ("credential") and the item of another step that one of
// the input came from ("item"). One JSON object per line.

// portable are the step types a worker process may run: they use nothing
// of nodes.Context but parameters, expressions, items, the connection and
// the log. A type is added here only after checking that.
var portable = map[string]bool{
	"core.set": true, "core.code": true, "core.limit": true, "core.sort": true, "core.aggregate": true,
	"core.if": true, "core.switch": true, "core.filter": true, "core.merge": true, "core.text": true,
	"core.crypto": true, "core.jwt": true, "core.datetime": true, "core.html": true, "core.xml": true,
	"core.markdown": true, "core.csv": true, "core.json": true, "core.summarize": true, "core.dedupe": true,
	"core.rename": true, "core.compare": true, "http.request": true,
}

// Portable reports whether a worker process may run the step.
func Portable(n domain.Node) bool {
	if !portable[n.Type] {
		return false
	}
	if n.Type == "core.code" {
		// Other languages run in containers, which the server holds.
		lang, _ := n.Params["language"].(string)
		return lang == "" || lang == "javascript"
	}
	if n.Type == "http.request" {
		raw, _ := n.Params["url"].(string)
		return outsideHost(raw)
	}
	return true
}

// outsideHost reports whether an HTTP step's address surely names a host
// outside the workspace. An application of the workspace is reached by its
// name through the server (nodeContext.Dial), so a single-label host, or
// one an expression decides, stays in the server.
func outsideHost(raw string) bool {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "{{"); i >= 0 {
		// The host must be written out, and end, before the expression.
		raw = raw[:i]
		rest := strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://")
		if !strings.ContainsAny(rest, "/?") {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	return !appName(u.Hostname())
}

// maxStepFrame: a step whose input is larger than this runs in the server
// instead of being copied to the worker.
var maxStepFrame = 16 << 20

// What crosses in each message.
type (
	wireStep struct {
		Execution domain.Execution         `json:"execution"`
		Node      domain.Node              `json:"node"`
		In        map[string][]domain.Item `json:"in"`
		Outputs   map[string][]domain.Item `json:"outputs"`
		Links     nodes.RunLinks           `json:"links"`
		EnvVars   map[string]any           `json:"envVars"`
		Follow    bool                     `json:"follow,omitempty"` // say what the items were made from (origin.go)
	}
	wireStepDone struct {
		Out   nodes.Result       `json:"out,omitempty"`
		From  map[string][][]int `json:"from,omitempty"`
		Logs  []domain.LogLine   `json:"logs,omitempty"`
		Error string             `json:"error,omitempty"`
	}
	wireItem struct {
		Step string `json:"step"`
		Item int    `json:"item"` // of the input
	}
	wireCredential struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
)

// errWorkerGone ends a step whose worker process went away.
var errWorkerGone = errors.New("the worker process stopped while running this step (a script or its data may have needed more memory than roles.worker_memory_mb gives)")

// --- the server's side -------------------------------------------------------

// Workers is the server's end of the link to the worker process.
type Workers struct {
	log   *slog.Logger
	mu    sync.Mutex
	link  *rolelink.Wire
	left  time.Time // when the last one went away (or, before the first, when this began)
	steps map[string]*remoteStep
	seq   atomic.Uint64
}

type remoteStep struct {
	nc   *nodeContext
	done chan wireStepDone
}

func NewWorkers(log *slog.Logger) *Workers {
	return &Workers{log: log, steps: map[string]*remoteStep{}, left: time.Now()}
}

// SetWorkers makes the engine hand portable steps to the worker process
// when one is connected.
func (e *Engine) SetWorkers(w *Workers) { e.workers = w }

// Connected reports whether a worker process is on the link.
func (s *Workers) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link != nil
}

// Close ends the link to the worker process, if there is one.
func (s *Workers) Close() {
	s.mu.Lock()
	w := s.link
	s.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

// Serve accepts worker processes on l until it is closed.
func (s *Workers) Serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go s.attach(c)
	}
}

// attach reads one worker's messages until it goes away. A new process
// takes the place of an older one.
func (s *Workers) attach(c net.Conn) {
	w := rolelink.NewWire(c)
	s.mu.Lock()
	old := s.link
	s.link = w
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	s.log.Info("the worker process is connected")
	for {
		f, err := w.Read()
		if err != nil {
			break
		}
		s.mu.Lock()
		st := s.steps[f.Turn]
		s.mu.Unlock()
		if st == nil {
			// A step that ended here (stopped, timed out) while the worker
			// still asks about it: answered, so the worker does not wait.
			if f.Op != "done" {
				w.Send(rolelink.Frame{Op: "reply", Turn: f.Turn, ID: f.ID, Err: "the step has ended"})
			}
			continue
		}
		switch f.Op {
		case "credential", "item":
			go func() { w.Send(st.answer(f)) }()
		case "done":
			var d wireStepDone
			if err := json.Unmarshal(f.Body, &d); err != nil {
				d = wireStepDone{Error: "the worker's answer could not be read: " + err.Error()}
			}
			select {
			case st.done <- d:
			default:
			}
		}
	}
	w.Leave()
	c.Close()
	s.mu.Lock()
	if s.link == w {
		s.link, s.left = nil, time.Now()
	}
	s.mu.Unlock()
	s.log.Warn("the worker process went away")
}

// answer is what the server tells the worker process while it runs a step.
func (st *remoteStep) answer(f rolelink.Frame) rolelink.Frame {
	reply := rolelink.Frame{Op: "reply", Turn: f.Turn, ID: f.ID}
	var v any
	var err error
	if f.Op == "credential" {
		var c wireCredential
		c.Type, c.Data, err = st.nc.Credential()
		v = c
	} else {
		var q wireItem
		if err = json.Unmarshal(f.Body, &q); err == nil {
			v, err = st.nc.itemOf(q.Step, q.Item)
		}
	}
	if err == nil {
		reply.Body, err = rolelink.Encode(v)
	}
	if err != nil {
		reply.Err = err.Error()
	}
	return reply
}

// run has the worker process execute one attempt of a step. started is
// false when the step did not go (nobody connected, or it is too large to
// copy): the caller runs it in the server.
func (s *Workers) run(nc *nodeContext) (out nodes.Result, started bool, err error) {
	s.mu.Lock()
	w := s.link
	s.mu.Unlock()
	if w == nil {
		return nil, false, nil
	}
	ex := *nc.ex
	ex.Graph = domain.Graph{} // the step is enough; the whole workflow stays here
	// What cannot be copied (too large, or a value JSON has no form for)
	// runs in the server, where nothing is copied.
	req, err := rolelink.Encode(wireStep{Execution: ex, Node: nc.node, In: nc.in, Outputs: nc.outputs,
		Links: nc.Links(), EnvVars: nc.eng.opts.EnvVars, Follow: nc.trail != nil})
	if err != nil || len(req) > maxStepFrame {
		return nil, false, nil
	}
	id := fmt.Sprintf("%s/%s/%d", nc.ex.ID, nc.node.ID, s.seq.Add(1))
	st := &remoteStep{nc: nc, done: make(chan wireStepDone, 1)}
	s.mu.Lock()
	s.steps[id] = st
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.steps, id)
		s.mu.Unlock()
	}()
	if err := w.Send(rolelink.Frame{Op: "run", Turn: id, Body: req}); err != nil {
		return nil, false, nil
	}
	select {
	case d := <-st.done:
		for _, l := range d.Logs {
			nc.logs.add(l.Message)
		}
		if d.Error != "" {
			return nil, true, errors.New(d.Error)
		}
		out := integers(d.Out)
		nc.trail.heard(out, d.From)
		return out, true, nil
	case <-nc.ctx.Done():
		w.Send(rolelink.Frame{Op: "stop", Turn: id})
		return nil, true, nc.ctx.Err()
	case <-w.Gone:
		return nil, true, errWorkerGone
	}
}

// --- the worker process's side -----------------------------------------------

// RunWorker is the worker process: it serves the steps the server sends on
// conn until the connection or ctx ends. reg holds the step types it knows.
func RunWorker(ctx context.Context, conn net.Conn, reg *nodes.Registry, js *script.Engine, log *slog.Logger) error {
	defer conn.Close()
	w := rolelink.NewWire(conn)
	go func() { <-ctx.Done(); conn.Close() }()

	var mu sync.Mutex
	replies := map[uint64]chan rolelink.Frame{}
	stops := map[string]context.CancelFunc{}
	var seq atomic.Uint64
	ask := func(stepCtx context.Context, turn, op string, about, out any) error {
		id := seq.Add(1)
		ch := make(chan rolelink.Frame, 1)
		mu.Lock()
		replies[id] = ch
		mu.Unlock()
		defer func() { mu.Lock(); delete(replies, id); mu.Unlock() }()
		if err := w.Send(rolelink.Frame{Op: op, Turn: turn, ID: id, Body: rolelink.Body(about)}); err != nil {
			return err
		}
		select {
		case f := <-ch:
			if f.Err != "" {
				return errors.New(f.Err)
			}
			return json.Unmarshal(f.Body, out)
		case <-stepCtx.Done():
			return stepCtx.Err() // the step was stopped: nobody will answer
		case <-w.Gone:
			return errors.New("the server went away")
		}
	}
	for {
		f, err := w.Read()
		if err != nil {
			w.Leave()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		switch f.Op {
		case "reply":
			mu.Lock()
			ch := replies[f.ID]
			mu.Unlock()
			if ch != nil {
				ch <- f
			}
		case "stop":
			mu.Lock()
			stop := stops[f.Turn]
			mu.Unlock()
			if stop != nil {
				stop()
			}
		case "run":
			var step wireStep
			if err := json.Unmarshal(f.Body, &step); err != nil {
				w.Send(rolelink.Frame{Op: "done", Turn: f.Turn, Body: rolelink.Body(wireStepDone{Error: "worker: " + err.Error()})})
				continue
			}
			stepCtx, stop := context.WithCancel(ctx)
			mu.Lock()
			stops[f.Turn] = stop
			mu.Unlock()
			go func(turn string) {
				defer func() {
					stop()
					mu.Lock()
					delete(stops, turn)
					mu.Unlock()
				}()
				d := runStep(stepCtx, reg, js, log, step, &remoteContext{links: step.Links,
					credential: func() (string, map[string]any, error) {
						var c wireCredential
						err := ask(stepCtx, turn, "credential", nil, &c)
						return c.Type, c.Data, err
					},
					item: func(name string, i int) (domain.Item, error) {
						var it domain.Item
						err := ask(stepCtx, turn, "item", wireItem{name, i}, &it)
						it, _ = script.Normalize(it).(map[string]any)
						return it, err
					}})
				if err := w.Send(rolelink.Frame{Op: "done", Turn: turn, Body: doneBody(d)}); err != nil {
					log.Warn("the step's result did not reach the server", "error", err)
				}
			}(f.Turn)
		}
	}
}

// doneBody encodes a step's result. One that cannot be sent (larger than
// the link carries, or holding a value JSON has no form for) becomes that
// step's error: the link, and the other steps on it, go on.
func doneBody(d wireStepDone) json.RawMessage {
	b, err := rolelink.Encode(d)
	switch {
	case errors.Is(err, rolelink.ErrTooLarge):
		d = wireStepDone{Logs: d.Logs, Error: fmt.Sprintf("the step's output is too large for the worker process (the limit is %d MB): make it smaller, or split the items", rolelink.MaxFrame>>20)}
	case err != nil:
		d = wireStepDone{Logs: d.Logs, Error: "the step's output cannot be passed on: " + err.Error()}
	default:
		return b
	}
	if b, err = rolelink.Encode(d); err != nil { // the logs themselves
		b = rolelink.Body(wireStepDone{Error: d.Error})
	}
	return b
}

// integers gives whole numbers back the type they had: JSON makes every
// number a float, which is written and compared another way.
func integers[M ~map[string][]domain.Item](ports M) M {
	for _, items := range ports {
		for i, it := range items {
			items[i], _ = script.Normalize(it).(map[string]any)
		}
	}
	return ports
}

// starting waits for a worker process that is about to connect: one that
// just ended, or the first. When none has been there for a while the steps
// do not wait.
func (s *Workers) starting(ctx context.Context) {
	s.mu.Lock()
	wait := time.Until(s.left.Add(workerStartWait))
	if s.link != nil {
		wait = 0
	}
	s.mu.Unlock()
	if wait > 0 {
		s.back(ctx, wait)
	}
}

// back waits for a worker process to be connected again, up to d.
func (s *Workers) back(ctx context.Context, d time.Duration) bool {
	for until := time.Now().Add(d); ; {
		s.mu.Lock()
		ok := s.link != nil
		s.mu.Unlock()
		if ok || !time.Now().Before(until) {
			return ok
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// workerBackWait is how long a step waits for the worker process to come
// back after it went away under that same step.
var workerBackWait = time.Minute

// workerStartWait is how long a step waits for one that is starting.
var workerStartWait = 5 * time.Second

// runStep executes one step in the worker process.
func runStep(ctx context.Context, reg *nodes.Registry, js *script.Engine, log *slog.Logger, step wireStep, remote *remoteContext) wireStepDone {
	typ, ok := reg.Get(step.Node.Type)
	if !ok || !Portable(step.Node) {
		return wireStepDone{Error: fmt.Sprintf("the worker process does not run %s steps", step.Node.Type)}
	}
	// An engine with nothing of the server's: no database, no vault, no
	// containers. The step's context asks the server where it must.
	eng := New(reg, js, nil, eventbus.New(), nil, nil, Options{EnvVars: step.EnvVars}, log)
	logs := &logBuffer{}
	nc := &nodeContext{ctx: ctx, eng: eng, ex: &step.Execution, node: step.Node, desc: typ.Descriptor(),
		in: integers(step.In), outputs: integers(step.Outputs), logs: logs, remote: remote}
	if step.Follow {
		nc.trail = newTrail((*trail)(nil).lots("", nc.in, nil))
	}
	out, err := safeExecute(typ, nc)
	d := wireStepDone{Out: out, From: nc.trail.sources(out), Logs: logs.lines()}
	if err != nil {
		d.Out, d.From, d.Error = nil, nil, err.Error()
	}
	return d
}

// remoteContext is what a step's context in the worker process gets from
// the server instead of from the engine around it.
type remoteContext struct {
	links      nodes.RunLinks
	credential func() (string, map[string]any, error)
	item       func(step string, item int) (domain.Item, error)
}
