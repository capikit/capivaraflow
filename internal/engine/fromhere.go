package engine

import (
	"context"

	"capivaraflow/internal/domain"
)

// lastTime is what a run that starts in the middle of a workflow goes on from:
// what the steps before its first one gave the last time they worked, or their
// sample data. in are the items the first step gets, by input (none when those
// steps never ran, or the run was given what to start with); gave is what
// expressions read by the name of a step.
func (e *Engine) lastTime(ctx context.Context, ex *domain.Execution) (in map[string]lot, gave map[string][]domain.Item, err error) {
	g := ex.Graph
	if ex.StartNode == "" || ex.Input != nil || len(g.Incoming(ex.StartNode)) == 0 {
		return nil, nil, nil
	}
	var ask []string
	sample := map[string]map[string][]domain.Item{}
	for id := range g.Before(ex.StartNode) {
		if n := g.Node(id); len(n.PinnedData) > 0 && ex.VersionID == nil {
			sample[id] = map[string][]domain.Item{firstOr(e.outputsOf(*n), "main"): n.PinnedData}
		} else {
			ask = append(ask, id)
		}
	}
	last, err := e.store.LastOutputs(ctx, ex.WorkflowID, ask)
	if err != nil {
		return nil, nil, err
	}
	for id, out := range sample {
		last[id] = out
	}
	in, gave = map[string]lot{}, map[string][]domain.Item{}
	for _, ed := range g.Incoming(ex.StartNode) {
		if ex.TriggerData != nil {
			break
		}
		if items := last[ed.Source][ed.SourcePort]; len(items) > 0 {
			in[ed.TargetPort] = in[ed.TargetPort].and(lot{items: items})
		}
	}
	for id, out := range last {
		n := g.Node(id)
		gave[n.Name] = out[firstOr(e.outputsOf(*n), "main")]
	}
	return in, gave, nil
}
