package engine

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
)

// This file holds what steps use to steer a run (nodes.Flow): loop bodies,
// answers to the HTTP request that started the run, pauses (waits and
// approvals) and the error workflow called when a run fails.

// errTimedOut is the cause of a run stopped by its time limit.
var errTimedOut = errors.New("execution timed out")

type budgetKey struct{}

// budget is a run's time limit. It stops counting while a step of the run
// is paused, so waiting for a person does not use up the run's time.
type budget struct {
	mu        sync.Mutex
	remaining time.Duration
	since     time.Time
	timer     *time.Timer
	paused    int
	done      bool
	cancel    context.CancelCauseFunc
}

func newBudget(d time.Duration, cancel context.CancelCauseFunc) *budget {
	b := &budget{remaining: d, since: time.Now(), cancel: cancel}
	b.timer = time.AfterFunc(d, func() { cancel(errTimedOut) })
	return b
}

func (b *budget) pause() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paused == 0 && !b.done && b.timer.Stop() {
		b.remaining -= time.Since(b.since)
	}
	b.paused++
}

func (b *budget) resume() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.paused--
	if b.paused == 0 && !b.done {
		b.since = time.Now()
		if b.remaining < time.Second {
			b.remaining = time.Second
		}
		b.timer = time.AfterFunc(b.remaining, func() { b.cancel(errTimedOut) })
	}
}

func (b *budget) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.done = true
	b.timer.Stop()
}

// flowState is the engine's memory of paused steps and of HTTP requests
// waiting for an answer. The pauses are filled in again when the server is
// back (see pausedRuns); the requests end with the server.
type flowState struct {
	mu         sync.Mutex
	secret     []byte // the key of the links that answer pauses (see openLinkKey)
	waits      map[string]*waitEntry
	responders map[string]chan nodes.HTTPResponse
	decided    map[string]map[string]Decision // by run, then step (see Decide)
}

type waitEntry struct {
	Wait
	ch chan map[string]any
	// kept and path are where the run remembers the pause (kept.go).
	kept *keeper
	path string
	// copied: the run waited before this server was opened paused, and goes
	// on in the server this one is a copy of.
	copied bool
}

// ErrCopied refuses the answer to such a run.
var ErrCopied error = copied{}

type copied struct{}

func (copied) Error() string {
	return "this server is a copy opened paused: what was waiting goes on in the server it was copied from"
}
func (copied) Unwrap() error { return domain.ErrConflict }

// Wait is a paused step, as the API lists it.
type Wait struct {
	ID          string         `json:"id"`
	ExecutionID string         `json:"executionId"`
	WorkspaceID string         `json:"workspaceId"`
	WorkflowID  string         `json:"workflowId"`
	NodeID      string         `json:"nodeId"`
	NodeName    string         `json:"nodeName"`
	Kind        string         `json:"kind"`
	Info        map[string]any `json:"info"`
	CreatedAt   time.Time      `json:"createdAt"`
	Deadline    *time.Time     `json:"deadline,omitempty"`
}

func (f *flowState) init() {
	if f.secret == nil {
		f.secret = make([]byte, 32)
		_, _ = rand.Read(f.secret)
		f.waits = map[string]*waitEntry{}
		f.responders = map[string]chan nodes.HTTPResponse{}
		f.decided = map[string]map[string]Decision{}
	}
}

// linkKeySetting holds, sealed by the vault under a data key of its own, the
// key of the links that answer pauses.
const (
	linkKeySetting = "engine.link_key"
	linkKeyScope   = "system:links"
)

