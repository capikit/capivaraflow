// Package engine executes workflows. Executions are persisted as "queued"
// before they run, consumed by a pool of worker goroutines, and each graph is
// scheduled by readiness: a node starts as soon as all of its inputs are
// ready, so independent branches run in parallel.
package engine

import (
	"capivaraflow/internal/userdata"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// Store is the persistence the engine needs.
type Store interface {
	CreateExecution(ctx context.Context, e *domain.Execution) error
	EnsureVolumes(ctx context.Context, workspaceID string, names []string) (map[string]string, error)
	MarkExecutionRunning(ctx context.Context, id string, at time.Time) error
	FinishExecution(ctx context.Context, id string, status domain.ExecStatus, errMsg string, at time.Time) error
	SaveNodeRuns(ctx context.Context, runs []domain.NodeRun) error
	Execution(ctx context.Context, workspaceID, id string) (domain.Execution, error)
	QueuedExecutionIDs(ctx context.Context) ([]string, error)
	FailInterruptedExecutions(ctx context.Context, except []string) (int64, error)
	// What lets a paused run go on after a restart (kept.go).
	PausedExecutionIDs(ctx context.Context) ([]string, error)
	PausedSteps(ctx context.Context, executionID string) ([]domain.PausedStep, error)
	SavePausedSteps(ctx context.Context, executionID string, put []domain.PausedStep, drop []string) error
	DropPausedSteps(ctx context.Context, executionID string) error
	DeleteNodeRuns(ctx context.Context, executionID string) error
	// LastOutputs is what steps gave the last time they worked (fromhere.go).
	LastOutputs(ctx context.Context, workflowID string, nodeIDs []string) (map[string]map[string][]domain.Item, error)
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error)
	Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error)
	Audit(ctx context.Context, ev domain.AuditEvent) error
	Version(ctx context.Context, id string) (domain.WorkflowVersion, error)
	SetExecutionStatus(ctx context.Context, id string, status domain.ExecStatus) error
}

// Options tune the engine.
type Options struct {
	Workers         int
	Timeout         time.Duration
	NodeParallelism int
	// Containers runs capivaraflow's own containers; nil means unavailable.
	Containers container.Engine
	// UserData holds the workspaces' tables; nil disables table steps.
	UserData *userdata.Store
	// Services is the orchestrator; nil when containers are unavailable.
	Services nodes.Services
	// Images builds images; set with SetImages once the infrastructure
	// manager exists.
	Images nodes.Images
	// Jobs runs jobs; nil when containers are unavailable.
	Jobs nodes.Jobs
	// Infra reads infrastructure resources; set with SetInfra.
	Infra nodes.Infra
	// Files applies YAML files; set with SetFiles.
	Files FileApplier
	// Runtimes are the container languages of the Code block, by id.
	Runtimes map[string]script.Runtime
	// CodeTimeout bounds one container Code run (default 5 minutes).
	CodeTimeout time.Duration
	EnvVars     map[string]any
	// Paused leaves the runs that waited their turn at the last stop where
	// they are; new ones run.
	Paused bool
}

// Engine runs executions.
type Engine struct {
	reg    *nodes.Registry
	js     *script.Engine
	store  Store
	bus    *eventbus.Bus
	vault  *crypto.Vault
	llm    nodes.LLM
	opts   Options
	log    *slog.Logger
	queue  chan string
	slots  *slots
	mu     sync.Mutex
	cancel map[string]context.CancelFunc
	wait   map[string][]chan struct{}
	live   map[string]*liveRun // the runs under way (live.go)
	// outputs is what the last steps of a run produced, of the runs whose
	// starter waits for it (RunFromApp).
	outputs map[string][]domain.Item
	flow    flowState
	wg      sync.WaitGroup
	// draining: start no more executions (see Drain); drainWait is how long
	// the server waits for running work and whether someone cut that short.
	draining  atomic.Bool
	drainWait drainWait
	// resolve finishes a connection's values before a step gets them (the
	// access token of one that signs in to an account).
	resolve func(ctx context.Context, c domain.Credential, data map[string]any) (map[string]any, error)
	// workers, when set, runs portable steps in the worker process.
	workers *Workers
	// publicURL says where people reach capivaraflow now
	// (https://flows.example.com), for the links of paused runs; nil gives
	// paths.
	publicURL func() string
}

