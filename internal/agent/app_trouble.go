package agent

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// whoOpens says in words who may open an app.
func whoOpens(access string) string {
	switch access {
	case domain.AppPublic:
		return "anyone who has the address, without signing in"
	case domain.AppRestricted:
		return "members of this workspace, and the people the user gives a personal link to"
	}
	return "members of this workspace, signed in"
}

// askedPublic reports whether words the person wrote were given as the reason
// to open an app to everybody. Only what is really in their messages counts:
// an app nobody asked to publish shows a company's figures to the world.
func askedPublic(because string, said []string) bool {
	words := searchWords(because)
	// One word taken out of a message ("site", "customers") says little, unless
	// it is the one that asks for it, which starts alike in many languages.
	if len(words) == 0 || len(words) == 1 && !strings.HasPrefix(words[0], "publi") {
		return false
	}
	have := map[string]bool{}
	for _, text := range said {
		for _, w := range searchWords(text) {
			have[w] = true
		}
	}
	found := 0
	for _, w := range words {
		if have[w] {
			found++
		}
	}
	return found*10 >= len(words)*8 // a word or two may be written differently
}

// personSaid are the person's own messages in this conversation.
func (r *run) personSaid() []string {
	said := []string{r.request}
	if msgs, err := r.a.store.Messages(r.ctx, r.conv.ID); err == nil {
		said = append(said, userTexts(msgs)...)
	}
	return said
}

// appTrouble finds blocks that will show nothing or fail when used: tables
// and columns that are not there, workflows that cannot be called; and pages
// open to everybody that show what other visitors sent.
func (r *run) appTrouble(a domain.App) []string {
	var tables []userdata.Table
	if st, err := r.tables(); err == nil {
		if tables, err = st.ListTables(r.ctx, r.wsID); err != nil {
			return nil
		}
	}
	flows, err := r.a.store.ListWorkflows(r.ctx, r.wsID, "")
	if err != nil {
		return nil
	}
	return append(blockTrouble(a, tables, flows), r.withoutHistory(a, tables, flows)...)
}

// withoutHistory finds blocks that compare values over time from a table that
// keeps only the latest of each: the steps that fill it replace the row with
// the same key, and no date is part of the key.
func (r *run) withoutHistory(a domain.App, tables []userdata.Table, flows []store.WorkflowSummary) []string {
	var out []string
	forms := tablesOfForms(a)
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			name, _ := b.Props["table"].(string)
			i := slices.IndexFunc(tables, func(t userdata.Table) bool { return strings.EqualFold(t.Name, strings.TrimSpace(name)) })
			if i < 0 {
				continue
			}
			if name = tables[i].Name; slices.Contains(forms, name) {
				continue
			}
			dates := []string{"created_at", "updated_at"}
			for _, c := range tables[i].Columns {
				if c.Type == userdata.Date {
					dates = append(dates, c.Name)
				}
			}
			x, _ := b.Props["x"].(string)
			if overTime := b.Type == "chart" && slices.Contains(dates, strings.TrimSpace(x)) || b.Type == "stat" && b.Props["spark"] == true; !overTime {
				continue
			}
			if step, key := r.replaces(name, append(dates, x), flows); step != "" {
				out = append(out, fmt.Sprintf("page %q, %s block: it shows values over time, but %q replaces the row with the same %s in the table %s each time it runs, so only the latest of each is there. Add a row per run instead (table.insert)", p.Title, b.Type, step, key, name))
			}
		}
	}
	return out
}

// replaces names a step that keeps one row per key in a table, when no step
// adds rows to it in another way; dates in the key make a row per moment.
func (r *run) replaces(table string, dates []string, flows []store.WorkflowSummary) (step, key string) {
	for _, w := range flows {
		wf, err := r.a.store.Workflow(r.ctx, r.wsID, w.ID)
		if err != nil {
			continue
		}
		for _, n := range wf.Graph.Nodes {
			if !writesTo(n, table) || n.Disabled || n.Type != "table.insert" && n.Type != "table.upsert" {
				continue
			}
			keys := splitNames(n.Params["key"])
			if n.Type == "table.insert" || slices.ContainsFunc(keys, func(k string) bool { return slices.Contains(dates, k) }) {
				return "", ""
			}
			step, key = n.Name, strings.Join(keys, ", ")
		}
	}
	return step, key
}

// dataBlocks are the blocks that show what a table holds.
var dataBlocks = []string{"stat", "gauge", "chart", "table", "list"}

// opensEmpty finds the pages whose filter starts at a period without a row in
// the table they show: whoever opens one sees nothing and takes it for broken.
func (r *run) opensEmpty(a domain.App) []string {
	st, err := r.tables()
	if err != nil {
		return nil
	}
	now := time.Now()
	if loc, ok := r.zone(); ok {
		now = now.In(loc)
	}
	var out []string
	for _, p := range a.Pages {
		var looked []string
		for _, b := range p.AllBlocks() {
			name, _ := b.Props["table"].(string)
			if !slices.Contains(dataBlocks, b.Type) || slices.Contains(looked, name) {
				continue
			}
			looked = append(looked, name)
			t, err := st.GetTable(r.ctx, r.wsID, strings.TrimSpace(name))
			if err != nil || t.Rows == 0 {
				continue
			}
			for _, f := range p.Filters {
				from, starts := domain.PeriodStart(f.Default, now)
				if f.Kind != "period" || !starts {
					continue
				}
				recent := userdata.Filter{Column: f.Column, Op: "gte", Value: from.Format(time.RFC3339)}
				if _, n, err := st.Select(r.ctx, r.wsID, t.Name, userdata.Query{Where: []userdata.Filter{recent}, Limit: 1}); err != nil || n > 0 {
					continue // a table without this column is not narrowed by the filter
				}
				newest := "none has one"
				if last, _, err := st.Select(r.ctx, r.wsID, t.Name, userdata.Query{Sort: []userdata.Sort{{Column: f.Column, Desc: true}}, Limit: 1}); err == nil && len(last) == 1 && last[0][f.Column] != nil {
					newest = "the newest is " + fmt.Sprint(last[0][f.Column])
				}
				out = append(out, fmt.Sprintf("page %q shows nothing when it is opened: it starts at the period %q, and no row of the table %s has a %s in it (%d rows; %s). Whoever opens it takes it for broken: let it start at a longer period, with the newest first, unless the person wants to see only that one",
					p.Title, f.Default, t.Name, f.Column, t.Rows, newest))
			}
		}
	}
	return out
}

