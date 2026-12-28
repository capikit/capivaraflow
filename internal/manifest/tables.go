package manifest

import (
	"fmt"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// TablesMade names the tables the steps of a workflow make by themselves:
// the ones that add rows create a missing table, unless they are told not to.
func (m *Workflow) TablesMade() []string {
	var out []string
	for _, s := range m.Steps {
		if name := s.makesTable(); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func (s Step) makesTable() string {
	if s.Disabled || s.Type != "table.insert" && s.Type != "table.upsert" || s.With["createTable"] == false {
		return ""
	}
	return tableNamed(s.With["table"])
}

// tableNamed is the table a setting names; "" when only a run knows it.
func tableNamed(v any) string {
	name, _ := v.(string)
	if name = strings.TrimSpace(name); strings.Contains(name, "{{") {
		return ""
	}
	return name
}

func hasTable(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// MissingTables warns of the steps that use a table that is not in have, the
// tables there are, and that no step of the workflow makes.
func (m *Workflow) MissingTables(cat Catalog, have []string) []Problem {
	have = append(slices.Clone(have), m.TablesMade()...)
	var out []Problem
	for _, s := range m.Steps {
		if s.Disabled {
			continue
		}
		for _, p := range cat.Types[s.Type].Params {
			name := tableNamed(s.With[p.Name])
			if p.Type != nodes.TTable || name == "" || hasTable(have, name) {
				continue
			}
			out = append(out, Problem{Line: m.LineOf(s.Name, p.Name), Step: s.Name, Warning: true,
				Message: fmt.Sprintf("there is no table %q in this workspace; the step fails until there is one", name)})
		}
	}
	return out
}

// AppTablesMade names the tables the forms of an app fill: the first answer
// makes a missing one.
func AppTablesMade(a domain.App) []string {
	var out []string
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			if name := tableNamed(b.Props["table"]); b.Type == "form" && name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

// AppMissingTables says which blocks of an app show nothing, because their
// table is not in have, the tables there are, and no form of the app makes it.
func AppMissingTables(a domain.App, have []string) []string {
	have = append(slices.Clone(have), AppTablesMade(a)...)
	var out []string
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			if name := tableNamed(b.Props["table"]); name != "" && !hasTable(have, name) {
				out = append(out, fmt.Sprintf("page %q: there is no table %q in this workspace; the %s shows nothing until there is one", p.Title, name, b.Type))
			}
		}
	}
	return out
}
