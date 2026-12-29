package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/userdata"
)

// unfinished lists what keeps a graph from doing what its steps say:
// required parameters left empty, steps nothing leads to, connections no run
// follows, expressions that read a step that is not there, pauses nobody can
// end, and tables or columns that do not exist. It goes back with every
// patch, so the model sees at once what is missing.
func (r *run) unfinished(g domain.Graph) []string {
	reg := r.a.eng.Registry()
	var out []string
	loose := map[string]bool{}
	for _, l := range g.Loose(reg.Ports) {
		loose[l.ID] = true
		out = append(out, fmt.Sprintf("the connection from %q to %q is never followed, because %s: disconnect it and connect the right ports",
			g.Node(l.Source).Name, g.Node(l.Target).Name, l.Why))
	}
	arrives := map[string][]string{} // step -> the inputs its connections arrive at
	for _, c := range g.Edges {
		if !loose[c.ID] {
			arrives[c.Target] = append(arrives[c.Target], c.TargetPort)
		}
	}
	for _, n := range g.Nodes {
		node, ok := reg.Get(n.Type)
		if !ok {
			continue
		}
		d := node.Descriptor()
		var missing []string
		for _, p := range nodes.Missing(d, n.Params) {
			missing = append(missing, p.Name)
		}
		if len(missing) > 0 {
			out = append(out, fmt.Sprintf("%q (%s): required params not set: %s", n.Name, n.Type, strings.Join(missing, ", ")))
		}
		if d.Kind == nodes.KindTrigger || n.Disabled {
			continue
		}
		in := arrives[n.ID]
		if len(in) == 0 {
			out = append(out, fmt.Sprintf("%q (%s): nothing is connected to it, so it never runs", n.Name, n.Type))
		} else if len(in) < len(d.Inputs) { // a Merge with one side only
			for _, p := range d.Inputs {
				if !slices.Contains(in, p) {
					out = append(out, fmt.Sprintf("%q (%s): nothing arrives at its input %s", n.Name, n.Type, p))
				}
			}
		}
	}
	for _, p := range nodes.CheckFlow(g) {
		if !p.Works {
			out = append(out, fmt.Sprintf("%q %s", p.Step, p.Message))
		}
	}
	out = append(out, r.madeUp(g)...)
	if st, err := r.tables(); err == nil {
		if list, err := st.ListTables(r.ctx, r.wsID); err == nil {
			out = append(out, tableTrouble(g, list)...)
		}
	}
	return out
}

// unexpected lists what a workflow does in a way the person may not expect,
// though it works: the assistant tells them, and has nothing to mend.
func unexpected(g domain.Graph) []string {
	var out []string
	for _, p := range nodes.CheckFlow(g) {
		if p.Works {
			out = append(out, fmt.Sprintf("%q %s", p.Step, p.Message))
		}
	}
	return out
}

// exampleAddress matches an e-mail or web address nobody has: the domains kept
// for examples, and those written in the place of one's own.
var exampleAddress = regexp.MustCompile(`(?i)(?:https?://|[\w.+-]+@)(?:[\w-]+\.)*(?:example|exemplo|ejemplo|(?:your|seu|tu)-?(?:domain|dominio)|(?:your|sua|tu)-?(?:company|empresa))\.(?:com|org|net)\b(?:\.[a-z]{2}\b)?`)

// madeUp finds addresses this turn put in the steps that are only examples: an
// e-mail to one goes to nobody, and nobody hears of it. One the person wrote,
// or that was there before, is theirs.
func (r *run) madeUp(g domain.Graph) []string {
	var out []string
	said, before := "", ""
	for _, n := range g.Nodes {
		node, ok := r.a.eng.Registry().Get(n.Type)
		if !ok || n.Disabled || node.Descriptor().Kind == nodes.KindTrigger {
			continue
		}
		params := maps.Clone(n.Params)
		for _, p := range node.Descriptor().Params {
			if p.Type == nodes.TCode { // an address may be there only to be compared
				delete(params, p.Name)
			}
		}
		raw, _ := json.Marshal(params)
		for _, address := range exampleAddress.FindAllString(string(raw), -1) {
			if said == "" {
				said = strings.Join(r.personSaid(), "\n") + "\n"
				before = r.did.graphBefore(r.flow())
			}
			if strings.Contains(said, address) || strings.Contains(before, address) || slices.ContainsFunc(out, func(s string) bool { return strings.Contains(s, address) }) {
				continue
			}
			what := "put the real one, or ask the person for it (ask_user)"
			if strings.Contains(address, "@") && r.user.Email != "" {
				what = fmt.Sprintf("use the person's own (%s) and tell them so at the end, or ask them who it goes to (ask_user)", r.user.Email)
			}
			out = append(out, fmt.Sprintf("%q has the address %s, which is an example and nobody's: %s", n.Name, address, what))
		}
	}
	return out
}

// lacking is a step that cannot work before somebody gives it a connection.
type lacking struct {
	step  domain.Node
	types string   // what it takes
	asked bool     // the person was asked for one and gave none
	have  []string // the connections there are that fit
}

func (l lacking) String() string {
	switch {
	case l.asked:
		return fmt.Sprintf("%q has no connection (%s): the person did not give one when asked. Leave the step as it is and tell them to add it in the step's settings", l.step.Name, l.types)
	case len(l.have) > 0:
		return fmt.Sprintf("%q needs a connection: put the id of the right one in its \"credential\" (%s)", l.step.Name, strings.Join(l.have, "; "))
	}
	return fmt.Sprintf("%q needs a connection (%s) and there is none here: ask for it once, with request_credential", l.step.Name, l.types)
}

