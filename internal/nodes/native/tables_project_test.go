package native

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/userdata"
)

// tableCtx is a fakeCtx that runs inside a workflow of a project and has
// the workspace's tables.
type tableCtx struct {
	fakeCtx
	data    *userdata.Store
	project string
	said    []string // what the step logged
}

func (c *tableCtx) Log(format string, args ...any) {
	c.said = append(c.said, fmt.Sprintf(format, args...))
}

func (c *tableCtx) Tables() (*userdata.Store, error) { return c.data, nil }
func (c *tableCtx) ProjectID() string                { return c.project }

// A table a step creates on its first run goes into the project of the
// workflow that writes it; an existing table stays where it is.
func TestTableStepCreatesTheTableInTheWorkflowsProject(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	for _, n := range []nodes.Node{tableInsert(), tableUpsert()} {
		name := map[string]string{"table.insert": "sales", "table.upsert": "rates"}[n.Descriptor().Type]
		c := &tableCtx{fakeCtx: fakeCtx{desc: n.Descriptor(), params: map[string]any{"table": name, "key": "coin"},
			in: []domain.Item{{"coin": "usd", "price": 5.1}}}, data: data, project: "p-billing"}
		if _, err := n.Execute(c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tb, err := data.GetTable(context.Background(), "ws", name)
		if err != nil || tb.ProjectID != "p-billing" {
			t.Fatalf("%s: %+v %v", name, tb, err)
		}
		// A second run from a workflow of another project leaves it there.
		c.project = "p-other"
		if _, err := n.Execute(c); err != nil {
			t.Fatal(err)
		}
		if tb, _ := data.GetTable(context.Background(), "ws", name); tb.ProjectID != "p-billing" {
			t.Fatalf("%s moved: %+v", name, tb)
		}
	}
}

// Rows without their key are refused before anything is made: the error says
// what the row has, and no table with the wrong columns is left behind.
func TestUpsertWithoutTheKeyMakesNoTable(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	n := tableUpsert()
	c := &tableCtx{fakeCtx: fakeCtx{desc: n.Descriptor(), params: map[string]any{"table": "news", "key": "link"},
		in: []domain.Item{{"title": "One", "address": "https://example.com/1"}}}, data: data, project: "p"}
	_, err := n.Execute(c)
	if err == nil || !strings.Contains(err.Error(), `no value for the key column "link" (it has: address, title)`) {
		t.Fatalf("error: %v", err)
	}
	if _, err := data.GetTable(context.Background(), "ws", "news"); !errors.Is(err, userdata.ErrNotFound) {
		t.Fatalf("a table was made: %v", err)
	}
	c.in = []domain.Item{{"title": "One", "link": "https://example.com/1"}}
	if _, err := n.Execute(c); err != nil {
		t.Fatal(err)
	}
	if tb, err := data.GetTable(context.Background(), "ws", "news"); err != nil || len(tb.Columns) != 2 {
		t.Fatalf("%+v %v", tb, err)
	}
}

// "is one of" takes the values as a list or typed with commas.
func TestQueryForOneOfSeveralValues(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	add := tableInsert()
	if _, err := add.Execute(&tableCtx{fakeCtx: fakeCtx{desc: add.Descriptor(), params: map[string]any{"table": "orders"},
		in: []domain.Item{{"state": "new"}, {"state": "paid"}, {"state": "sent"}}}, data: data}); err != nil {
		t.Fatal(err)
	}
	read := tableQuery()
	for _, v := range []any{"new, sent", []any{"new", "sent"}} {
		res, err := read.Execute(&tableCtx{fakeCtx: fakeCtx{desc: read.Descriptor(), in: []domain.Item{{}}, params: map[string]any{"table": "orders",
			"filters": []any{map[string]any{"column": "state", "op": "in", "value": v}}}}, data: data})
		if err != nil {
			t.Fatal(err)
		}
		if len(res["main"]) != 2 {
			t.Errorf("%v: %v", v, res["main"])
		}
	}
}

// An item goes into a table whatever its fields are called, as answers of a
// form and of an API come: a name no column can have is adapted, everywhere the
// step names a column, and a field with nothing in it waits for its first value.
func TestAnyFieldBecomesAColumn(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	run := func(n nodes.Node, params map[string]any, in ...domain.Item) (nodes.Result, error) {
		params["table"] = "orders"
		return n.Execute(&tableCtx{fakeCtx: fakeCtx{desc: n.Descriptor(), params: params, in: in}, data: data})
	}
	must := func(n nodes.Node, params map[string]any, in ...domain.Item) []domain.Item {
		t.Helper()
		out, err := run(n, params, in...)
		if err != nil {
			t.Fatal(err)
		}
		return out["main"]
	}
	must(tableInsert(), map[string]any{}, domain.Item{"userId": 7, "Valor total": 12.5, "submittedAt": "2026-03-01T10:00:00Z", "phone": nil})
	must(tableUpsert(), map[string]any{"key": "userId"}, domain.Item{"userId": 7, "Valor total": 20, "phone": nil, "faxNumber": nil})
	must(tableUpsert(), map[string]any{"key": "userId"}, domain.Item{"userId": 8, "Valor total": 1, "phone": "555"})
	got := must(tableQuery(), map[string]any{"filters": []any{map[string]any{"column": "Valor total", "op": "gt", "value": 15}}, "sort": "userId"}, domain.Item{})
	if len(got) != 1 || fmt.Sprintln(got[0]["userid"], got[0]["valor_total"], got[0]["submittedat"]) != "7 20 2026-03-01T10:00:00Z\n" {
		t.Errorf("the rows: %v", got)
	}
	if sum := must(tableQuery(), map[string]any{"operation": "sum", "column": "Valor total"}, domain.Item{}); fmt.Sprint(sum[0]["value"]) != "21" {
		t.Errorf("the sum: %v", sum)
	}
	set := []any{map[string]any{"name": "Valor total", "value": 3}}
	if n := must(tableUpdate(), map[string]any{"values": set, "filters": []any{map[string]any{"column": "userId", "op": "eq", "value": 8}}}, domain.Item{}); n[0]["updated"] != int64(1) {
		t.Errorf("changed %v", n)
	}
	for want, in := range map[string]domain.Item{
		`the fields "userId" and "userid" would both be the column "userid"`: {"userId": 1, "userid": 2},
		`has no column "_id"`: {"_id": "5f"}, // the row has an id of its own
	} {
		if _, err := run(tableInsert(), map[string]any{}, in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", in, err)
		}
	}
	if _, err := run(tableUpdate(), map[string]any{"all": true, "values": []any{map[string]any{"name": "fone", "value": nil}}}, domain.Item{}); err == nil {
		t.Error("emptying a column that is not there said nothing")
	}
}

// A question that finds no row says how many there are and what its conditions
// came to; one that finds some says nothing.
func TestAQueryThatFindsNothingSaysWhy(t *testing.T) {
	data := userdata.New(t.TempDir())
	defer data.Close()
	ask := func(params map[string]any) string {
		t.Helper()
		n := tableQuery()
		params["table"] = "sales"
		c := &tableCtx{fakeCtx: fakeCtx{desc: n.Descriptor(), in: []domain.Item{{}}, params: params}, data: data}
		if _, err := n.Execute(c); err != nil {
			t.Fatal(err)
		}
		return strings.Join(c.said, "\n")
	}
	if _, err := data.CreateTable(context.Background(), "ws", "sales", []userdata.Column{{Name: "day", Type: userdata.Date}, {Name: "value", Type: userdata.Number}, {Name: "seller", Type: userdata.Text}}); err != nil {
		t.Fatal(err)
	}
	where := func(cs ...any) []any {
		var out []any
		for i := 0; i < len(cs); i += 3 {
			out = append(out, map[string]any{"column": cs[i], "op": cs[i+1], "value": cs[i+2]})
		}
		return out
	}
	if got := ask(map[string]any{"filters": where("value", "gt", 1)}); got != "the table sales has no rows" {
		t.Errorf("an empty table: %q", got)
	}
	if _, err := data.Insert(context.Background(), "ws", "sales", []map[string]any{{"day": "2026-11-10", "value": 10, "seller": "Ana"}, {"day": "2026-11-20", "value": 0, "seller": "Bia"}}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		params map[string]any
		want   string
	}{
		"rows": {map[string]any{"filters": where("day", "gte", "2026-12-01", "seller", "eq", "Ana")}, "0 of 2 rows: day ≥ 2026-12-01 and seller = Ana"},
		"a period with no day in it": {map[string]any{"operation": "sum", "column": "value", "filters": where("day", "gte", "2026-12-01", "day", "lt", "2026-11-30")},
			"0 of 2 rows: day ≥ 2026-12-01 and day < 2026-11-30: no row can be all of that"},
		"a count":        {map[string]any{"operation": "count", "filters": where("seller", "notEmpty", "", "seller", "contains", strings.Repeat("x", 80))}, "0 of 2 rows: seller notEmpty and seller contains " + strings.Repeat("x", 60) + "…"},
		"groups":         {map[string]any{"operation": "count", "groupBy": "seller", "filters": where("value", "gt", 99)}, "0 of 2 rows: value > 99"},
		"some rows":      {map[string]any{"filters": where("seller", "eq", "Ana")}, ""},
		"a sum of 0":     {map[string]any{"operation": "sum", "column": "value", "filters": where("seller", "eq", "Bia")}, ""},
		"one group of 0": {map[string]any{"operation": "sum", "column": "value", "groupBy": "seller", "filters": where("seller", "eq", "Bia")}, ""},
	} {
		if got := ask(c.params); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
