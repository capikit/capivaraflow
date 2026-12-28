package manifest

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/nodes"
)

// Reference explains the manifest format, field by field
// (`capi explain workflow`).
const Reference = `WORKFLOW FILE

A workflow is a list of steps. Steps run in the order they are written: each
one passes its result to the step below it.

  workflow: Daily dollar rate          # name (required)
  project: General                     # project it belongs to (default: the first)
  folder: Reports/Daily                # a folder of that project (optional); without
                                       # it, a workflow that exists stays where it is
  description: Sends the rate to the team every morning
  settings:
    error_workflow: Alert on failures  # workflow called when a run fails (optional)

  steps:
    - name: Every morning              # unique name (required)
      type: trigger.schedule           # what the step does (required)
      with:                            # its settings
        cron: "0 8 * * 1-5"

    - name: Get the rate
      type: http.request
      with:
        url: https://api.example.com/usd

    - name: Tell the team
      type: email.send
      connection: Team mailbox         # a saved connection, by name
      with:
        to: team@example.com
        subject: Dollar today
        text: "Dollar today: {{ $json.bid }}"

STEP FIELDS

  name                unique name, used by next: and shown on the canvas
  type                the step type; list them with: capi explain types
  with                the step's settings; see: capi explain <type>
                      Text may use expressions: {{ $json.field }}
  connection          name of a saved connection (credentials stay on the server)
  next                where the result goes, when it is not the step below (see BRANCHES)
  disabled            true to skip the step
  retry               times to retry when it fails
  continue_on_error   true to go on with the error as the result; in steps
                      that work item by item, only the failing item gets it
  notes               a note for people reading the workflow

BRANCHES

A step with several outputs (a condition, a switch) says where each goes:

    - name: Customer found?
      type: core.if
      with: { ... }
      next:
        true: Update customer
        false: Create customer

    - name: Update customer
      ...
      next: end                        # this path stops here

    - name: Create customer
      ...

  next: Step name             go to another step instead of the one below
  next: [Step A, Step B]      send the result to several steps
  next: end                   stop this path
  next:
    true: Step A              one entry per output
    false: [Step B, Step C]
  next: { step: Merge, input: input2 }   a step with several inputs

WHEN A STEP FAILS

The run stops there, and no step has an output of its own for failures. To do
something else, let the step go on and put a condition on the error after it:

    - name: Get the rate
      type: http.request
      continue_on_error: true
      with: { url: https://api.example.com/usd }

    - name: Failed?
      type: core.if
      with: { condition: "{{ $json.error }}" }
      next:
        true: Get it elsewhere
        false: Save it

NOTES ON THE CANVAS

  notes:
    - text: "## Billing\nSteps that charge the customer."
      around: [Charge card, Send receipt]   # frame these steps
      color: blue                           # yellow blue green pink purple gray

Positions on the canvas are worked out automatically. The secrets of
connections stay on the server, and a secret setting that is set shows as
•••••••• (leave it, or leave the setting out, to keep the saved value;
write a new value to replace it, or "" to clear it). Anything else is in the
file as it was typed, a key in a header or in an address too: keep keys in
connections.

  capi export "Daily dollar rate" > rate.yaml
  capi apply -f rate.yaml              # create or update the draft
  capi apply -f rate.yaml --publish    # and publish it
`

// ExplainTypes lists step types by category.
func ExplainTypes(ds []nodes.Descriptor) string {
	byCat := map[string][]nodes.Descriptor{}
	var cats []string
	for _, d := range ds {
		if d.Disabled {
			continue
		}
		if _, ok := byCat[d.Category]; !ok {
			cats = append(cats, d.Category)
		}
		byCat[d.Category] = append(byCat[d.Category], d)
	}
	var b strings.Builder
	b.WriteString("STEP TYPES (details: capi explain <type>)\n")
	for _, c := range cats {
		fmt.Fprintf(&b, "\n%s\n", strings.ToUpper(c[:1])+c[1:])
		list := byCat[c]
		sort.SliceStable(list, func(i, j int) bool { return list[i].Type < list[j].Type })
		for _, d := range list {
			fmt.Fprintf(&b, "  %-28s %s\n", d.Type, d.DisplayName)
		}
	}
	return b.String()
}

// explainBrand names the logo a step type is drawn with (a simple-icons
// slug), and the ones a setting picks: "git (provider: github=github, ...)".
func explainBrand(d nodes.Descriptor) string {
	if d.BrandBy == nil || len(d.BrandBy.Values) == 0 {
		return d.Brand
	}
	keys := make([]string, 0, len(d.BrandBy.Values))
	for k := range d.BrandBy.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + d.BrandBy.Values[k]
	}
	by := d.BrandBy.Param + ": " + strings.Join(parts, ", ")
	if d.Brand == "" {
		return "by " + by
	}
	return d.Brand + " (" + by + ")"
}