func lines[T fmt.Stringer](list []T) []string {
	out := make([]string, 0, len(list))
	for _, l := range list {
		out = append(out, l.String())
	}
	return out
}

// unconnected lists the steps of a graph that need a connection and have none.
func (r *run) unconnected(g domain.Graph) []lacking {
	var out []lacking
	var there []domain.Credential
	for _, n := range g.Nodes {
		node, ok := r.a.eng.Registry().Get(n.Type)
		if !ok || n.Disabled || !node.Descriptor().LacksConnection(n) {
			continue
		}
		if out == nil {
			there, _ = r.a.store.ListCredentials(r.ctx, r.wsID)
		}
		takes := node.Descriptor().Credentials
		l := lacking{step: n, types: strings.Join(takes, " or "), asked: r.did.askedFor(takes)}
		for _, c := range there {
			if slices.Contains(takes, c.Type) && len(l.have) < 5 {
				l.have = append(l.have, fmt.Sprintf("%q, id %s", c.Name, c.ID))
			}
		}
		out = append(out, l)
	}
	return out
}

// freeName is base, or base with a number when a step has it.
func freeName(g domain.Graph, base string) string {
	name := base
	for i := 2; g.Node(name) != nil; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

// nameless tells of the steps added in this turn that still go by the name of
// their type: "HTTP call" does not say what the call is for.
func (r *run) nameless(g domain.Graph) []string {
	var out []string
	for _, n := range g.Nodes {
		if was, ok := r.unnamed[n.ID]; ok && n.Name == was {
			out = append(out, fmt.Sprintf("%s (%q)", n.ID, n.Name))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []string{"these steps have no name of their own: " + strings.Join(out, ", ") +
		"; give each a short one that says what it does here, in the user's language (update_node with name)"}
}

// rowFields are the columns every table has.
var rowFields = []string{"id", "created_at", "updated_at"}

// tableTrouble compares the steps that work with tables with the tables there
// are: a name written a little differently finds nothing, and the run says so
// only when it gets there.
func tableTrouble(g domain.Graph, tables []userdata.Table) []string {
	columns := map[string][]string{} // table -> its columns; what the workflow itself adds included
	open := map[string]bool{}        // tables that take every field of an item: their columns are known when it runs
	names := make([]string, 0, len(tables))
	for _, t := range tables {
		names = append(names, t.Name)
		cols := slices.Clone(rowFields)
		for _, c := range t.Columns {
			cols = append(cols, c.Name)
		}
		columns[strings.ToLower(t.Name)] = cols
	}
	table := func(n domain.Node) string {
		name, _ := n.Params["table"].(string)
		if !strings.HasPrefix(n.Type, "table.") || strings.Contains(name, "{{") {
			return ""
		}
		return strings.ToLower(strings.TrimSpace(name))
	}
	for _, n := range g.Nodes {
		t := table(n)
		if t == "" || n.Type != "table.insert" && n.Type != "table.upsert" {
			continue
		}
		cols, exists := columns[t]
		if !exists {
			if n.Params["createTable"] == false {
				continue
			}
			cols = slices.Clone(rowFields)
		}
		values := pairNames(n.Params["values"])
		if len(values) == 0 {
			open[t] = true
		}
		if n.Params["addColumns"] != false || !exists {
			cols = append(cols, values...)
		}
		columns[t] = cols
	}
	var out []string
	for _, n := range g.Nodes {
		t := table(n)
		if t == "" || n.Disabled {
			continue
		}
		cols, exists := columns[t]
		if !exists {
			out = append(out, fmt.Sprintf("%q uses the table %q, which does not exist (%s): create it, or use one there is", n.Name, n.Params["table"], tableList(names)))
			continue
		}
		if open[t] {
			continue
		}
		for _, c := range columnsRead(n) {
			if !slices.ContainsFunc(cols, func(x string) bool { return strings.EqualFold(x, c) }) {
				out = append(out, fmt.Sprintf("%q: the table %q has no column %q (it has: %s)", n.Name, n.Params["table"], c, strings.Join(cols, ", ")))
			}
		}
	}
	for _, n := range g.Nodes {
		values := pairNames(n.Params["values"])
		if n.Type != "table.upsert" || n.Disabled || len(values) == 0 {
			continue
		}
		for _, k := range splitNames(n.Params["key"]) {
			if !slices.Contains(values, k) {
				out = append(out, fmt.Sprintf("%q: the key column %q is not among its values, so it cannot tell which row to change", n.Name, k))
			}
		}
	}
	return out
}

func tableList(names []string) string {
	if len(names) == 0 {
		return "there are no tables yet"
	}
	return "the tables are: " + strings.Join(names, ", ")
}

// columnsRead are the columns a table step looks for.
func columnsRead(n domain.Node) []string {
	var out []string
	add := func(names ...string) {
		for _, c := range names {
			if c != "" && !strings.Contains(c, "{{") && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	if rows, ok := n.Params["filters"].([]any); ok {
		for _, e := range rows {
			if row, ok := e.(map[string]any); ok {
				c, _ := row["column"].(string)
				add(strings.TrimSpace(c))
			}
		}
	}
	switch n.Type {
	case "table.query":
		for _, k := range []string{"column", "groupBy", "sort"} {
			for _, c := range splitNames(n.Params[k]) {
				add(strings.TrimPrefix(c, "-"))
			}
		}
	case "table.upsert":
		add(splitNames(n.Params["key"])...)
	}
	return out
}

func splitNames(v any) []string {
	s, _ := v.(string)
	var out []string
	for _, w := range strings.Split(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// pairNames are the names of a list of {name, value}.
func pairNames(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			if name, _ := m["name"].(string); strings.TrimSpace(name) != "" {
				out = append(out, strings.TrimSpace(name))
			}
		}
	}
	return out
}
