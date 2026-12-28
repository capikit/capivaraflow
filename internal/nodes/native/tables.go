package native

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/userdata"
)

// Table steps read and write the workspace's own data (see package userdata):
// rows a workflow keeps between runs and apps show.

var filterOps = []nodes.Option{
	{Value: "eq", Label: "is"}, {Value: "ne", Label: "is not"},
	{Value: "gt", Label: "greater than"}, {Value: "gte", Label: "at least"},
	{Value: "lt", Label: "less than"}, {Value: "lte", Label: "at most"},
	{Value: "contains", Label: "contains"}, {Value: "startsWith", Label: "starts with"},
	{Value: "in", Label: "is one of"},
	{Value: "empty", Label: "is empty"}, {Value: "notEmpty", Label: "is not empty"},
}

func tableParam() nodes.ParamSpec {
	return nodes.ParamSpec{Name: "table", Label: "Table", Type: nodes.TTable, Required: true, NoExpr: true,
		Description: "A table of this workspace's data (the Data page)."}
}

func filtersParam(label string) nodes.ParamSpec {
	return nodes.ParamSpec{Name: "filters", Label: label, Type: nodes.TCollection, Fields: []nodes.ParamSpec{
		{Name: "column", Label: "Column", Type: nodes.TString},
		{Name: "op", Label: "Condition", Type: nodes.TOptions, Default: "eq", Options: filterOps},
		{Name: "value", Label: "Value", Type: nodes.TString},
	}}
}

func valuesParam() nodes.ParamSpec {
	return nodes.ParamSpec{Name: "values", Label: "Columns", Type: nodes.TKeyValue,
		Description: "Column and value for each row. Empty: every field of the item."}
}

func tablesOf(c nodes.Context) (*userdata.Store, string, error) {
	s, err := c.Tables()
	if err != nil {
		return nil, "", err
	}
	name := strings.TrimSpace(str(c.Raw("table")))
	if name == "" {
		return nil, "", errors.New("choose a table")
	}
	return s, name, nil
}

// rowOf is a row of these fields, under names columns can have. Two fields
// that would share a column are an error: one of them would be lost.
func rowOf(fields map[string]any) (map[string]any, error) {
	r, from := make(map[string]any, len(fields)), map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		col := userdata.ColumnFor(k)
		if other, taken := from[col]; taken {
			return nil, fmt.Errorf("the fields %q and %q would both be the column %q: choose the columns in \"values\"", other, k, col)
		}
		from[col], r[col] = k, fields[k]
	}
	return r, nil
}