// SetPublicURL sets what says where people reach capivaraflow.
func (e *Engine) SetPublicURL(f func() string) { e.publicURL = f }

// SetCredentialResolver sets what finishes a connection's values for a step.
func (e *Engine) SetCredentialResolver(f func(ctx context.Context, c domain.Credential, data map[string]any) (map[string]any, error)) {
	e.resolve = f
}

// SetImages gives workflows the image builder.
func (e *Engine) SetImages(im nodes.Images) { e.opts.Images = im }

// SetInfra gives steps the infrastructure manager.
func (e *Engine) SetInfra(in nodes.Infra) { e.opts.Infra = in }

// New creates an engine.
func New(reg *nodes.Registry, js *script.Engine, store Store, bus *eventbus.Bus, vault *crypto.Vault, llm nodes.LLM, opts Options, log *slog.Logger) *Engine {
	if opts.Workers <= 0 {
		opts.Workers = 8
	}
	if opts.NodeParallelism <= 0 {
		opts.NodeParallelism = 8
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Minute
	}
	return &Engine{reg: reg, js: js, store: store, bus: bus, vault: vault, llm: llm, opts: opts, log: log,
		queue: make(chan string, 4096), slots: newSlots(opts.Workers), cancel: map[string]context.CancelFunc{}, wait: map[string][]chan struct{}{}, live: map[string]*liveRun{}, outputs: map[string][]domain.Item{}}
}

// Registry exposes the node registry.
func (e *Engine) Registry() *nodes.Registry { return e.reg }

// Script exposes the expression engine.
func (e *Engine) Script() *script.Engine { return e.js }

// Start launches the dispatcher, re-queues executions that had not begun when
// the process stopped and goes on with the ones that waited for a date, a
// call or a person. Ctx ends them.
func (e *Engine) Start(ctx context.Context) {
	if err := e.openLinkKey(ctx); err != nil {
		e.log.Error("the links that answer paused runs will not work after a restart", "error", err)
	}
	paused, alive := e.pausedRuns(ctx)
	if n, err := e.store.FailInterruptedExecutions(ctx, alive); err == nil && n > 0 {
		e.log.Warn("marked interrupted executions as failed", "count", n)
	}
	if e.opts.Paused {
		paused = nil // they go on in the server this is a copy of, not twice
	}
	for _, p := range paused {
		e.mu.Lock()
		e.wait[p.ex.ID] = nil
		e.mu.Unlock()
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.goOn(ctx, p)
		}()
	}
	if len(paused) > 0 {
		e.log.Info("executions that were waiting go on", "count", len(paused))
	}
	if ids, err := e.store.QueuedExecutionIDs(ctx); err == nil && !e.opts.Paused {
		for _, id := range ids {
			e.enqueue(id)
		}
	}
	// One dispatcher starts executions, each in its own goroutine, while a
	// slot is free. A paused execution gives its slot back (see slots), so
	// waits and approvals never keep the others from running.
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for {
			// The slot is taken when there is a run for it: one held while
			// nothing waits to start would be missing for a paused run that
			// goes on (for good, with a single worker).
			var id string
			select {
			case <-ctx.Done():
				return
			case id = <-e.queue:
			}
			if !e.slots.acquire(ctx) {
				return // it stays queued in the database for the next start
			}
			if e.Draining() {
				e.slots.release() // so does this one
				continue
			}
			e.slots.begin(id)
			e.wg.Add(1)
			go func() {
				defer e.wg.Done()
				defer e.slots.end(id)
				e.execute(ctx, id)
			}()
		}
	}()
	e.log.Info("engine started", "workers", e.opts.Workers)
}

// Stop waits for the workers to finish their current executions.
func (e *Engine) Stop() { e.wg.Wait() }

func (e *Engine) enqueue(id string) {
	select {
	case e.queue <- id:
	default:
		// The buffer is full: the execution stays "queued" in the database
		// and is picked up on the next start. This is backpressure, not loss.
		e.log.Warn("execution queue full; execution stays queued", "id", id)
	}
}

