package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

func TestTableTrouble(t *testing.T) {
	tables := []userdata.Table{{Name: "sales", Columns: []userdata.Column{{Name: "date"}, {Name: "seller"}, {Name: "value"}}}, {Name: "closing"}}
	st := func(name, typ string, params map[string]any) domain.Node {
		return domain.Node{ID: name, Name: name, Type: typ, Params: params}
	}
	pairs := func(names ...string) []any {
		var out []any
		for _, n := range names {
			out = append(out, map[string]any{"name": n, "value": "{{ $json." + n + " }}"})
		}
		return out
	}
	where := func(cols ...string) []any {
		var out []any
		for _, c := range cols {
			out = append(out, map[string]any{"column": c, "op": "eq", "value": 1.0})
		}
		return out
	}
	for _, c := range []struct {
		name  string
		steps []domain.Node
		want  string // "" for nothing
	}{
		{"what is there", []domain.Node{st("Sum", "table.query", map[string]any{"table": "Sales", "operation": "sum", "column": "value", "groupBy": "Seller", "filters": where("created_at")})}, ""},
		{"a column written otherwise", []domain.Node{st("Sum", "table.query", map[string]any{"table": "sales", "operation": "sum", "column": "price"})},
			`"Sum": the table "sales" has no column "price" (it has: id, created_at, updated_at, date, seller, value)`},
		{"a filter", []domain.Node{st("Drop", "table.delete", map[string]any{"table": "sales", "filters": where("sellers")})}, `has no column "sellers"`},
		{"an order", []domain.Node{st("Read", "table.query", map[string]any{"table": "sales", "sort": "-total"})}, `has no column "total"`},
		{"no such table", []domain.Node{st("Read", "table.query", map[string]any{"table": "sale"})},
			`"Read" uses the table "sale", which does not exist (the tables are: sales, closing): create it, or use one there is`},
		{"a table the workflow makes", []domain.Node{
			st("Save", "table.insert", map[string]any{"table": "orders", "values": pairs("item", "state")}),
			st("Read", "table.query", map[string]any{"table": "orders", "filters": where("state")}),
			st("Bad", "table.query", map[string]any{"table": "orders", "filters": where("status")})},
			`"Bad": the table "orders" has no column "status" (it has: id, created_at, updated_at, item, state)`},
		{"every field of the item", []domain.Node{
			st("Save", "table.insert", map[string]any{"table": "orders"}),
			st("Read", "table.query", map[string]any{"table": "orders", "filters": where("anything")})}, ""},
		{"a table chosen when it runs", []domain.Node{st("Read", "table.query", map[string]any{"table": "{{ $json.t }}"})}, ""},
		{"a step that is off", []domain.Node{{Name: "Read", Type: "table.query", Disabled: true, Params: map[string]any{"table": "none"}}}, ""},
		{"a key that is not stored", []domain.Node{st("Save", "table.upsert", map[string]any{"table": "news", "key": "link", "values": pairs("title")})},
			`"Save": the key column "link" is not among its values, so it cannot tell which row to change`},
		{"a step that must not make it", []domain.Node{st("Save", "table.insert", map[string]any{"table": "news", "createTable": false})}, `the table "news", which does not exist`},
	} {
		got := strings.Join(tableTrouble(domain.Graph{Nodes: c.steps}, tables), "\n")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) || strings.Count(got, "\n") > 0 && c.name != "a key that is not stored" {
			t.Errorf("%s: said %q, want %q", c.name, got, c.want)
		}
	}
	if got := tableTrouble(domain.Graph{Nodes: []domain.Node{st("Read", "table.query", map[string]any{"table": "x"})}}, nil); len(got) != 1 || !strings.Contains(got[0], "there are no tables yet") {
		t.Errorf("no tables: %q", got)
	}
}
