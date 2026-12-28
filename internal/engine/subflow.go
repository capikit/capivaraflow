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
// produced. Production runs use the callee's published version; a draft run
// (testing in the editor) may call a callee that has not been published yet.
func (e *Engine) callWorkflow(ctx context.Context, parent *domain.Execution, workflowID string, items []domain.Item) ([]domain.Item, error) {
	depth := callDepth(ctx) + 1
	if depth > MaxCallDepth {
		return nil, fmt.Errorf("workflows called each other more than %d levels deep", MaxCallDepth)
	}
	if workflowID == "" {
		return nil, errors.New("choose the workflow to call")
	}
	wf, err := e.store.Workflow(ctx, parent.WorkspaceID, workflowID)
	if err != nil {
		return nil, fmt.Errorf("workflow %q not found in this workspace", workflowID)
	}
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
	if items == nil {
		items = []domain.Item{}
	}
	child.Input = items

	if err := e.store.CreateExecution(ctx, child); err != nil {
		return nil, err
	}
	started := time.Now()
	_ = e.store.MarkExecutionRunning(ctx, child.ID, started)
	topic := eventbus.WorkflowTopic(wf.ID)
	e.bus.Publish(topic, "execution.started", map[string]any{"executionId": child.ID, "mode": child.Mode})

	back := liveOf(ctx).aside(nil)
	childCtx, forget := e.track(context.WithValue(calledBy(ctx, parent), depthKey{}, depth), child.ID)
	runs, out, runErr := e.runGraph(childCtx, child)
	forget()
	back()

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
	if runErr != nil {
		return nil, fmt.Errorf("workflow %q failed: %w", wf.Name, runErr)
	}
	if out == nil {
		out = []domain.Item{}
	}
	return out, nil
}

// appVersion marks a call made by an app: like a production run, it only
// runs the callee's published version.
var appVersion = "app"

// CallFromApp runs a published workflow of the workspace on behalf of an app
// block (a form being sent, a button being pressed) and returns the items
// its last steps produced. The workflow starts at its trigger.called step.
func (e *Engine) CallFromApp(ctx context.Context, workspaceID, workflowID, userID string, items []domain.Item) ([]domain.Item, error) {
	parent := &domain.Execution{WorkspaceID: workspaceID, CreatedBy: userID, VersionID: &appVersion}
	return e.callWorkflow(ctx, parent, workflowID, items)
}