// Submit persists an execution and queues it.
func (e *Engine) Submit(ctx context.Context, ex *domain.Execution) error {
	ex.Status = domain.StatusQueued
	if err := e.store.CreateExecution(ctx, ex); err != nil {
		return err
	}
	e.mu.Lock()
	if _, ok := e.wait[ex.ID]; !ok {
		e.wait[ex.ID] = nil
	}
	e.mu.Unlock()
	e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "execution.queued", map[string]any{"executionId": ex.ID, "mode": ex.Mode, "draft": ex.VersionID == nil})
	e.changed(ex, ex.Status)
	e.enqueue(ex.ID)
	return nil
}

// changed tells who follows the runs of the whole workspace that one of them
// was queued, began, waits or ended. It comes after the change is stored:
// who hears it reads the list again.
func (e *Engine) changed(ex *domain.Execution, status domain.ExecStatus) {
	e.bus.Publish(eventbus.WorkspaceTopic(ex.WorkspaceID), "execution.changed", map[string]any{"executionId": ex.ID, "workflowId": ex.WorkflowID, "status": status})
}

// Wait blocks until the execution finishes and returns it.
func (e *Engine) Wait(ctx context.Context, workspaceID, id string) (domain.Execution, error) {
	ch := make(chan struct{})
	e.mu.Lock()
	_, pending := e.wait[id]
	if pending {
		e.wait[id] = append(e.wait[id], ch)
	}
	e.mu.Unlock()
	if pending {
		select {
		case <-ch:
		case <-ctx.Done():
			return domain.Execution{}, ctx.Err()
		}
	}
	return e.store.Execution(ctx, workspaceID, id)
}

// Cancel stops a running execution.
func (e *Engine) Cancel(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.cancel[id]; ok {
		c()
		return true
	}
	return false
}

func (e *Engine) finished(id string) {
	e.mu.Lock()
	for _, ch := range e.wait[id] {
		close(ch)
	}
	delete(e.wait, id)
	delete(e.cancel, id)
	e.mu.Unlock()
}

func (e *Engine) execute(parent context.Context, id string) {
	defer e.finished(id)
	ex, err := e.store.Execution(parent, "", id)
	if err != nil || ex.Status != domain.StatusQueued {
		return
	}
	started := time.Now()
	ex.StartedAt = &started
	_ = e.store.MarkExecutionRunning(parent, id, started)
	e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "execution.started", map[string]any{"executionId": id, "mode": ex.Mode, "draft": ex.VersionID == nil})
	e.changed(&ex, domain.StatusRunning)
	e.run(parent, ex, e.keeperFor(&ex))
}

// run runs an execution to its end, or until the server stops: one that kept
// what it did (kept.go) is left as it is then, to go on later.
func (e *Engine) run(parent context.Context, ex domain.Execution, kept *keeper) {
	id, started := ex.ID, time.Now()
	if ex.StartedAt != nil {
		started = *ex.StartedAt
	}
	// The time limit is a budget that stops counting while a step waits
	// (for a date, a call or a person), so a run may pause for days.
	ctx, cancelCause := context.WithCancelCause(context.Background())
	cancel := func() { cancelCause(context.Canceled) }
	defer cancel()
	b := newBudget(e.opts.Timeout, cancelCause)
	defer b.stop()
	ctx = context.WithValue(ctx, budgetKey{}, b)
	ctx = inScope(ctx, scope{kept: kept})
	ctx, forget := e.track(ctx, id)
	defer forget()
	e.mu.Lock()
	e.cancel[id] = cancel
	e.mu.Unlock()
	go func() {
		select {
		case <-parent.Done():
			cancelCause(errStopping)
		case <-ctx.Done():
		}
	}()

	runs, out, _, runErr := e.runGraph(ctx, &ex)
	if runErr != nil && kept.leaving(ctx) {
		return
	}
	if kept != nil {
		e.abandon(ctx, kept, "")
	}
	e.mu.Lock()
	if _, asked := e.outputs[id]; asked {
		e.outputs[id] = out
	}
	e.mu.Unlock()

	status := domain.StatusSuccess
	msg := ""
	if runErr != nil {
		status, msg = domain.StatusError, runErr.Error()
		if errors.Is(context.Cause(ctx), errTimedOut) {
			msg = "execution timed out"
		} else if errors.Is(ctx.Err(), context.Canceled) {
			status, msg = domain.StatusCanceled, "canceled"
		}
	}
	e.dropResponder(id)
	e.dropDecisions(id)
	saveCtx, cancelSave := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelSave()
	if err := e.store.SaveNodeRuns(saveCtx, runs); err != nil {
		e.log.Error("save node runs", "execution", id, "error", err)
	}
	if err := e.store.FinishExecution(saveCtx, id, status, msg, time.Now()); err != nil {
		e.log.Error("finish execution", "execution", id, "error", err)
	}
	kept.forget()
	e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "execution.finished", map[string]any{"executionId": id, "status": status, "error": msg,
		"durationMs": time.Since(started).Milliseconds()})
	e.changed(&ex, status)
	e.log.Info("execution finished", "id", id, "workflow", ex.WorkflowID, "status", status, "duration", time.Since(started).Round(time.Millisecond))
	if status == domain.StatusError {
		ex.Status, ex.Error = status, msg
		ex.StartedAt = &started
		e.callErrorWorkflow(&ex, runs, runErr)
	}
}

