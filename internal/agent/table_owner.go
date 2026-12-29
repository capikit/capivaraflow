package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
)

// A table is found by its name in the whole workspace, so new work that picks
// a name already taken writes into another's data: a panel of exchange rates
// gets the rows and the columns of a history nobody asked it for. What a
// conversation makes goes in tables of its own, unless the person means the
// one that is there.

// tableWork is what a conversation made that keeps rows.
type tableWork struct {
	tables      map[string]bool // made with create_table, or filled by a form of an app it saved
	asked       []string        // the questions the person answered
	flows, apps map[string]bool // ids
}

// madeHere reads what this conversation made from its own calls; the workflow
// it is about is its own.
func (r *run) madeHere() tableWork {
	w := tableWork{tables: map[string]bool{}, flows: map[string]bool{r.flow(): true}, apps: map[string]bool{}}
	if r.did != nil { // what this turn did is not all in the conversation yet
		r.did.mu.Lock()
		for _, f := range r.did.flows {
			w.flows[f.id] = w.flows[f.id] || f.before != nil
		}
		for _, id := range r.did.apps {
			w.apps[id] = true
		}
		r.did.mu.Unlock()
	}
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return w
	}
	calls := map[string]json.RawMessage{}
	for _, m := range msgs {
		var parts []llm.Part
		if json.Unmarshal(m.Parts, &parts) != nil {
			continue
		}
		for _, p := range parts {
			switch {
			case p.Type == "tool_call":
				calls[p.ID] = p.Input
			case p.Type == "tool_result" && !p.IsError:
				w.add(p, calls[p.ID])
			}
		}
	}
	return w
}

func (w *tableWork) add(result llm.Part, input json.RawMessage) {
	var out struct {
		ID      string `json:"id"`
		Created string `json:"created"`
		Skipped bool   `json:"skipped"`
	}
	_ = json.Unmarshal([]byte(result.Content), &out)
	switch result.Name {
	case "create_table":
		w.tables[out.Created] = true
	case "create_workflow":
		w.flows[out.ID] = true
	case "ask_user":
		if !out.Skipped {
			w.asked = append(w.asked, string(input))
		}
	case "save_app", "save_app_page", "write_site":
		w.apps[out.ID] = true
		var in any
		_ = json.Unmarshal(input, &in)
		formTables(in, func(t string) { w.tables[t] = true })
	}
}

// formTables calls f with the table of every form in an app as it was written.
func formTables(v any, f func(string)) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			formTables(e, f)
		}
	case map[string]any:
		if x["type"] == "form" {
			props, _ := x["props"].(map[string]any)
			for _, m := range []map[string]any{x, props} {
				if t, _ := m["table"].(string); t != "" {
					f(strings.TrimSpace(t))
				}
			}
		}
		for _, e := range x {
			formTables(e, f)
		}
	}
}

// changesRows reports whether a kind of step writes to the table it names.
func changesRows(typ string) bool {
	return slices.Contains([]string{"table.insert", "table.upsert", "table.update", "table.delete"}, typ)
}

// othersTable says why this work should not write to a table: other work
// fills it, or it holds rows in another project, and the person did not speak
// of it. "" when it may write there. exact is for new rows, where a name may
// be the same by chance; rows are changed or taken out only where they are
// known to be, so there the person's word for them is enough.
func (r *run) othersTable(name, project string, exact bool) string {
	name = strings.TrimSpace(name)
	st, err := r.tables()
	if err != nil || name == "" || strings.Contains(name, "{{") {
		return ""
	}
	t, err := st.GetTable(r.ctx, r.wsID, name)
	if err != nil {
		return ""
	}
	made := r.madeHere()
	if made.tables[name] {
		return ""
	}
	by, ours := r.fillers(name, made)
	if ours || len(by) == 0 && (t.Rows == 0 || t.ProjectID == "" || t.ProjectID == project) {
		return ""
	}
	for _, text := range append(r.personSaid(), made.asked...) {
		if namesTable(text, name) || !exact && speaksOf(text, name) {
			return ""
		}
	}
	whose := "it is in another project"
	if len(by) > 0 {
		whose = strings.Join(by[:min(len(by), 3)], ", ") + " fills it"
	}
	free := name
	for i := 2; ; i++ {
		free = fmt.Sprintf("%s_%d", name, i)
		if _, err := st.GetTable(r.ctx, r.wsID, free); err != nil {
			break
		}
	}
	return fmt.Sprintf("the table %q belongs to other work: %s (%d rows; columns %s), and what is written there changes what that work shows. Keep this in a table of its own (%q is free, or a name that says more). Only if the person may mean that very table, ask them first with ask_user, with its name in the question",
		name, whose, t.Rows, strings.Join(names(t.Columns), ", "), free)
}

