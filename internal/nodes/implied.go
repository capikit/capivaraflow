package nodes

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
)

// Idle is a setting that was written and does nothing, because it counts
// under other choices of the setting By than the one there is.
type Idle struct {
	Setting string
	By      string   // the setting that decides
	Choice  string   // what it is
	For     []string // what it would have to be
	// Written says the choice was written next to the setting; otherwise it
	// is the step's own (stored before, or the default).
	Written bool
}

func (i Idle) String() string {
	return fmt.Sprintf("%q does nothing while %s is %q: it is for %s %s", i.Setting, i.By, i.Choice, i.By, strings.Join(i.For, " or "))
}

// Implied completes a step's settings with the choices they imply. Some
// settings count under one choice of another setting only: a schedule's cron
// when its mode is "cron", an HTTP call's json when the body's type is
// "json". Written without that choice they would be ignored without a word
// and the step would go by its default (every hour instead of every Monday),
// so typing the setting is choosing.
//
// given is what was written now and stored what the step had before (nil for
// a new one). It returns the choices to add to given, and the settings that
// stay idle, for the writer to say what is meant: one for several choices,
// one with a default of its own (a detail, not the point of the choice: "also
// remove the home folder" does not ask for a user to be removed), and one
// written next to others that count under another choice.
func Implied(d Descriptor, given, stored map[string]any) (add map[string]any, idle []Idle) {
	specs := map[string]ParamSpec{}
	for _, p := range d.Params {
		specs[p.Name] = p
	}
	for _, p := range d.Params {
		if len(p.ShowIf) == 0 || !Says(p, given[p.Name]) {
			continue
		}
		for _, by := range slices.Sorted(maps.Keys(p.ShowIf)) {
			choice, known := specs[by]
			if !known {
				continue
			}
			counts, cur := p.ShowIf[by], given[by]
			written := cur != nil
			if !written {
				if cur = stored[by]; cur == nil {
					cur = choice.Default
				}
			}
			before, implied := add[by]
			if implied {
				cur = before
			}
			switch {
			case holds(counts, cur):
			case written && wrote(d, by, cur, "", given):
				// What was chosen has its own settings here: this is a leftover.
			case written || implied || len(counts) != 1 || p.Default != nil || wrote(d, by, cur, counts[0], given):
				idle = append(idle, Idle{Setting: p.Name, By: by, Choice: plain(cur), For: counts, Written: written})
			default:
				if add == nil {
					add = map[string]any{}
				}
				add[by] = typed(choice, counts[0])
			}
		}
	}
	return add, idle
}

// wrote reports whether a setting was written that counts under the
// choice by=v and, when but is given, would stop counting under by=but.
func wrote(d Descriptor, by string, v any, but string, given map[string]any) bool {
	for _, p := range d.Params {
		counts, ok := p.ShowIf[by]
		if ok && holds(counts, v) && (but == "" || !holds(counts, but)) && Says(p, given[p.Name]) {
			return true
		}
	}
	return false
}

// Imply completes the settings of the steps a change adds or updates (see
// Implied), in place, and returns what stays idle, by operation. workflow
// gives the id of a workflow the change names.
func (r *Registry) Imply(g domain.Graph, ops []domain.PatchOp, workflow func(ref string) string) map[int][]Idle {
	var idle map[int][]Idle
	for i := range ops {
		op := &ops[i]
		if len(op.Params) == 0 || op.Op != "add_node" && op.Op != "update_node" {
			continue
		}
		typ, stored := StepAt(g, ops, i)
		node, ok := r.Get(typ)
		if !ok {
			continue
		}
		add, left := Implied(node.Descriptor(), op.Params, stored)
		for k, v := range add {
			op.Params[k] = v
		}
		for k, v := range Workflows(node.Descriptor().Params, op.Params, workflow) {
			op.Params[k] = v
		}
		if len(left) > 0 {
			if idle == nil {
				idle = map[int][]Idle{}
			}
			idle[i] = left
		}
	}
	return idle
}

// StepAt is the type of the step operation i is about and the settings it
// has when that operation comes: those of the graph, or of an operation
// before it.
func StepAt(g domain.Graph, ops []domain.PatchOp, i int) (typ string, params map[string]any) {
	op := ops[i]
	if op.Op == "add_node" {
		return op.Type, nil
	}
	if n := g.Node(op.ID); n != nil {
		typ, params = n.Type, n.Params
	}
	for _, was := range ops[:i] {
		switch {
		case was.Op == "add_node" && op.ID != "" && (was.ID == op.ID || was.Name == op.ID):
			typ, params = was.Type, was.Params
		case was.Op == "update_node" && was.ID == op.ID:
			if was.ReplaceParams || was.Type != "" && was.Type != typ {
				params = nil
			}
			if was.Type != "" {
				typ = was.Type
			}
			merged := map[string]any{}
			for _, from := range []map[string]any{params, was.Params} {
				for k, v := range from {
					merged[k] = v
				}
			}
			params = merged
		}
	}
	if op.Type != "" && op.Type != typ || op.ReplaceParams {
		params = nil
	}
	if op.Type != "" {
		typ = op.Type
	}
	return typ, params
}

// Says reports whether a value of a setting says something: it is there, not
// blank, and not the default.
func Says(p ParamSpec, v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		if strings.TrimSpace(x) == "" {
			return false
		}
	case []any:
		if len(x) == 0 {
			return false
		}
	case map[string]any:
		if len(x) == 0 {
			return false
		}
	}
	return p.Default == nil || !reflect.DeepEqual(v, p.Default) && fmt.Sprint(v) != fmt.Sprint(p.Default)
}

// Counts reports whether a setting has any effect with these values: the
// choices it depends on, or their defaults, are the ones it is for, and they
// count themselves.
func Counts(p ParamSpec, specs []ParamSpec, params map[string]any) bool {
	return countsAt(p, specs, params, 0)
}

func countsAt(p ParamSpec, specs []ParamSpec, params map[string]any, depth int) bool {
	if depth > 5 {
		return true // settings that depend on one another in a circle
	}
	for by, counts := range p.ShowIf {
		for _, sp := range specs {
			if sp.Name != by {
				continue
			}
			v := params[by]
			if v == nil {
				v = sp.Default
			}
			if !holds(counts, v) || !countsAt(sp, specs, params, depth+1) {
				return false
			}
		}
	}
	return true
}

func holds(counts []string, v any) bool {
	cur := plain(v)
	if strings.Contains(cur, "{{") {
		return true // known only when the step runs
	}
	for _, c := range counts {
		if c == cur {
			return true
		}
	}
	return false
}

func plain(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// typed is an option as the setting stores it.
func typed(p ParamSpec, option string) any {
	if p.Type == TBoolean {
		return option == "true"
	}
	return option
}