// nodeResult is sent from a node goroutine back to the scheduler.
type nodeResult struct {
	nodeID string
	out    map[string]lot
	run    domain.NodeRun
	branch []domain.NodeRun // runs of a loop's body, run inside the step
	err    error
}

// runGraph runs an execution's graph from its start steps. It also returns
// the main output of the steps that ran last (those with no outgoing
// connection), which is what a called workflow gives back, and which of the
// items it began with each of those came from.
func (e *Engine) runGraph(ctx context.Context, ex *domain.Execution) (runs []domain.NodeRun, out []domain.Item, from [][]int, err error) {
	g := ex.Graph
	if err := g.Validate(); err != nil {
		return nil, nil, nil, err
	}
	starts := e.startNodes(ex)
	if len(starts) == 0 {
		return nil, nil, nil, errors.New("the workflow has no nodes to run")
	}
	trigger := []domain.Item{{}}
	if ex.TriggerData != nil {
		trigger = []domain.Item{ex.TriggerData}
	}
	if ex.Input != nil {
		trigger = ex.Input
	}
	place := scopeOf(ctx)
	place.follow = place.follow || follows(g)
	begin := beginning(trigger, place.follow)
	last, before, err := e.lastTime(ctx, ex)
	if err != nil {
		return nil, nil, nil, err
	}
	inputs := map[string]map[string]lot{}
	for _, s := range starts {
		if inputs[s] = last; len(last) == 0 {
			inputs[s] = map[string]lot{"main": begin}
		}
	}
	runs, gave, err := e.runScope(inScope(ctx, place), ex, starts, inputs, before, nil)
	return runs, gave.items, within(begin.from, gave.from), err
}