func writesTo(n domain.Node, table string) bool {
	t, _ := n.Params["table"].(string)
	return changesRows(n.Type) && strings.TrimSpace(t) == table
}

// fillers are the workflows and the apps that write to a table; ours when
// this conversation made one of them.
func (r *run) fillers(table string, made tableWork) (others []string, ours bool) {
	flows, _ := r.a.store.ListWorkflows(r.ctx, r.wsID, "")
	for _, w := range flows {
		wf, err := r.a.store.Workflow(r.ctx, r.wsID, w.ID)
		if err != nil || !slices.ContainsFunc(wf.Graph.Nodes, func(n domain.Node) bool { return writesTo(n, table) }) {
			continue
		}
		ours = ours || made.flows[w.ID]
		others = append(others, fmt.Sprintf("the workflow %q", w.Name))
	}
	apps, _ := r.a.store.ListApps(r.ctx, r.wsID)
	for _, a := range apps {
		if slices.Contains(tablesOfForms(a), table) {
			ours = ours || made.apps[a.ID]
			others = append(others, fmt.Sprintf("the app %q", a.Name))
		}
	}
	return others, ours
}

// tablesOfForms are the tables the forms of an app fill.
func tablesOfForms(a domain.App) []string {
	var out []string
	for _, p := range a.Pages {
		for _, b := range slices.Concat(p.Blocks, p.AllBlocks()) {
			if t, _ := b.Props["table"].(string); b.Type == "form" && strings.TrimSpace(t) != "" {
				out = append(out, strings.TrimSpace(t))
			}
		}
	}
	return out
}

// tableWords is how people call a table, folded.
var tableWords = []string{"tabela", "tabelas", "table", "tables", "tabla", "tablas", "planilha", "planilhas", "planilla", "planillas", "spreadsheet"}

// namesTable reports whether a text speaks of a table by its name: a name no
// sentence has by chance ("sales_2026"), one in quotes, or the word table with
// the name close to it. "The orders of today" does not name a table "orders".
func namesTable(text, name string) bool {
	text = domain.Fold(text)
	words := strings.FieldsFunc(text, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' })
	if strings.ContainsAny(name, "_0123456789") && slices.Contains(words, name) {
		return true
	}
	for _, q := range []string{`""`, "''", "``", "“”", "‘’", "«»"} {
		if c := []rune(q); strings.Contains(text, string(c[0])+name+string(c[1])) {
			return true
		}
	}
	for i, w := range words {
		if !slices.Contains(tableWords, w) {
			continue
		}
		near := strings.Join(words[max(0, i-4):min(len(words), i+5)], " ")
		if speaksWith(near, name, func(a, b string) bool { return a == b }) {
			return true
		}
	}
	return false
}

// speaksOf reports whether a text has the words of a table's name, in the
// singular or the plural.
func speaksOf(text, name string) bool {
	return speaksWith(domain.Fold(text), name, func(a, b string) bool {
		n, least := 0, max(3, min(len(a), len(b))-3)
		for n < min(len(a), len(b)) && a[n] == b[n] {
			n++
		}
		return n >= least
	})
}

func speaksWith(text, name string, same func(a, b string) bool) bool {
	split := func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }
	words := strings.FieldsFunc(text, split)
	for _, part := range strings.FieldsFunc(name, split) {
		if !slices.ContainsFunc(words, func(w string) bool { return same(w, part) }) {
			return false
		}
	}
	return true
}

// othersTables finds the operations that would write to the table of other
// work.
func (r *run) othersTables(g domain.Graph, ops []domain.PatchOp) []string {
	var out []string
	told := map[string]bool{}
	for i, op := range ops {
		table, _ := op.Params["table"].(string)
		if op.Op != "add_node" && op.Op != "update_node" || table == "" || told[table] {
			continue
		}
		typ, _ := nodes.StepAt(g, ops, i)
		if !changesRows(typ) {
			continue
		}
		if why := r.othersTable(table, r.flowProject(), typ == "table.insert" || typ == "table.upsert"); why != "" {
			told[table] = true
			out = append(out, fmt.Sprintf("op %d: %s", i, why))
		}
	}
	return out
}

// othersForms refuses an app with a form that would write to the table of
// other work. was are the tables its forms filled before.
func (r *run) othersForms(a domain.App, was []string) error {
	for _, t := range tablesOfForms(a) {
		if slices.Contains(was, t) {
			continue
		}
		if why := r.othersTable(t, a.ProjectID, true); why != "" {
			return fmt.Errorf("nothing was saved: a form writes to a table that is not of this app: %s", why)
		}
	}
	return nil
}
