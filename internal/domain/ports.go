package domain

import (
	"fmt"
	"slices"
	"strings"
)

// Ports tells the inputs and the outputs of a step. known is false for a
// type this server does not have now (a module that was taken out): nothing
// can be said about its connections.
type Ports func(n Node) (inputs, outputs []string, known bool)

// LooseEdge is a connection no run follows: it leaves from an output its step
// does not have, or arrives at an input its step does not have. The canvas
// has nowhere to draw it, so it looks as if it were not there.
type LooseEdge struct {
	Edge
	Why string
}

// Loose lists the connections of a graph that no run follows.
func (g *Graph) Loose(ports Ports) []LooseEdge {
	var out []LooseEdge
	for _, e := range g.Edges {
		src, dst := g.Node(e.Source), g.Node(e.Target)
		if src == nil || dst == nil {
			continue
		}
		_, outs, known := ports(*src)
		if known && !contains(outs, e.SourcePort) {
			out = append(out, LooseEdge{Edge: e, Why: fmt.Sprintf("%q has no output %q", src.Name, e.SourcePort)})
			continue
		}
		// A trigger has no input, but a run that gets to it goes through it.
		ins, _, known := ports(*dst)
		if known && len(ins) > 0 && !contains(ins, e.TargetPort) {
			out = append(out, LooseEdge{Edge: e, Why: fmt.Sprintf("%q has no input %q", dst.Name, e.TargetPort)})
		}
	}
	return out
}

// link is a connection a patch asked for: the op, the edge it made or found,
// and which of its ends the op did not name.
type link struct {
	op             int
	edge           string
	anyOut, anyInp bool
}

// settle checks the connections a patch asked for against the ports the
// steps have, and chooses the ends that were not named: the main output or
// the only one, and the first input nothing arrives at yet. It runs once the
// whole patch is applied, because the same patch may give a step its outputs
// (the rules of a Switch). Connections the patch did not ask for are left as
// they are.
func (g *Graph) settle(links []link, ports Ports) error {
	for _, l := range links {
		i := slices.IndexFunc(g.Edges, func(e Edge) bool { return e.ID == l.edge })
		if i < 0 {
			continue // taken out again by a later op
		}
		e := g.Edges[i]
		src, dst := g.Node(e.Source), g.Node(e.Target)
		if _, outs, known := ports(*src); known && !contains(outs, e.SourcePort) {
			if !l.anyOut || len(outs) != 1 {
				return fmt.Errorf("op %d (connect): %w", l.op, noOutput(src, e.SourcePort, outs, l.anyOut))
			}
			e.SourcePort = outs[0]
		}
		if ins, _, known := ports(*dst); known && !contains(ins, e.TargetPort) {
			if !l.anyInp || len(ins) == 0 {
				return fmt.Errorf("op %d (connect): %w", l.op, noInput(dst, e.TargetPort, ins))
			}
			e.TargetPort = g.freeInput(e, ins)
		}
		if edgeID(e) == edgeID(g.Edges[i]) {
			continue
		}
		e.ID = edgeID(e)
		if slices.ContainsFunc(g.Edges, func(x Edge) bool { return edgeID(x) == e.ID }) {
			g.Edges = slices.Delete(g.Edges, i, i+1) // that connection was already there
		} else {
			g.Edges[i] = e
		}
	}
	return nil
}

// freeInput chooses where a connection arrives: the first input with nothing
// yet (or the first one), unless what it brings already arrives at the step.
func (g *Graph) freeInput(e Edge, ins []string) string {
	taken := map[string]bool{}
	for _, x := range g.Edges {
		if x.ID == e.ID || x.Target != e.Target || !contains(ins, x.TargetPort) {
			continue
		}
		if x.Source == e.Source && x.SourcePort == e.SourcePort {
			return x.TargetPort
		}
		taken[x.TargetPort] = true
	}
	for _, in := range ins {
		if !taken[in] {
			return in
		}
	}
	return ins[0]
}

// edgeID names a connection by its ends.
func edgeID(e Edge) string {
	return e.Source + ":" + e.SourcePort + "->" + e.Target + ":" + e.TargetPort
}

func noOutput(n *Node, port string, outs []string, left bool) error {
	switch {
	case len(outs) == 0:
		return Invalid("sourcePort", fmt.Sprintf("%q has no output: nothing runs after it", n.Name))
	case left:
		return Invalid("sourcePort", fmt.Sprintf("%q has several outputs: say which one (%s)", n.Name, strings.Join(outs, ", ")))
	case len(outs) == 1:
		return Invalid("sourcePort", fmt.Sprintf("%q has no output %q, only %q. To do something else when the step fails, "+
			"set continueOnFail on it and put a Condition (core.if) on {{ $json.error }} right after it", n.Name, port, outs[0]))
	}
	return Invalid("sourcePort", fmt.Sprintf("%q has no output %q (it has: %s)", n.Name, port, strings.Join(outs, ", ")))
}

func noInput(n *Node, port string, ins []string) error {
	if len(ins) == 0 {
		return Invalid("target", fmt.Sprintf("%q starts the workflow: no step comes before it", n.Name))
	}
	return Invalid("targetPort", fmt.Sprintf("%q has no input %q (it has: %s)", n.Name, port, strings.Join(ins, ", ")))
}
