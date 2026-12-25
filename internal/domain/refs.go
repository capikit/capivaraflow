package domain

import (
	"regexp"
	"slices"
	"strings"
)

// An expression names another step of the workflow: $("Step").item.json.x,
// $node["Step"].json.x or $node.Step.json.x (nodes["Step"] in the other
// languages of the Code step). The name is part of the text of a setting, so
// whoever renames a step has to change those texts too.
var (
	quotedRef = regexp.MustCompile(`(\$\(\s*|\$node\[\s*)("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`)
	dottedRef = regexp.MustCompile(`(\$node\.)([A-Za-z_]\w*)`)
	nodesRef  = regexp.MustCompile(`(\bnodes\[\s*)("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`)
	escaped   = regexp.MustCompile(`\\(.)`)
)

// refFn answers the name to use for a step an expression names. sure is
// false for nodes["…"], which may also be a variable of the code's own.
type refFn func(name string, sure bool) string

// StepRefs lists the steps a step's settings name, in order, once each.
func StepRefs(params map[string]any) []string {
	var out []string
	eachRef(params, func(name string, sure bool) string {
		if sure && !slices.Contains(out, name) {
			out = append(out, name)
		}
		return name
	})
	return out
}

// eachRef passes the name in every reference to another step through fn and
// returns the settings with the names it answered.
func eachRef(params map[string]any, fn refFn) map[string]any {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make(map[string]any, len(params))
	for _, k := range keys {
		out[k] = refsIn(params[k], k == "code", fn)
	}
	return out
}

func refsIn(v any, code bool, fn refFn) any {
	switch x := v.(type) {
	case string:
		return refsInText(x, code, fn)
	case map[string]any:
		return eachRef(x, fn)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = refsIn(e, code, fn)
		}
		return out
	}
	return v
}

// refsInText looks at the expressions of a text ({{ … }}), or at all of it
// when it is code: elsewhere $("body") is just text.
func refsInText(s string, code bool, fn refFn) string {
	if !code && !strings.Contains(s, "$") {
		return s
	}
	if code {
		return refsInCode(s, fn)
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "}}")
		if j < 0 {
			break
		}
		b.WriteString(s[:i] + refsInCode(s[i:i+j], fn))
		s = s[i+j:]
	}
	return b.String() + s
}

func refsInCode(s string, fn refFn) string {
	for _, re := range []*regexp.Regexp{quotedRef, nodesRef} {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			p := re.FindStringSubmatch(m)
			quote := p[2][:1]
			name := escaped.ReplaceAllString(p[2][1:len(p[2])-1], "$1")
			to := fn(name, re == quotedRef)
			if to == name {
				return m
			}
			return p[1] + quote + strings.NewReplacer(`\`, `\\`, quote, `\`+quote).Replace(to) + quote
		})
	}
	return dottedRef.ReplaceAllStringFunc(s, func(m string) string {
		p := dottedRef.FindStringSubmatch(m)
		if to := fn(p[2], true); to != p[2] {
			return `$node["` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(to) + `"]`
		}
		return m
	})
}

// renameRefs makes every expression that names a step by its old name use
// the new one.
func (g *Graph) renameRefs(from, to string) {
	for i := range g.Nodes {
		g.Nodes[i].Params = eachRef(g.Nodes[i].Params, func(name string, _ bool) string {
			if name == from {
				return to
			}
			return name
		})
	}
}

// nameRefs makes the expressions that name a step by its id use its name:
// ids are what a patch works with, names are what a run knows.
func (g *Graph) nameRefs() {
	names, byID := map[string]bool{}, map[string]string{}
	for _, n := range g.Nodes {
		names[n.Name], byID[n.ID] = true, n.Name
	}
	for i := range g.Nodes {
		g.Nodes[i].Params = eachRef(g.Nodes[i].Params, func(name string, sure bool) string {
			if to, ok := byID[name]; ok && sure && !names[name] {
				return to
			}
			return name
		})
	}
}

// Before is the set of steps (ids) that lead to a step: the ones that may
// have run when it does.
func (g *Graph) Before(id string) map[string]bool {
	seen := map[string]bool{}
	todo := []string{id}
	for len(todo) > 0 {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, e := range g.Edges {
			if e.Target == cur && !seen[e.Source] && e.Source != id && g.Node(e.Source) != nil {
				seen[e.Source] = true
				todo = append(todo, e.Source)
			}
		}
	}
	return seen
}
