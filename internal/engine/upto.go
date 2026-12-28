package engine

import (
	"slices"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// UpTo is the part of a workflow that a test of one step needs: the steps
// that lead to it, whole loops among them, and the step itself. Nothing that
// comes after it is there to run.
func (e *Engine) UpTo(g domain.Graph, id string) domain.Graph {
	n := g.Node(id)
	if n == nil {
		return domain.Graph{}
	}
	keep := g.Before(n.ID)
	for _, before := range g.Nodes {
		t, ok := e.reg.Get(before.Type)
		if !ok || !keep[before.ID] {
			continue
		}
		// A loop before the step gives what its own steps return: they are
		// needed too, unless the step is one of them.
		if inside := reached(g, before.ID, t.Descriptor()); !inside[n.ID] {
			for x := range inside {
				keep[x] = true
			}
		}
	}
	keep[n.ID] = true
	out := g.Clone()
	out.Nodes = slices.DeleteFunc(out.Nodes, func(x domain.Node) bool { return !keep[x.ID] })
	out.Edges = slices.DeleteFunc(out.Edges, func(e domain.Edge) bool {
		return !keep[e.Source] || !keep[e.Target] || e.Source == n.ID
	})
	return out
}

// reached are the steps that run inside a step: those its branch ports (the
// batch of a loop) lead to.
func reached(g domain.Graph, id string, d nodes.Descriptor) map[string]bool {
	seen := map[string]bool{}
	var todo []string
	for _, e := range g.Outgoing(id) {
		if slices.Contains(d.BranchOutputs, e.SourcePort) {
			todo = append(todo, e.Target)
		}
	}
	for len(todo) > 0 {
		cur := todo[0]
		todo = todo[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, e := range g.Outgoing(cur) {
			todo = append(todo, e.Target)
		}
	}
	return seen
}