// openLinkKey reads the key of the links that answer pauses, or makes it the
// first time: a link somebody got before the server restarted still works.
func (e *Engine) openLinkKey(ctx context.Context) error {
	if e.vault == nil {
		return nil // each process has its own
	}
	if raw, err := e.store.Setting(ctx, linkKeySetting); err == nil {
		sealed, err := base64.StdEncoding.DecodeString(raw)
		if err == nil {
			var key []byte
			if key, err = e.vault.Decrypt(ctx, linkKeyScope, sealed); err == nil {
				e.flow.mu.Lock()
				defer e.flow.mu.Unlock()
				e.flow.init()
				e.flow.secret = key
				return nil
			}
		}
		e.log.Warn("the links sent to answer paused runs stop working: their key does not open", "error", err)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	e.flow.mu.Lock()
	e.flow.init()
	key := e.flow.secret
	e.flow.mu.Unlock()
	sealed, err := e.vault.Encrypt(ctx, linkKeyScope, key)
	if err != nil {
		return err
	}
	return e.store.SetSetting(ctx, linkKeySetting, base64.StdEncoding.EncodeToString(sealed))
}

// LinkToken is the secret part of a run's resume and approval links: only
// whoever got a link can answer the run's pauses.
func (e *Engine) LinkToken(executionID string) string {
	e.flow.mu.Lock()
	e.flow.init()
	key := e.flow.secret
	e.flow.mu.Unlock()
	m := hmac.New(sha256.New, key)
	m.Write([]byte(executionID))
	return hex.EncodeToString(m.Sum(nil))[:40]
}

// CheckLinkToken tells whether token is the link token of the execution.
func (e *Engine) CheckLinkToken(executionID, token string) bool {
	return subtle.ConstantTimeCompare([]byte(e.LinkToken(executionID)), []byte(token)) == 1
}

// Links are the public addresses that answer an execution's pauses.
func (e *Engine) Links(executionID string) nodes.RunLinks {
	base := ""
	if e.publicURL != nil {
		base = strings.TrimSuffix(e.publicURL(), "/")
	}
	tok := e.LinkToken(executionID)
	return nodes.RunLinks{
		Resume:   base + "/webhook-resume/" + executionID + "/" + tok,
		Approval: base + "/approval/" + executionID + "/" + tok,
	}
}

// Waits lists the paused steps of a workspace (all workspaces when empty),
// or of one execution.
func (e *Engine) Waits(workspaceID, executionID string) []Wait {
	e.flow.mu.Lock()
	defer e.flow.mu.Unlock()
	e.flow.init()
	out := []Wait{}
	for _, w := range e.flow.waits {
		if (workspaceID == "" || w.WorkspaceID == workspaceID) && (executionID == "" || w.ExecutionID == executionID) {
			out = append(out, w.Wait)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Resume answers a paused step. data is what the step receives (a decision
// and a comment for approvals, the request for webhook waits). Once it
// returns, the answer counts also if the server stops right after.
func (e *Engine) Resume(waitID string, data map[string]any) (Wait, error) {
	e.flow.mu.Lock()
	w := e.flow.waits[waitID]
	e.flow.mu.Unlock()
	if w != nil && w.copied {
		return Wait{}, ErrCopied
	}
	if w = e.takeWait(waitID); w == nil {
		return Wait{}, domain.ErrNotFound
	}
	w.kept.answered(w.path, &w.Wait, data, false)
	w.ch <- data // buffered: never blocks
	return w.Wait, nil
}

// takeWait takes a pause out of the ones that can be answered (nil: it is not
// there any more). Whoever gets it ends it, once.
func (e *Engine) takeWait(id string) *waitEntry {
	e.flow.mu.Lock()
	defer e.flow.mu.Unlock()
	e.flow.init()
	w := e.flow.waits[id]
	delete(e.flow.waits, id)
	return w
}

// ExpectResponse registers an HTTP request waiting for the run's Respond
// step. The returned function forgets it.
func (e *Engine) ExpectResponse(executionID string) (<-chan nodes.HTTPResponse, func()) {
	ch := make(chan nodes.HTTPResponse, 1)
	e.flow.mu.Lock()
	e.flow.init()
	e.flow.responders[executionID] = ch
	e.flow.mu.Unlock()
	return ch, func() { e.dropResponder(executionID) }
}

// LastAnswer is what a request that waited for a run gets when the run ended
// without an "Answer the request" step: the last step's items, or the error.
func LastAnswer(ex domain.Execution) (status int, body any) {
	if ex.Status != domain.StatusSuccess {
		return http.StatusInternalServerError, map[string]any{"executionId": ex.ID, "status": ex.Status, "error": ex.Error}
	}
	var last []domain.Item
	if len(ex.NodeRuns) > 0 {
		for _, items := range ex.NodeRuns[len(ex.NodeRuns)-1].Output {
			last = append(last, items...)
		}
	}
	switch len(last) {
	case 0:
		return http.StatusOK, map[string]any{"executionId": ex.ID, "status": "success"}
	case 1:
		return http.StatusOK, last[0]
	}
	return http.StatusOK, last
}

func (e *Engine) dropResponder(executionID string) {
	e.flow.mu.Lock()
	e.flow.init()
	delete(e.flow.responders, executionID)
	e.flow.mu.Unlock()
}

// --- nodes.Flow on the step context ---

var _ nodes.Flow = (*nodeContext)(nil)

func (c *nodeContext) Links() nodes.RunLinks {
	if c.remote != nil {
		return c.remote.links
	}
	return c.eng.Links(c.ex.ID)
}

func (c *nodeContext) executionVars() map[string]any {
	l := c.Links()
	return map[string]any{"id": c.ex.ID, "mode": string(c.ex.Mode), "resumeUrl": l.Resume, "approvalUrl": l.Approval}
}

func (c *nodeContext) Respond(r nodes.HTTPResponse) bool {
	f := &c.eng.flow
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()
	ch, ok := f.responders[c.ex.ID]
	if !ok {
		return false
	}
	delete(f.responders, c.ex.ID)
	ch <- r
	return true
}

// shortWait is the longest wait for a date that just holds the step: a pause
// gives the run's slot back and shows it as waiting, which is not worth it.
const shortWait = time.Minute

func (c *nodeContext) Suspend(req nodes.WaitRequest) (nodes.WaitAnswer, error) {
	e := c.eng
	if d, ok := e.decided(liveOf(c.ctx), c.node); ok {
		c.Log("not waiting (%s): the answer came with the run", req.Kind)
		if d.TimedOut {
			return nodes.WaitAnswer{}, nodes.ErrWaitTimeout
		}
		return nodes.WaitAnswer{Data: d.Data}, nil
	}
	if c.ex.Check {
		// A check run waits for nobody. Without an answer given with it,
		// time has passed, the call came, the person approved, so the plan
		// covers what follows.
		c.Log("check run: not waiting (%s)", req.Kind)
		switch req.Kind {
		case "time":
			return nodes.WaitAnswer{}, nodes.ErrWaitTimeout
		case "approval":
			return nodes.WaitAnswer{Data: map[string]any{"decision": "approved", "comment": "check run"}}, nil
		}
		return nodes.WaitAnswer{Data: map[string]any{"check": true}}, nil
	}
	place := c.nextCall()
	if r := c.kept.at(place); r != nil && r.Ended {
		return r.answer() // before the server restarted
	}
	w := c.kept.waitAt(place)
	if w == nil && req.Kind == "time" && req.Timeout <= shortWait {
		select {
		case <-time.After(req.Timeout):
		case <-c.ctx.Done():
			return nodes.WaitAnswer{}, c.ctx.Err()
		}
		c.kept.put(place, &record{Ended: true, TimedOut: true})
		return nodes.WaitAnswer{}, nodes.ErrWaitTimeout
	}
	if w == nil {
		w = c.newWait(req, place)
	}
	var timeout <-chan time.Time
	if w.Deadline != nil {
		t := time.NewTimer(time.Until(*w.Deadline))
		defer t.Stop()
		timeout = t.C
	}
	b, _ := c.ctx.Value(budgetKey{}).(*budget)
	b.pause()
	e.setWaiting(c.ex, c.node.ID, true)
	root := c.ex.ID
	live := liveOf(c.ctx)
	if live != nil {
		root = live.root // a called workflow runs in its caller's slot
	}
	e.slots.pause(root)
	back := live.aside(&w.Wait)
	defer func() {
		back()
		e.slots.resume(c.ctx, root)
		e.takeWait(w.ID)
		if !c.kept.leaving(c.ctx) {
			e.setWaiting(c.ex, c.node.ID, false)
		}
		b.resume()
	}()
	if req.Kind == "time" {
		c.Log("waiting until %s", w.Deadline.Format(time.RFC3339))
	} else {
		c.Log("waiting (%s)", req.Kind)
	}
	select {
	case data := <-w.ch:
		return nodes.WaitAnswer{Data: data}, nil
	case <-timeout:
		if e.takeWait(w.ID) == nil { // answered at the same moment
			return nodes.WaitAnswer{Data: <-w.ch}, nil
		}
		c.kept.answered(place, &w.Wait, nil, true)
		return nodes.WaitAnswer{}, nodes.ErrWaitTimeout
	case <-c.ctx.Done():
		return nodes.WaitAnswer{}, c.ctx.Err()
	}
}

// newWait makes a pause: it is written down before anybody can answer it.
func (c *nodeContext) newWait(req nodes.WaitRequest, place string) *waitEntry {
	w := &waitEntry{Wait: Wait{ID: domain.NewID(), ExecutionID: c.ex.ID, WorkspaceID: c.ex.WorkspaceID, WorkflowID: c.ex.WorkflowID,
		NodeID: c.node.ID, NodeName: c.node.Name, Kind: req.Kind, Info: req.Info, CreatedAt: time.Now().UTC()},
		ch: make(chan map[string]any, 1), kept: c.kept, path: place}
	if w.Info == nil {
		w.Info = map[string]any{}
	}
	if req.Timeout > 0 || req.Kind == "time" {
		d := w.CreatedAt.Add(req.Timeout)
		w.Deadline = &d
	}
	if why := c.kept.pause(place, &w.Wait); why != "" {
		c.Log("this run ends if the server restarts: %s", why)
	}
	f := &c.eng.flow
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()
	f.waits[w.ID] = w
	return w
}

// setWaiting tells that a step is paused, or goes on, and marks the execution
// "waiting" while any of its steps is paused and "running" when none is.
func (e *Engine) setWaiting(ex *domain.Execution, nodeID string, waiting bool) {
	status := domain.StatusRunning
	if waiting {
		status = domain.StatusWaiting
	}
	e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "node.status", map[string]any{"executionId": ex.ID, "nodeId": nodeID, "status": status})
	if !waiting && len(e.Waits("", ex.ID)) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.store.SetExecutionStatus(ctx, ex.ID, status); err != nil {
		e.log.Warn("execution status", "execution", ex.ID, "error", err)
	}
	e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "execution.status", map[string]any{"executionId": ex.ID, "status": status})
	e.changed(ex, status)
}

// RunBranch runs the body of a loop: the steps after one of the step's
// branch outputs, with items as their input. Steps that also come after the
// step's other outputs (after the loop) are left out.
func (c *nodeContext) RunBranch(port string, items []domain.Item) ([]domain.Item, error) {
	if !contains(c.desc.BranchOutputs, port) {
		return nil, fmt.Errorf("%q is not a branch output of %s", port, c.desc.Type)
	}
	g := c.ex.Graph
	after := []string{}
	given := c.trail.lot(items)
	inputs := map[string]map[string]lot{}
	var starts []string
	for _, ed := range g.Outgoing(c.node.ID) {
		if ed.SourcePort != port {
			after = append(after, ed.Target)
			continue
		}
		if inputs[ed.Target] == nil {
			inputs[ed.Target] = map[string]lot{}
			starts = append(starts, ed.Target)
		}
		inputs[ed.Target][ed.TargetPort] = inputs[ed.Target][ed.TargetPort].and(given)
	}
	if len(starts) == 0 {
		return items, nil // nothing connected: the batch passes through
	}
	exclude := c.eng.reachable(g, after, nil)
	exclude[c.node.ID] = true
	for _, s := range starts {
		if exclude[s] {
			return nil, fmt.Errorf("step %q is both inside the loop and after it; connect it to one of the two", g.Node(s).Name)
		}
	}
	place := c.nextCall()
	if r := c.kept.at(place); r != nil && r.Ended { // before the server restarted
		*c.branch = append(*c.branch, r.Branch...)
		liveOf(c.ctx).passed(r.Branch...)
		return c.gaveBack(items, r)
	}
	defer liveOf(c.ctx).aside(nil)()
	runs, gave, err := c.eng.runScope(c.inside(place), c.ex, starts, inputs, c.outputs, exclude)
	*c.branch = append(*c.branch, runs...)
	out, from := gave.items, within(given.from, gave.from)
	if out == nil {
		out = []domain.Item{}
	}
	c.kept.callEnded(c.ctx, place, out, from, runs, err)
	c.trail.handed(items, out, from)
	return out, err
}

// gaveBack is what a turn of a loop or a called workflow gave back for items,
// before the server restarted.
func (c *nodeContext) gaveBack(items []domain.Item, r *record) ([]domain.Item, error) {
	out, err := r.gave()
	c.trail.handed(items, out, r.From["main"])
	return out, err
}

// reachable is the set of steps reachable from starts, without crossing the
// branch outputs of loops or entering exclude.
func (e *Engine) reachable(g domain.Graph, starts []string, exclude map[string]bool) map[string]bool {
	reach := map[string]bool{}
	stack := append([]string{}, starts...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reach[id] || exclude[id] {
			continue
		}
		reach[id] = true
		for _, ed := range g.Outgoing(id) {
			if !e.isBranchEdge(g, ed) {
				stack = append(stack, ed.Target)
			}
		}
	}
	return reach
}

func (e *Engine) branchPorts(n *domain.Node) []string {
	if n == nil {
		return nil
	}
	if t, ok := e.reg.Get(n.Type); ok {
		return t.Descriptor().BranchOutputs
	}
	return nil
}

func (e *Engine) isBranchEdge(g domain.Graph, ed domain.Edge) bool {
	ports := e.branchPorts(g.Node(ed.Source))
	return len(ports) > 0 && contains(ports, ed.SourcePort)
}

// afterPorts are a step's outputs that continue the workflow (all but the
// branch outputs).
func (e *Engine) afterPorts(n domain.Node) []string {
	ports := e.outputsOf(n)
	branch := e.branchPorts(&n)
	if len(branch) == 0 {
		return ports
	}
	var out []string
	for _, p := range ports {
		if !contains(branch, p) {
			out = append(out, p)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// --- error workflow ---

// callErrorWorkflow starts the error workflow of a failed run's workflow:
// the workflow named in its settings, at its trigger.error step, with what
// failed. Only runs of published versions (triggers, not tests) call it,
// and a failing error workflow does not call another one.
func (e *Engine) callErrorWorkflow(ex *domain.Execution, runs []domain.NodeRun, runErr error) {
	if ex.VersionID == nil || ex.Mode == domain.ModeError || ex.WorkflowID == "" || ex.Check {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	wf, err := e.store.Workflow(ctx, ex.WorkspaceID, ex.WorkflowID)
	if err != nil || wf.ErrorWorkflowID == "" || wf.ErrorWorkflowID == wf.ID {
		return
	}
	target, err := e.store.Workflow(ctx, ex.WorkspaceID, wf.ErrorWorkflowID)
	if err != nil {
		e.log.Warn("error workflow not found", "workflow", wf.ID, "errorWorkflow", wf.ErrorWorkflowID)
		return
	}
	graph, version := target.Graph, (*string)(nil)
	if target.PublishedVersionID != nil {
		if v, err := e.store.Version(ctx, *target.PublishedVersionID); err == nil {
			graph, version = v.Graph, target.PublishedVersionID
		}
	}
	start := ""
	for _, n := range graph.Nodes {
		if n.Type == "trigger.error" && !n.Disabled {
			start = n.ID
			break
		}
	}
	if start == "" {
		e.log.Warn("error workflow has no \"When a workflow fails\" step", "errorWorkflow", target.ID)
		return
	}
	ex2 := &domain.Execution{WorkspaceID: ex.WorkspaceID, WorkflowID: target.ID, VersionID: version, Mode: domain.ModeError,
		Graph: graph, StartNode: start, CreatedBy: ex.CreatedBy, TriggerData: ErrorDetails(wf, ex, runs, runErr)}
	if err := e.Submit(ctx, ex2); err != nil {
		e.log.Error("error workflow failed to queue", "errorWorkflow", target.ID, "error", err)
	}
}

// ErrorDetails is what an error workflow receives about a failed run.
func ErrorDetails(wf domain.Workflow, ex *domain.Execution, runs []domain.NodeRun, runErr error) map[string]any {
	failed := map[string]any{}
	for _, r := range runs {
		if r.Status == domain.StatusError {
			failed = map[string]any{"id": r.NodeID, "name": r.NodeName, "error": r.Error}
			if n := ex.Graph.Node(r.NodeID); n != nil {
				failed["type"] = n.Type
			}
			break
		}
	}
	code := ""
	var stop *nodes.StopError
	if errors.As(runErr, &stop) {
		code = stop.Code
	}
	execution := map[string]any{"id": ex.ID, "mode": string(ex.Mode), "error": ex.Error, "failedAt": time.Now().UTC().Format(time.RFC3339)}
	if ex.StartedAt != nil {
		execution["startedAt"] = ex.StartedAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"workflow":   map[string]any{"id": wf.ID, "name": wf.Name},
		"execution":  execution,
		"failedNode": failed,
		"message":    ex.Error,
		"code":       code,
	}
}
