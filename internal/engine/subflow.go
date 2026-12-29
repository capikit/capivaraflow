package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
)

// MaxCallDepth limits how deep workflows may call each other, so a workflow
// that calls itself cannot run forever.
const MaxCallDepth = 8

type depthKey struct{}

func callDepth(ctx context.Context) int {
	d, _ := ctx.Value(depthKey{}).(int)
	return d
}

// callWorkflow runs another workflow of the same workspace inline, as a child
// execution recorded under the callee, and returns the items its last steps
// produced and which of the given items each came from. Production runs use the callee's published version; a draft run
// (testing in the editor) may call a callee that has not been published yet.
func (e *Engine) callWorkflow(ctx context.Context, parent *domain.Execution, workflowID string, items []domain.Item) ([]domain.Item, [][]int, error) {
	depth := callDepth(ctx) + 1
	if depth > MaxCallDepth {
		return nil, nil, fmt.Errorf("workflows called each other more than %d levels deep", MaxCallDepth)
	}
	if workflowID == "" {
		return nil, nil, errors.New("choose the workflow to call")
	}
	wf, err := e.store.Workflow(ctx, parent.WorkspaceID, workflowID)
	if err != nil {
		return nil, nil, fmt.Errorf("workflow %q not found in this workspace", workflowID)
	}
	if items == nil {
		items = []domain.Item{}
	}
	place := scopeOf(ctx)
	var child *domain.Execution
	started := time.Now()
	topic := eventbus.WorkflowTopic(wf.ID)
	if r := place.kept.at(place.path); r != nil && r.Child != "" {
		// The server restarted in the middle of the call.
		ex, err := e.store.Execution(ctx, parent.WorkspaceID, r.Child)
		if err != nil {
			return nil, nil, fmt.Errorf("the run of workflow %q that was under way: %w", wf.Name, err)
		}
		e.again(ctx, &ex)
		child = &ex
		child.Input = items
		if ex.StartedAt != nil {
			started = *ex.StartedAt
		}
	} else {
		if child, err = e.childOf(ctx, parent, wf); err != nil {
			return nil, nil, err
		}
		child.Input = items
		if err := e.store.CreateExecution(ctx, child); err != nil {
			return nil, nil, err
		}
		place.kept.put(place.path, &record{Child: child.ID})
		_ = e.store.MarkExecutionRunning(ctx, child.ID, started)
		e.bus.Publish(topic, "execution.started", map[string]any{"executionId": child.ID, "mode": child.Mode})
		e.changed(child, domain.StatusRunning)
	}

	back := liveOf(ctx).aside(nil)
	childCtx, forget := e.track(context.WithValue(calledBy(ctx, parent), depthKey{}, depth), child.ID)
	runs, out, from, runErr := e.runGraph(childCtx, child)
	forget()
	back()
	if runErr != nil && place.kept.leaving(ctx) {
		return nil, nil, runErr // it goes on when the server is back
	}

	status, msg := domain.StatusSuccess, ""
	if runErr != nil {
		status, msg = domain.StatusError, runErr.Error()
		if errors.Is(ctx.Err(), context.Canceled) && !errors.Is(context.Cause(ctx), errTimedOut) {
			status, msg = domain.StatusCanceled, "canceled"
		}
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := e.store.SaveNodeRuns(saveCtx, runs); err != nil {
		e.log.Error("save node runs", "execution", child.ID, "error", err)
	}
	if err := e.store.FinishExecution(saveCtx, child.ID, status, msg, time.Now()); err != nil {
		e.log.Error("finish execution", "execution", child.ID, "error", err)
	}
	e.bus.Publish(topic, "execution.finished", map[string]any{"executionId": child.ID, "status": status, "error": msg,
		"durationMs": time.Since(started).Milliseconds()})
	e.changed(child, status)
	if runErr != nil {
		return nil, nil, fmt.Errorf("workflow %q failed: %w", wf.Name, runErr)
	}
	if out == nil {
		out = []domain.Item{}
	}
	return out, from, nil
}

// childOf is the run of a workflow another one calls.
func (e *Engine) childOf(ctx context.Context, parent *domain.Execution, wf domain.Workflow) (*domain.Execution, error) {
	child := &domain.Execution{WorkspaceID: parent.WorkspaceID, WorkflowID: wf.ID, Mode: domain.ModeSubflow,
		CreatedBy: parent.CreatedBy, Status: domain.StatusRunning, Check: parent.Check,
		TriggerData: map[string]any{"calledBy": parent.WorkflowID, "parentExecutionId": parent.ID}}
	switch {
	case wf.PublishedVersionID != nil:
		v, err := e.store.Version(ctx, *wf.PublishedVersionID)
		if err != nil {
			return nil, fmt.Errorf("load published version of %q: %w", wf.Name, err)
		}
		child.VersionID, child.Graph = wf.PublishedVersionID, v.Graph
	case parent.VersionID == nil:
		child.Graph = wf.Graph
	default:
		return nil, fmt.Errorf("workflow %q is not published yet", wf.Name)
	}
	return child, nil
}

// AppRun is a run an app started, as whoever waits for its answer sees it.
type AppRun struct {
	ExecutionID string
	// Ended is false when the run goes on without whoever started it: it
	// waits for somebody else, for a date, or takes longer than they do.
	Ended  bool
	Output []domain.Item // what its last steps produced
}

// RunFromApp runs a published workflow of the workspace on behalf of an app
// block (a form being sent, a button being pressed), from its trigger.called
// step. It is a run like any other: once started it goes on to its end, and
// ctx only says how long somebody waits for the answer.
func (e *Engine) RunFromApp(ctx context.Context, workspaceID, workflowID, userID string, item domain.Item) (AppRun, error) {
	start := context.WithoutCancel(ctx)
	wf, err := e.store.Workflow(start, workspaceID, workflowID)
	if err != nil {
		return AppRun{}, fmt.Errorf("workflow %q not found in this workspace", workflowID)
	}
	if wf.PublishedVersionID == nil {
		return AppRun{}, fmt.Errorf("workflow %q is not published yet", wf.Name)
	}
	v, err := e.store.Version(start, *wf.PublishedVersionID)
	if err != nil {
		return AppRun{}, fmt.Errorf("load published version of %q: %w", wf.Name, err)
	}
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: workspaceID, WorkflowID: wf.ID, VersionID: wf.PublishedVersionID,
		Mode: domain.ModeSubflow, Graph: v.Graph, CreatedBy: userID, TriggerData: item}
	e.mu.Lock()
	e.outputs[ex.ID] = nil
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.outputs, ex.ID)
		e.mu.Unlock()
	}()
	if err := e.Submit(start, ex); err != nil {
		return AppRun{}, err
	}
	run := AppRun{ExecutionID: ex.ID}
	soon := time.Duration(0)
	if until, ok := ctx.Deadline(); ok {
		soon = time.Until(until)
	}
	res, waits, err := e.WaitOrPause(ctx, workspaceID, ex.ID, soon)
	if err != nil || len(waits) > 0 {
		return run, nil // the answer comes too late for them, the work does not
	}
	if res.Status != domain.StatusSuccess {
		return run, fmt.Errorf("workflow %q failed: %s", wf.Name, res.Error)
	}
	e.mu.Lock()
	run.Ended, run.Output = true, e.outputs[ex.ID]
	e.mu.Unlock()
	return run, nil
}