// runScope schedules nodes by readiness, from starts (which run even with no
// items) to every step reachable from them, except steps in exclude and the
// bodies of loops (steps after a branch output, which the loop step runs
// itself through Flow.RunBranch). seed gives $node the outputs of steps that
// ran outside the scope. Only this goroutine mutates the scheduling state;
// node goroutines report back on a channel.
func (e *Engine) runScope(ctx context.Context, ex *domain.Execution, starts []string, inputs map[string]map[string]lot,
	seed map[string][]domain.Item, exclude map[string]bool) ([]domain.NodeRun, lot, error) {
	g := ex.Graph
	place := scopeOf(ctx)
	reach := e.reachable(g, starts, exclude)
	pending := map[string]int{}
	arrived := map[string][]arrival{}
	for _, ed := range g.Edges {
		if reach[ed.Source] && reach[ed.Target] && !e.isBranchEdge(g, ed) {
			pending[ed.Target]++
		}
	}
	outputs := map[string][]domain.Item{} // node name -> main output, for $node
	for k, v := range seed {
		outputs[k] = v
	}
	var outMu sync.RWMutex
	var runs []domain.NodeRun
	var leaf lot
	isStart := map[string]bool{}
	for _, s := range starts {
		isStart[s] = true
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan nodeResult)
	sem := make(chan struct{}, e.opts.NodeParallelism)
	running := 0
	var firstErr error
	var ready []string
	for _, s := range starts {
		if pending[s] == 0 { // else it begins once the steps before it end, like any other
			ready = append(ready, s)
		}
	}

	launch := func(id string) {
		node := g.Node(id)
		path := place.step(id)
		in, order := gather(inputs[id], arrived[id], place.kept.at(path))
		total := 0
		for _, l := range in {
			total += len(l.items)
		}
		if !isStart[id] && total == 0 {
			now := time.Now().UTC()
			skipped := domain.NodeRun{ExecutionID: ex.ID, NodeID: id, NodeName: node.Name, Status: domain.StatusSkipped,
				StartedAt: now, FinishedAt: &now, Input: []domain.Item{}, Output: map[string][]domain.Item{}}
			runs = append(runs, skipped)
			liveOf(ctx).passed(skipped)
			e.bus.Publish(eventbus.WorkflowTopic(ex.WorkflowID), "node.finished", map[string]any{
				"executionId": ex.ID, "nodeId": id, "status": domain.StatusSkipped})
			// Propagate an empty result so downstream nodes are not blocked.
			go func() {
				results <- nodeResult{nodeID: id, run: domain.NodeRun{Status: domain.StatusSkipped}}
			}()
			running++
			return
		}
		running++
		outMu.RLock()
		snapshot := make(map[string][]domain.Item, len(outputs))
		for k, v := range outputs {
			snapshot[k] = v
		}
		outMu.RUnlock()
		go func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if place.kept.at(path) == nil && e.holds(runCtx, place) {
				results <- nodeResult{nodeID: id, err: runCtx.Err()}
				return
			}
			results <- e.runNode(runCtx, ex, *node, in, order, snapshot)
		}()
	}

	for {
		for len(ready) > 0 && firstErr == nil {
			id := ready[0]
			ready = ready[1:]
			launch(id)
		}
		if running == 0 {
			break
		}
		res := <-results
		running--
		runs = append(runs, res.branch...)
		if res.run.NodeID != "" {
			runs = append(runs, res.run)
		}
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
				cancel()
			}
			continue
		}
		node := g.Node(res.nodeID)
		var main lot
		if node != nil {
			main = firstPort(res.out, e.afterPorts(*node))
		}
		outMu.Lock()
		if node != nil {
			outputs[node.Name] = main.items
		}
		outMu.Unlock()
		last := true
		for _, ed := range g.Outgoing(res.nodeID) {
			if !reach[ed.Target] || e.isBranchEdge(g, ed) {
				continue
			}
			last = false
			arrived[ed.Target] = append(arrived[ed.Target], arrival{ed, res.out[ed.SourcePort]})
			pending[ed.Target]--
			if pending[ed.Target] == 0 {
				ready = append(ready, ed.Target)
			}
		}
		if last && node != nil {
			leaf = leaf.and(main)
		}
	}
	return runs, leaf, firstErr
}

func firstPort(out map[string]lot, ports []string) lot {
	if l, ok := out["main"]; ok || len(ports) == 0 {
		return l
	}
	return out[ports[0]]
}

func (e *Engine) outputsOf(n domain.Node) []string {
	if t, ok := e.reg.Get(n.Type); ok {
		return nodes.OutputsFor(t.Descriptor(), n)
	}
	return []string{"main"}
}

// StartOf is the first step a run would begin with (nil when it has none).
func (e *Engine) StartOf(ex *domain.Execution) *domain.Node {
	if starts := e.startNodes(ex); len(starts) > 0 {
		return ex.Graph.Node(starts[0])
	}
	return nil
}