// rowsFrom builds one row per input item: the mapped columns, or the whole item.
func rowsFrom(c nodes.Context) ([]map[string]any, error) {
	in := c.Input()
	if len(in) == 0 {
		in = []domain.Item{{}}
	}
	mapped := false
	if raw, ok := c.Raw("values").([]any); ok && len(raw) > 0 {
		mapped = true
	}
	out := make([]map[string]any, 0, len(in))
	for i, it := range in {
		fields := map[string]any(it)
		if mapped {
			var err error
			if fields, err = valuesOf(c, i); err != nil {
				return nil, err
			}
		}
		r, err := rowOf(fields)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// valuesOf are the columns the step sets and their values for an item.
func valuesOf(c nodes.Context, i int) (map[string]any, error) {
	list, err := collection(c, "values", i)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, kv := range list {
		if k := strings.TrimSpace(str(kv["name"])); k != "" {
			out[k] = kv["value"]
		}
	}
	return out, nil
}

// columnParam is the column a setting names.
func columnParam(c nodes.Context, name string) string { return userdata.ColumnFor(str(c.Raw(name))) }

func filtersFrom(c nodes.Context, i int) ([]userdata.Filter, error) {
	list, err := collection(c, "filters", i)
	if err != nil {
		return nil, err
	}
	var out []userdata.Filter
	for _, f := range list {
		col := strings.TrimSpace(str(f["column"]))
		if col == "" {
			continue
		}
		op := str(f["op"])
		if op == "" {
			op = "eq"
		}
		v := f["value"]
		if s, ok := v.(string); ok && op == "in" { // typed as "new, paid"
			list := []any{}
			for _, x := range strings.Split(s, ",") {
				if x = strings.TrimSpace(x); x != "" {
					list = append(list, x)
				}
			}
			v = list
		}
		out = append(out, userdata.Filter{Column: userdata.ColumnFor(col), Op: op, Value: v})
	}
	return out, nil
}

// signs are the conditions as a log shows them.
var signs = map[string]string{"eq": "=", "ne": "≠", "gt": ">", "gte": "≥", "lt": "<", "lte": "≤"}

// logNone says why a question to a table found no row: how many there are,
// and what the conditions came to once their expressions were worked out. A
// month that ends before it begins looks right until its dates are seen.
func logNone(c nodes.Context, s *userdata.Store, table string, where []userdata.Filter) {
	t, err := s.GetTable(c.Ctx(), c.WorkspaceID(), table)
	if err != nil {
		return
	}
	// A sum of 0 may be of rows that are there.
	n, err := s.Aggregate(c.Ctx(), c.WorkspaceID(), table, "count", "", "", where)
	if err != nil || len(n) != 1 || fmt.Sprint(n[0]["value"]) != "0" {
		return
	}
	if t.Rows == 0 || len(where) == 0 {
		c.Log("the table %s has no rows", table)
		return
	}
	var said []string
	for _, f := range where {
		op := f.Op
		if sign, ok := signs[op]; ok {
			op = sign
		}
		value := []rune(strings.TrimSpace(fmt.Sprint(f.Value)))
		if len(value) > 60 {
			value = append(value[:60], '…')
		}
		if f.Op == "empty" || f.Op == "notEmpty" {
			value = nil
		}
		said = append(said, strings.TrimSpace(f.Column+" "+op+" "+string(value)))
	}
	never := ""
	if userdata.Impossible(where) {
		never = ": no row can be all of that"
	}
	c.Log("0 of %d rows: %s%s", t.Rows, strings.Join(said, " and "), never)
}

func rowItems(rows []userdata.Row) []domain.Item {
	out := make([]domain.Item, len(rows))
	for i, r := range rows {
		out[i] = domain.Item(r)
	}
	return out
}

func tableInsert() nodes.Node {
	return define(nodes.Descriptor{
		Type: "table.insert", DisplayName: "Add rows", Category: "data", Layer: "data", Icon: "table", Risk: nodes.RiskWrite,
		Description: "Adds each item as a row of a table.",
		Params: []nodes.ParamSpec{tableParam(), valuesParam(),
			{Name: "createTable", Advanced: true, Label: "Create the table if missing", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "addColumns", Advanced: true, Label: "Add missing columns", Type: nodes.TBoolean, Default: true, NoExpr: true,
				Description: "New fields become columns, typed from their values."},
		},
		AgentHints: `Stores data between runs, for apps and later steps. Each input item becomes a row; with "values" empty the item's fields are the columns (a name a column cannot have is adapted: submittedAt is submittedat). Outputs the stored rows (with id, created_at, updated_at). It is what a history needs (a rate every hour, for a chart over time); use table.upsert to keep one row per key instead of adding a row every run. Example: {"table":"rates","values":[{"name":"dolar","value":"{{ $json.USDBRL.bid }}"}]} (values are expressions inside {{ }}; without the braces the text is stored as is).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		s, name, err := tablesOf(c)
		if err != nil {
			return nil, err
		}
		rows, err := rowsFrom(c)
		if err != nil {
			return nil, err
		}
		create, _ := c.Bool("createTable", 0)
		add, _ := c.Bool("addColumns", 0)
		if _, err := s.EnsureTableAt(c.Ctx(), c.WorkspaceID(), name, rows, create, add, userdata.Place{ProjectID: c.ProjectID()}); err != nil {
			return nil, err
		}
		got, err := s.Insert(c.Ctx(), c.WorkspaceID(), name, rows)
		if err != nil {
			return nil, err
		}
		c.Log("added %d rows to %s", len(got), name)
		return nodes.Main(rowItems(got)), nil
	})
}

func tableUpsert() nodes.Node {
	return define(nodes.Descriptor{
		Type: "table.upsert", DisplayName: "Add or update rows", Category: "data", Layer: "data", Icon: "table", Risk: nodes.RiskWrite,
		Description: "Updates the row with the same key, or adds it when there is none.",
		Params: []nodes.ParamSpec{tableParam(),
			{Name: "key", Label: "Key columns", Type: nodes.TString, Required: true, NoExpr: true, Placeholder: "currency",
				Description: "Columns that identify a row, separated by commas."},
			valuesParam(),
			{Name: "createTable", Advanced: true, Label: "Create the table if missing", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "addColumns", Advanced: true, Label: "Add missing columns", Type: nodes.TBoolean, Default: true, NoExpr: true},
		},
		AgentHints: `Keeps one row per key: key "currency" keeps only the latest rate of each currency, so a chart over time has a single point (for a history use table.insert, or put the day in the key: "currency, day"). Outputs each row with "_action": inserted | updated | unchanged.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		s, name, err := tablesOf(c)
		if err != nil {
			return nil, err
		}
		var key []string
		for _, k := range strings.Split(str(c.Raw("key")), ",") {
			if k = userdata.ColumnFor(k); k != "" {
				key = append(key, k)
			}
		}
		rows, err := rowsFrom(c)
		if err != nil {
			return nil, err
		}
		if err := userdata.CheckKey(key, rows); err != nil {
			return nil, err
		}
		create, _ := c.Bool("createTable", 0)
		add, _ := c.Bool("addColumns", 0)
		if _, err := s.EnsureTableAt(c.Ctx(), c.WorkspaceID(), name, rows, create, add, userdata.Place{ProjectID: c.ProjectID()}); err != nil {
			return nil, err
		}
		res, err := s.Upsert(c.Ctx(), c.WorkspaceID(), name, key, rows)
		if err != nil {
			return nil, err
		}
		out := make([]domain.Item, len(res))
		for i, r := range res {
			it := domain.Item(r.Row)
			it["_action"] = r.Action
			out[i] = it
		}
		return nodes.Main(out), nil
	})
}

func tableQuery() nodes.Node {
	ops := []nodes.Option{{Value: "rows", Label: "Rows"}, {Value: "count", Label: "Count"}, {Value: "sum", Label: "Sum"},
		{Value: "avg", Label: "Average"}, {Value: "min", Label: "Smallest"}, {Value: "max", Label: "Largest"}}
	return define(nodes.Descriptor{
		Type: "table.query", DisplayName: "Read rows", Category: "data", Layer: "data", Icon: "table", Risk: nodes.RiskRead,
		Description: "Reads rows of a table, or counts and sums them.",
		Params: []nodes.ParamSpec{tableParam(),
			{Name: "operation", Label: "Get", Type: nodes.TOptions, Default: "rows", NoExpr: true, Options: ops},
			filtersParam("Only rows where"),
			{Name: "column", Label: "Of column", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"operation": {"sum", "avg", "min", "max"}}},
			{Name: "groupBy", Label: "Per value of", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"operation": {"count", "sum", "avg", "min", "max"}},
				Description: "Optional: one result per value of this column."},
			{Name: "sort", Label: "Sort by", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"operation": {"rows"}}},
			{Name: "desc", Label: "Largest first", Type: nodes.TBoolean, NoExpr: true, ShowIf: map[string][]string{"operation": {"rows"}}},
			{Name: "limit", Label: "At most", Type: nodes.TNumber, Default: 100, ShowIf: map[string][]string{"operation": {"rows"}}},
			{Name: "perItem", Advanced: true, Label: "Once per input item", Type: nodes.TBoolean, NoExpr: true,
				Description: "Off: one query, with the first item's values in the conditions."},
			{Name: "output", Advanced: true, Label: "Give the rows as", Type: nodes.TOptions, Default: "items", NoExpr: true, ShowIf: map[string][]string{"operation": {"rows"}},
				Options:     []nodes.Option{{Value: "items", Label: "One item per row"}, {Value: "list", Label: "One item with the list"}},
				Description: "With one item per row, the steps after this one do not run when no row is found. The list always gives one item, also when it is empty."},
		},
		AgentHints: `With output "list" the step always gives ONE item {"rows":[...],"count":n}, also when nothing matches: use it when the next steps must run even with no row (a chat history that may be empty: {{ $json.rows.map(r => r.role + ": " + r.content).join("\n") }}). Otherwise: Outputs one item per row (operation rows), and with no row the steps after it do not run; or {"value"} / one {"group","value"} per group for count/sum/avg/min/max. Filter values may use expressions. For a period, filter the date: the last 7 days {"column":"created_at","op":"gte","value":"{{ $h.addDays($now, -7) }}"}; today, this week or this month {"column":"created_at","op":"gte","value":"{{ $h.startOf($now, \"month\", \"America/Sao_Paulo\") }}"} (day | week | month | year, the user's time zone); last month is two conditions, up to but not including the start of this one: {"column":"date","op":"gte","value":"{{ $h.startOf($h.addDays($h.startOf($now, \"month\", \"America/Sao_Paulo\"), -1), \"month\", \"America/Sao_Paulo\") }}"} and {"column":"date","op":"lt","value":"{{ $h.startOf($now, \"month\", \"America/Sao_Paulo\") }}"}. Runs once (perItem off, the default) or once per input item (perItem on, e.g. a lookup per item).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		s, name, err := tablesOf(c)
		if err != nil {
			return nil, err
		}
		op := str(c.Raw("operation"))
		if op == "" {
			op = "rows"
		}
		each, _ := c.Bool("perItem", 0)
		run := func(i int, _ domain.Item) ([]domain.Item, error) {
			where, err := filtersFrom(c, i)
			if err != nil {
				return nil, err
			}
			if op != "rows" {
				res, err := s.Aggregate(c.Ctx(), c.WorkspaceID(), name, op, columnParam(c, "column"), columnParam(c, "groupBy"), where)
				if err != nil {
					return nil, err
				}
				if len(res) == 0 || len(res) == 1 && res[0]["group"] == nil && (res[0]["value"] == nil || fmt.Sprint(res[0]["value"]) == "0") {
					logNone(c, s, name, where)
				}
				items := make([]domain.Item, len(res))
				for k, r := range res {
					items[k] = domain.Item(r)
				}
				return items, nil
			}
			q := userdata.Query{Where: where, Limit: intParam(c, "limit", 100)}
			if col := columnParam(c, "sort"); col != "" {
				desc, _ := c.Bool("desc", i)
				q.Sort = []userdata.Sort{{Column: col, Desc: desc}}
			}
			rows, _, err := s.Select(c.Ctx(), c.WorkspaceID(), name, q)
			if err != nil {
				return nil, err
			}
			if len(rows) == 0 {
				logNone(c, s, name, where)
			}
			return rowItems(rows), nil
		}
		var out []domain.Item
		if each {
			out, err = perItem(c, 1, run)
		} else {
			out, err = run(0, nil)
			for _, row := range out {
				nodes.From(c, row) // one question for all of the input
			}
		}
		if err != nil {
			return nil, err
		}
		if op == "rows" && str(c.Raw("output")) == "list" {
			rows := make([]any, len(out))
			for i, r := range out {
				rows[i] = map[string]any(r)
			}
			return nodes.Main([]domain.Item{{"rows": rows, "count": len(rows)}}), nil
		}
		return nodes.Main(out), nil
	})
}

func tableUpdate() nodes.Node {
	return define(nodes.Descriptor{
		Type: "table.update", DisplayName: "Change rows", Category: "data", Layer: "data", Icon: "table", Risk: nodes.RiskWrite,
		Description: "Sets columns on the rows that match.",
		Params: []nodes.ParamSpec{tableParam(), filtersParam("Rows where"),
			{Name: "values", Label: "Set", Type: nodes.TKeyValue, Required: true},
			{Name: "all", Label: "Change every row when there is no condition", Type: nodes.TBoolean, NoExpr: true,
				Description: "Says on purpose that a step without conditions changes the whole table."}},
		AgentHints: `Runs once per input item; outputs {"updated": n}. Without filters it changes every row, so give "filters" (usually [{"column":"id","op":"eq","value":"{{ $json.id }}"}]) or turn "all" on.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		s, name, err := tablesOf(c)
		if err != nil {
			return nil, err
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			where, err := filtersFrom(c, i)
			if err != nil {
				return nil, err
			}
			fields, err := valuesOf(c, i)
			if err != nil {
				return nil, err
			}
			vals, err := rowOf(fields)
			if err != nil {
				return nil, err
			}
			n, err := s.UpdateWhere(c.Ctx(), c.WorkspaceID(), name, where, vals)
			if err != nil {
				return nil, err
			}
			return []domain.Item{{"updated": n}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func tableDelete() nodes.Node {
	return define(nodes.Descriptor{
		Type: "table.delete", DisplayName: "Remove rows", Category: "data", Layer: "data", Icon: "table", Risk: nodes.RiskDestructive,
		Description: "Removes the rows that match.",
		Params: []nodes.ParamSpec{tableParam(), filtersParam("Rows where"),
			{Name: "all", Label: "Remove every row when there is no condition", Type: nodes.TBoolean, NoExpr: true}},
		AgentHints: `Runs once per input item; outputs {"deleted": n}. Refuses to run without conditions unless "all" is on.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		s, name, err := tablesOf(c)
		if err != nil {
			return nil, err
		}
		all, _ := c.Bool("all", 0)
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			where, err := filtersFrom(c, i)
			if err != nil {
				return nil, err
			}
			n, err := s.Delete(c.Ctx(), c.WorkspaceID(), name, where, all)
			if err != nil {
				return nil, err
			}
			c.Audit("table.rows.delete", name, map[string]any{"deleted": n})
			return []domain.Item{{"deleted": n}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func tableNodes() []nodes.Node {
	return []nodes.Node{tableInsert(), tableUpsert(), tableQuery(), tableUpdate(), tableDelete()}
}
