package agent

import (
	"fmt"
	"slices"
	"strings"

	"capivaraflow/internal/nodes"
)

// stepIndex lists the steps there are, one line per group, so the model knows
// what exists before it looks anything up: one that never hears of the form
// or of the approval step builds something worse around the gap. How each is
// set comes from get_node_type.
func stepIndex(reg *nodes.Registry) string {
	if reg == nil {
		return ""
	}
	type group struct {
		category string
		lines    []string
	}
	var groups []*group
	about := map[string]int{} // category and text -> the line that says it
	modules := map[string][]string{}
	var names []string
	for _, d := range reg.List() {
		if d.Disabled {
			continue
		}
		if d.Source == "module" {
			m := d.Product
			if m == "" {
				m, _, _ = strings.Cut(d.Type, ".")
			}
			if modules[m] == nil {
				names = append(names, m)
			}
			modules[m] = append(modules[m], d.Type)
			continue
		}
		at := slices.IndexFunc(groups, func(g *group) bool { return g.category == d.Category })
		if at < 0 {
			at = len(groups)
			groups = append(groups, &group{category: d.Category})
		}
		g, text := groups[at], purpose(d.Description)
		// Steps that say the same of themselves share a line.
		if i, same := about[d.Category+text]; same {
			before, after, _ := strings.Cut(g.lines[i], ": ")
			g.lines[i] = before + ", " + d.Type + ": " + after
			continue
		}
		about[d.Category+text] = len(g.lines)
		g.lines = append(g.lines, d.Type+": "+text)
	}
	var b strings.Builder
	b.WriteString("\n\n## The steps there are\nRead get_node_type before the first use of one (several types in one call). A module's steps are found with search_node_types too, also those of modules not installed.")
	for _, g := range groups {
		fmt.Fprintf(&b, "\n%s\n- %s", categoryTitle(g.category), strings.Join(g.lines, "\n- "))
	}
	for i, m := range names {
		if i == 0 {
			b.WriteString("\nFrom the modules installed here")
		}
		fmt.Fprintf(&b, "\n- %s: %s", m, strings.Join(modules[m], ", "))
	}
	return b.String()
}

func categoryTitle(c string) string {
	switch c {
	case "trigger":
		return "What starts a workflow"
	case "logic":
		return "Paths, waits and people"
	case "data":
		return "Data"
	case "http":
		return "Web"
	case "ai":
		return "AI"
	case "communication":
		return "Messages"
	case "infra":
		return "Infrastructure and servers"
	}
	return c
}

// purpose is the first sentence of a step's description, cut short.
func purpose(text string) string {
	text, _, _ = strings.Cut(text, ". ")
	text = strings.TrimSuffix(text, ".")
	if r := []rune(text); len(r) > 130 {
		text = string(r[:130])
		if i := strings.LastIndexAny(text, " ,"); i > 80 {
			text = strings.TrimRight(text[:i], " ,") + "…"
		}
	}
	return text
}