// startNodes picks where an execution begins.
func (e *Engine) startNodes(ex *domain.Execution) []string {
	g := ex.Graph
	if ex.StartNode != "" {
		if n := g.Node(ex.StartNode); n != nil {
			return []string{n.ID}
		}
	}
	var triggers []string
	for _, n := range g.Nodes {
		if n.Disabled || len(g.Incoming(n.ID)) > 0 {
			continue
		}
		if t, ok := e.reg.Get(n.Type); ok && t.Descriptor().Kind == nodes.KindTrigger {
			if n.Type == "trigger.called" && ex.Mode == domain.ModeSubflow {
				return []string{n.ID}
			}
			if n.Type == "trigger.manual" && ex.Mode != domain.ModeSubflow {
				return []string{n.ID}
			}
			triggers = append(triggers, n.ID)
		}
	}
	if len(triggers) > 0 {
		return triggers[:1]
	}
	var roots []string
	for _, n := range g.Nodes {
		if len(g.Incoming(n.ID)) == 0 && !n.Disabled {
			roots = append(roots, n.ID)
		}
	}
	return roots
}

const maxStoredItems = 200

func capItems(items []domain.Item) []domain.Item {
	if len(items) > maxStoredItems {
		return items[:maxStoredItems]
	}
	if items == nil {
		return []domain.Item{}
	}
	return items
}

func (e *Engine) runNode(ctx context.Context, ex *domain.Execution, node domain.Node, got map[string]lot, order []string, outputs map[string][]domain.Item) nodeResult {
	place := scopeOf(ctx)
	path := place.step(node.ID)
	before := place.kept.at(path)
	var trail *trail
	if place.follow {
		trail = newTrail(got)
	}
	if before != nil && before.Ended { // it ran before the server restarted
		run := before.run()
		liveOf(ctx).passed(append(append([]domain.NodeRun{}, before.Branch...), run)...)
		return nodeResult{nodeID: node.ID, out: trail.lots(node.Name, before.Out, before.From), run: run, branch: before.Branch}
	}
	in := itemsIn(got)
	topic := eventbus.WorkflowTopic(ex.WorkflowID)
	start := time.Now().UTC()
	if before != nil && before.Run != nil {
		start = before.Run.StartedAt
	}
	e.bus.Publish(topic, "node.started", map[string]any{"executionId": ex.ID, "nodeId": node.ID})
	run := domain.NodeRun{ExecutionID: ex.ID, NodeID: node.ID, NodeName: node.Name, StartedAt: start, Input: capItems(in["main"])}
	if len(run.Input) == 0 {
		for _, port := range sortedPorts(in) {
			run.Input = append(run.Input, capItems(in[port])...)
		}
	}

	logs := &logBuffer{}
	var branch []domain.NodeRun
	run.Check = e.checkPart(ex, node)
	ended := liveOf(ctx).begin(run)
	if place.kept != nil && !e.repeats(node) {
		place.kept.stepStarted(path, run, order)
	}
	out, err := e.callNode(&nodeContext{ctx: ctx, eng: e, ex: ex, node: node, in: in, outputs: outputs, logs: logs, branch: &branch,
		kept: place.kept, path: path, trail: trail}, before != nil)
	from := trail.sources(out)
	end := time.Now().UTC()
	run.Logs = logs.lines()
	run.FinishedAt = &end
	run.DurationMs = end.Sub(start).Milliseconds()
	counts := map[string]int{}
	if err != nil {
		run.Status, run.Error = domain.StatusError, err.Error()
	} else {
		run.Status = domain.StatusSuccess
		run.Output = map[string][]domain.Item{}
		for port, items := range out {
			run.Output[port] = capItems(items)
			counts[port] = len(items)
		}
	}
	ended(run)
	if err != nil && place.kept.leaving(ctx) {
		return nodeResult{nodeID: node.ID, err: err} // it goes on when the server is back
	}
	if err == nil {
		place.kept.stepEnded(path, run, out, from, branch)
	}
	e.bus.Publish(topic, "node.finished", map[string]any{"executionId": ex.ID, "nodeId": node.ID, "status": run.Status,
		"error": run.Error, "durationMs": run.DurationMs, "items": counts})
	if err != nil {
		return nodeResult{nodeID: node.ID, run: run, branch: branch, err: fmt.Errorf("step %q: %w", node.Name, err)}
	}
	return nodeResult{nodeID: node.ID, out: trail.lots(node.Name, out, from), run: run, branch: branch}
}