func blockTrouble(a domain.App, tables []userdata.Table, flows []store.WorkflowSummary) []string {
	text := func(b domain.AppBlock, k string) string {
		s, _ := b.Props[k].(string)
		return strings.TrimSpace(s)
	}
	filled := map[string]bool{} // tables a form of this app fills: made on the first answer
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			if t := text(b, "table"); b.Type == "form" && t != "" {
				filled[strings.ToLower(t)] = true
			}
		}
	}
	var out []string
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			say := func(format string, args ...any) {
				out = append(out, fmt.Sprintf("page %q, %s block: ", p.Title, b.Type)+fmt.Sprintf(format, args...))
			}
			if b.Type == "form" || b.Type == "button" {
				wf := text(b, "workflow")
				if b.Type == "form" && wf == "" && text(b, "table") == "" {
					say("it sends its answers nowhere; give it a table or a workflow")
				}
				if b.Type == "button" && wf == "" && text(b, "link") == "" {
					say("it does nothing; give it a link or a workflow")
				}
				for _, name := range withoutAnswers(b) {
					say("the choice %q offers no answers, so nobody can fill it in; give it options: [\"…\", \"…\"], or another type", name)
				}
				if wf != "" {
					if why := cannotCall(wf, flows); why != "" {
						say("%s", why)
					}
				}
				continue
			}
			name := text(b, "table")
			if name == "" {
				if slices.Contains(dataBlocks, b.Type) {
					say("it names no table, so it shows nothing")
				}
				continue
			}
			i := slices.IndexFunc(tables, func(t userdata.Table) bool { return strings.EqualFold(t.Name, name) })
			if i < 0 {
				if !filled[strings.ToLower(name)] {
					say("there is no table %q; make it, or run the workflow that fills it", name)
				}
				continue
			}
			var cols []string
			for _, c := range append(slices.Clone(rowFields), names(tables[i].Columns)...) {
				cols = append(cols, strings.ToLower(c))
			}
			for _, c := range blockColumns(b) {
				if !slices.Contains(cols, strings.ToLower(c)) {
					say("the table %s has no column %q (it has: %s)", name, c, strings.Join(cols[len(rowFields):], ", "))
				}
			}
			if (b.Type == "table" || b.Type == "list") && a.Access == domain.AppPublic && filled[strings.ToLower(name)] {
				say("anyone who opens this app reads what everybody sent through its form (the table %s); show it in another app, for members only", name)
			}
		}
	}
	return out
}

// withoutAnswers are the choice fields of a form that offer nothing to choose.
func withoutAnswers(b domain.AppBlock) []string {
	var out []string
	fields, _ := b.Props["fields"].([]any)
	for _, f := range fields {
		m, ok := f.(map[string]any)
		if !ok || m["type"] != "select" || len(core.Choices(m["options"])) > 0 {
			continue
		}
		name, _ := m["label"].(string)
		if name == "" {
			name, _ = m["column"].(string)
		}
		out = append(out, name)
	}
	return out
}

func names(cols []userdata.Column) []string {
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		out = append(out, c.Name)
	}
	return out
}

// blockColumns are the columns a block reads.
func blockColumns(b domain.AppBlock) []string {
	var out []string
	add := func(keys ...string) {
		for _, k := range keys {
			if s, _ := b.Props[k].(string); strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	switch b.Type {
	case "stat", "gauge":
		if b.Props["op"] != "count" && b.Props["op"] != "" && b.Props["op"] != nil {
			add("column")
		}
	case "chart":
		add("x", "y", "series")
	case "table":
		for _, c := range b.ShownColumns() {
			out = append(out, c.Column)
		}
		add("sort")
	case "list":
		add("titleColumn", "subtitle", "meta", "sort")
	case "video":
		add("column", "titleColumn")
	}
	where, _ := b.Props["where"].([]any)
	for _, w := range where {
		if m, ok := w.(map[string]any); ok {
			if c, _ := m["column"].(string); c != "" {
				out = append(out, c)
			}
		}
	}
	return out
}

// cannotCall says why a form or a button cannot run a workflow; "" when it can.
func cannotCall(id string, flows []store.WorkflowSummary) string {
	i := slices.IndexFunc(flows, func(w store.WorkflowSummary) bool { return w.ID == id })
	switch {
	case i < 0:
		return fmt.Sprintf("there is no workflow named %q (list_workflows has them)", id)
	case !slices.Contains(flows[i].NodeTypes, "trigger.called"):
		return fmt.Sprintf("the workflow %q cannot be called: it needs to start with trigger.called", flows[i].Name)
	case flows[i].PublishedVersionID == nil:
		return fmt.Sprintf("the workflow %q is not published yet: it answers only after the user publishes it", flows[i].Name)
	}
	return ""
}