// ExplainType describes one step type: what it does, its settings and an
// example step.
func ExplainType(d nodes.Descriptor) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n\n", d.DisplayName, d.Type)
	if d.Description != "" {
		b.WriteString(wrap(d.Description, 78, "") + "\n\n")
	}
	switch {
	case len(d.Inputs) == 0:
		b.WriteString("Starts the workflow (a trigger).\n")
	}
	if d.Webhook == "module" {
		b.WriteString("Address: /hooks/m/<workflow id>, once the workflow is published and active (the editor shows it\n" +
			"  to copy); set it as the webhook address at the service.\n")
	}
	if d.DynamicOutputs != nil {
		fmt.Fprintf(&b, "Outputs: one per entry of %q (0, 1, ...)", d.DynamicOutputs.Param)
		if d.DynamicOutputs.Fallback {
			b.WriteString(" and fallback")
		}
		b.WriteString("\n")
	} else if len(d.Outputs) > 1 {
		fmt.Fprintf(&b, "Outputs: %s (say where each goes with next:)\n", strings.Join(d.Outputs, ", "))
	}
	if len(d.Inputs) > 1 {
		fmt.Fprintf(&b, "Inputs: %s\n", strings.Join(d.Inputs, ", "))
	}
	if len(d.Credentials) > 0 {
		how := ""
		if d.CredentialOptional {
			how = " (optional)"
		}
		fmt.Fprintf(&b, "Connection%s: %s\n", how, strings.Join(d.Credentials, " or "))
	}
	if d.Risk != "" {
		fmt.Fprintf(&b, "Risk: %s\n", d.Risk)
	}
	if brand := explainBrand(d); brand != "" {
		fmt.Fprintf(&b, "Logo: %s\n", brand)
	}
	if len(d.Params) > 0 {
		b.WriteString("\nSETTINGS (with:)\n")
		writeParams(&b, d.Params, "  ")
	}
	if len(d.Sample) > 0 {
		b.WriteString("\nEVENT (each one starts a run; sample values)\n")
		keys := make([]string, 0, len(d.Sample))
		for k := range d.Sample {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %-16s %v\n", k, d.Sample[k])
		}
	}
	b.WriteString("\nEXAMPLE\n\n")
	step := map[string]any{"name": d.DisplayName, "type": d.Type}
	with := map[string]any{}
	for _, p := range d.Params {
		if p.Secret || len(p.ShowIf) > 0 {
			continue
		}
		switch {
		case p.Type == nodes.TKeyValue:
			// Pairs are the setting people get wrong: always show them.
			with[p.Name] = map[string]any{"name": "Ada", "total": "{{ $json.price * 2 }}"}
		case p.Required && p.Default == nil:
			with[p.Name] = example(p)
		case p.Default != nil && p.Required:
			with[p.Name] = p.Default
		}
	}
	if len(with) > 0 {
		step["with"] = with
	}
	if len(d.Credentials) > 0 {
		step["connection"] = "My connection"
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode([]any{orderedStep(step)})
	out := buf.Bytes()
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}

func orderedStep(m map[string]any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range []string{"name", "type", "connection", "with"} {
		v, ok := m[k]
		if !ok {
			continue
		}
		var val yaml.Node
		_ = val.Encode(v)
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &val)
	}
	return n
}

func example(p nodes.ParamSpec) any {
	if len(p.Options) > 0 {
		return p.Options[0].Value
	}
	if p.Placeholder != "" {
		return p.Placeholder
	}
	switch p.Type {
	case nodes.TNumber:
		return 1
	case nodes.TBoolean:
		return true
	}
	return "..."
}

func writeParams(b *strings.Builder, ps []nodes.ParamSpec, indent string) {
	for _, p := range ps {
		head := indent + p.Name
		var tags []string
		tags = append(tags, string(p.Type))
		if p.Required {
			tags = append(tags, "required")
		}
		if p.Default != nil && fmt.Sprint(p.Default) != "" {
			tags = append(tags, fmt.Sprintf("default %v", p.Default))
		}
		if p.Secret {
			tags = append(tags, "secret: never shown; exported as "+nodes.SecretPlaceholder+", which keeps the saved value")
		}
		fmt.Fprintf(b, "%s  (%s)\n", head, strings.Join(tags, ", "))
		desc := p.Label
		if p.Description != "" {
			desc = p.Label + ". " + p.Description
		}
		if desc != "" {
			b.WriteString(wrap(desc, 76-len(indent), indent+"    ") + "\n")
		}
		if len(p.Options) > 0 {
			vals := make([]string, len(p.Options))
			for i, o := range p.Options {
				vals[i] = fmt.Sprint(o.Value)
			}
			b.WriteString(wrap("one of: "+strings.Join(vals, ", "), 76-len(indent), indent+"    ") + "\n")
		}
		if p.Type == nodes.TKeyValue {
			fmt.Fprintf(b, "%s    pairs: a map {name: value}, or a list of {name, value}\n", indent)
		}
		for _, k := range slices.Sorted(maps.Keys(p.ShowIf)) {
			vs := p.ShowIf[k]
			line := fmt.Sprintf("only when %s is %s", k, strings.Join(vs, " or "))
			if len(vs) == 1 && p.Default == nil {
				line += " (writing it makes that choice)"
			}
			b.WriteString(wrap(line, 76-len(indent), indent+"    ") + "\n")
		}
		if len(p.Fields) > 0 {
			fmt.Fprintf(b, "%s    a list of entries with:\n", indent)
			writeParams(b, p.Fields, indent+"      ")
		}
	}
}

func wrap(s string, width int, indent string) string {
	var lines []string
	line := indent
	for _, w := range strings.Fields(s) {
		if len(line)+len(w)+1 > width+len(indent) && strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimRight(line, " "))
			line = indent
		}
		line += w + " "
	}
	if strings.TrimSpace(line) != "" {
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return strings.Join(lines, "\n")
}