// callNode does what a step does. cut says that the server stopped while the
// step was running.
func (e *Engine) callNode(nc *nodeContext, cut bool) (nodes.Result, error) {
	ctx, ex, node, in := nc.ctx, nc.ex, nc.node, nc.in
	typ, ok := e.reg.Get(node.Type)
	if !ok {
		return nil, e.reg.UnknownType(node.Type)
	}
	desc := typ.Descriptor()
	nc.desc = desc
	ports := nodes.OutputsFor(desc, node)
	// Pinned data is sample data for building and testing: it stands in for
	// the step in runs of the draft only. A published version runs for real,
	// or a pin left from a test would answer every run with the sample. So
	// does a trigger that something really reached: a request to the test
	// address, or data given with the run, is answered for what it brought.
	reached := desc.Kind == nodes.KindTrigger && (len(ex.TriggerData) > 0 || ex.Input != nil)
	if len(node.PinnedData) > 0 && ex.VersionID == nil && !reached {
		return nodes.Result{firstOr(ports, "main"): node.PinnedData}, nil
	}
	if node.Disabled {
		return nodes.Result{firstOr(ports, "main"): in["main"]}, nil
	}
	if e.checkPart(ex, node) == domain.CheckSkipped {
		// It changes things and cannot say what: its input goes on, so the
		// steps after it are still checked.
		nc.logs.add("check run: this step was not run")
		return nodes.Result{firstOr(ports, "main"): in["main"]}, nil
	}
	attempts := node.RetryOnFail + 1
	if attempts > 5 {
		attempts = 5
	}
	var out nodes.Result
	var err error
	if cut && !desc.Resumes && !e.repeats(node) {
		e.abandon(ctx, nc.kept, nc.path)
		attempts, err = 0, errCut
	}
	lost := false
	for a := 0; a < attempts; a++ {
		if a > 0 {
			select {
			case <-time.After(time.Duration(a) * time.Second):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		ran := false
		if e.workers != nil && Portable(node) {
			// A step whose worker process went away under it (maybe because
			// of it) is never tried again in the server: it waits for the
			// worker to be back, or fails.
			if lost && !e.workers.back(ctx, workerBackWait) {
				err = errWorkerGone
				break
			}
			e.workers.starting(ctx)
			out, ran, err = e.workers.run(nc)
			if lost && !ran {
				ran, err = true, errWorkerGone
			}
			lost = lost || errors.Is(err, errWorkerGone)
		}
		if !ran {
			out, err = safeExecute(typ, nc)
		}
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil && node.ContinueOnFail && ctx.Err() == nil {
		// A stopped or timed-out run is not a step that failed: it ends here.
		items := []domain.Item{}
		for _, it := range in["main"] {
			m := domain.Item{}
			for k, v := range it {
				m[k] = v
			}
			m["error"] = err.Error()
			nc.From(m, it)
			items = append(items, m)
		}
		if len(items) == 0 {
			items = []domain.Item{{"error": err.Error()}}
		}
		return nodes.Result{firstOr(ports, "main"): items}, nil
	}
	if out == nil {
		out = nodes.Result{}
	}
	return out, err
}

// repeats reports whether a step may simply run again when the server stopped
// in the middle of it: it changes nothing.
func (e *Engine) repeats(node domain.Node) bool {
	typ, ok := e.reg.Get(node.Type)
	return ok && !typ.Descriptor().Resumes && nodes.RiskFor(typ.Descriptor(), node).Level() == 0
}

// checkPart tells how a step takes part in a check run: steps that only
// read run as usual (""), steps that change things say what they would do
// when they honour check mode ("planned") and are skipped otherwise.
func (e *Engine) checkPart(ex *domain.Execution, node domain.Node) string {
	if !ex.Check || node.Disabled || len(node.PinnedData) > 0 {
		return ""
	}
	typ, ok := e.reg.Get(node.Type)
	if !ok {
		return ""
	}
	desc := typ.Descriptor()
	switch {
	case nodes.RiskFor(desc, node).Level() == 0 && !desc.Check:
		return ""
	case desc.Check:
		return domain.CheckPlanned
	}
	return domain.CheckSkipped
}

func safeExecute(n nodes.Node, c nodes.Context) (out nodes.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the step crashed: %v", r)
		}
	}()
	return n.Execute(c)
}

func firstOr(ports []string, def string) string {
	if len(ports) > 0 {
		return ports[0]
	}
	return def
}
