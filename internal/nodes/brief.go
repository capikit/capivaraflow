package nodes

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Brief describes a step type in a few lines, for a model that is about to
// use it: what it does, its settings with their choices, defaults and when
// they count, and its outputs. A setting with * is required. What most people
// never touch is only named.
func Brief(d Descriptor) string { return describe(d, false) }

// Reference is all there is to know of a step type, for a model that asks:
// Brief with every setting explained, and how the step is used.
func Reference(d Descriptor) string {
	out := describe(d, true)
	if d.AgentHints != "" {
		out += "\n" + d.AgentHints
	}
	if len(d.Sample) > 0 {
		if b, err := json.Marshal(d.Sample); err == nil {
			out += "\nIt starts a run with an item such as " + string(b)
		}
	}
	return out
}

func describe(d Descriptor, whole bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): %s", d.Type, d.DisplayName, d.Description)
	var set, rare []string
	for _, p := range d.Params {
		text := p.Name
		if whole || !p.Advanced {
			text = briefParam(p, d)
		}
		if about := strings.TrimSuffix(strings.TrimSpace(p.Description), "."); whole && about != "" {
			text += ": " + about
		}
		if p.Advanced {
			rare = append(rare, text)
		} else {
			set = append(set, text)
		}
	}
	if len(set) > 0 {
		b.WriteString(" Settings: " + strings.Join(set, "; ") + ".")
	}
	if len(rare) > 0 {
		b.WriteString(" Rarely needed: " + strings.Join(rare, "; ") + ".")
	}
	if len(d.Credentials) > 0 {
		how := " Needs a connection (credential): "
		if d.CredentialOptional {
			how = " May use a connection (credential): "
		}
		b.WriteString(how + strings.Join(d.Credentials, " or ") + ".")
	}
	if d.DynamicOutputs != nil {
		fmt.Fprintf(&b, ` Outputs: one for each entry of %s ("0", "1", …)`, d.DynamicOutputs.Param)
		if d.DynamicOutputs.Fallback {
			b.WriteString(` and "fallback"`)
		}
		b.WriteString(".")
	} else if len(d.Outputs) > 1 {
		b.WriteString(" Outputs: " + strings.Join(d.Outputs, ", ") + ".")
	}
	if len(d.Inputs) > 1 {
		b.WriteString(" Inputs: " + strings.Join(d.Inputs, ", ") + ".")
	}
	return b.String()
}

func briefParam(p ParamSpec, d Descriptor) string {
	name := p.Name
	if p.Required && p.Default == nil {
		name += "*"
	}
	var about []string
	switch p.Type {
	case TOptions:
		vals := make([]string, len(p.Options))
		for i, o := range p.Options {
			vals[i] = o.Value
		}
		about = append(about, strings.Join(vals, " | "))
	case TBoolean:
		about = append(about, "true or false")
	case TNumber:
		about = append(about, "number")
	case TKeyValue:
		about = append(about, "pairs [{name, value}]")
	case TCollection:
		fields := make([]string, len(p.Fields))
		for i, f := range p.Fields {
			fields[i] = f.Name
			if f.Type == TOptions {
				vals := make([]string, len(f.Options))
				for j, o := range f.Options {
					vals[j] = o.Value
				}
				fields[i] += ": " + strings.Join(vals, " | ")
			}
		}
		about = append(about, "list of {"+strings.Join(fields, ", ")+"}")
	case TTable:
		about = append(about, "name of a table")
	case TWorkflow:
		about = append(about, "a workflow, by name or id")
	case TJSON:
		about = append(about, "JSON")
	case TCode:
		about = append(about, "code")
	}
	if def := plain(p.Default); def != "" && len(def) <= 40 && p.Type != TBoolean {
		about = append(about, "default "+def)
	} else if p.Type == TBoolean && p.Default == true {
		about = append(about, "default true")
	}
	for _, by := range sortedParams(p.ShowIf, d) {
		about = append(about, "when "+by+" is "+strings.Join(p.ShowIf[by], " or "))
	}
	if len(about) == 0 {
		return name
	}
	return name + " (" + strings.Join(about, ", ") + ")"
}

// sortedParams are the settings a choice depends on, in the step's order.
func sortedParams(by map[string][]string, d Descriptor) []string {
	var out []string
	for _, p := range d.Params {
		if _, ok := by[p.Name]; ok {
			out = append(out, p.Name)
		}
	}
	return out
}
