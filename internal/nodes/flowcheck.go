package nodes

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
)

// CheckOptions finds settings with a value that is none of their choices:
// the step would go by something else without saying so (a schedule whose
// mode is "monthly" runs every hour).
func CheckOptions(d Descriptor, params map[string]any) []string {
	return checkOptions(d.Params, params, "")
}

func checkOptions(ps []ParamSpec, params map[string]any, at string) []string {
	var out []string
	for _, p := range ps {
		v, set := params[p.Name]
		if !set || v == nil {
			continue
		}
		if p.Type == TCollection {
			list, _ := v.([]any)
			for i, e := range list {
				if row, ok := e.(map[string]any); ok {
					out = append(out, checkOptions(p.Fields, row, fmt.Sprintf("%s%s[%d].", at, p.Name, i))...)
				}
			}
			continue
		}
		if p.Type != TOptions || len(p.Options) == 0 || plain(v) == "" || strings.Contains(plain(v), "{{") {
			continue
		}
		vals := make([]string, 0, len(p.Options))
		for _, o := range p.Options {
			vals = append(vals, o.Value)
		}
		if !slices.Contains(vals, plain(v)) {
			out = append(out, fmt.Sprintf("%s%s cannot be %q; it is one of: %s", at, p.Name, plain(v), strings.Join(vals, ", ")))
		}
	}
	return out
}

// FlowProblem is something a step will not do as its settings say, seen only
// with the steps around it.
type FlowProblem struct {
	Step    string // its name
	Message string
	Works   bool // it does its work all the same, in a way somebody may not expect: to know, not to mend
}

// CheckFlow looks at how the steps of a workflow work together: expressions
// that read a step that is not there or has not run by then, answers to a
// caller who already has one, pauses nobody can end, and requests answered
// only after one.
func CheckFlow(g domain.Graph) []FlowProblem {
	var out []FlowProblem
	add := func(n domain.Node, format string, args ...any) {
		out = append(out, FlowProblem{Step: n.Name, Message: fmt.Sprintf(format, args...)})
	}
	names := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		names = append(names, n.Name)
	}
	for _, n := range g.Nodes {
		if n.Disabled {
			continue
		}
		before := g.Before(n.ID)
		for _, ref := range domain.StepRefs(n.Params) {
			switch i := slices.Index(names, ref); {
			case i < 0:
				add(n, "reads the step %q, and there is none with this name (the steps are: %s)", ref, quoted(names))
			case !before[g.Nodes[i].ID] && ref != n.Name:
				add(n, "reads the step %q, which does not run before it", ref)
			}
		}
		if hook := answeredBy(g, before); n.Type == "core.respond" && hook != nil {
			add(n, "answers nobody: %q answers by itself (respond: %v). Take that setting off for this step to be the answer, or take this step out", hook.Name, hook.Params["respond"])
		}
		link, pauses := pauseOf(n)
		if !pauses {
			continue
		}
		switch {
		case link == "" || tellsBefore(g, before, link):
		case n.Type == "core.approval": // it can be answered in the panel too
			add(n, "tells nobody that it waits: whoever decides has to look in History, under Waiting, unless a step before it sends them {{ $execution.%s }}", link)
			out[len(out)-1].Works = true
		default:
			add(n, "waits for an answer nobody is asked for: a step before it has to send {{ $execution.%s }} to whoever answers", link)
		}
		caller, answered := false, false
		for id := range before {
			b := g.Node(id)
			caller = caller || b.Type == "trigger.webhook" && b.Params["respond"] != "immediately"
			answered = answered || b.Type == "core.respond"
		}
		if caller && !answered && answersAfter(g, n.ID) {
			add(n, "holds back the answer to whoever called the webhook, who stops waiting after 2 minutes: answer the request (core.respond) before it")
		}
	}
	return out
}

// answeredBy is the webhook whose calls have their answer without an answer
// step, when no other webhook before that step waits for it.
func answeredBy(g domain.Graph, before map[string]bool) *domain.Node {
	var by *domain.Node
	for i, n := range g.Nodes {
		if !before[n.ID] || n.Type != "trigger.webhook" || n.Disabled {
			continue
		}
		if v := n.Params["respond"]; v != "immediately" && v != "lastNode" {
			return nil
		}
		by = &g.Nodes[i]
	}
	return by
}

// pauseOf tells whether a step stops the run for long, and the address that
// lets it go on when it waits for someone.
func pauseOf(n domain.Node) (link string, pauses bool) {
	switch n.Type {
	case "core.approval":
		return "approvalUrl", true
	case "core.wait":
		switch n.Params["mode"] {
		case "webhook":
			return "resumeUrl", true
		case "until":
			return "", true
		}
	}
	return "", false
}

func tellsBefore(g domain.Graph, before map[string]bool, link string) bool {
	for id := range before {
		if n := g.Node(id); !n.Disabled && mentions(n.Params, link) {
			return true
		}
	}
	return false
}

func mentions(v any, word string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, word)
	case map[string]any:
		for _, e := range x {
			if mentions(e, word) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if mentions(e, word) {
				return true
			}
		}
	}
	return false
}

func answersAfter(g domain.Graph, id string) bool {
	for _, n := range g.Nodes {
		if n.Type == "core.respond" && !n.Disabled && g.Before(n.ID)[id] {
			return true
		}
	}
	return false
}

func quoted(names []string) string {
	names = slices.Clone(names)
	sort.Strings(names)
	for i, n := range names {
		names[i] = fmt.Sprintf("%q", n)
	}
	return strings.Join(names, ", ")
}
