package userdata

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTablesAndRows(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	const ws = "ws1"
	if _, err := s.CreateTable(ctx, ws, "quotes", []Column{{"currency", Text}, {"rate", Number}, {"live", Boolean}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTable(ctx, ws, "quotes", nil); err == nil {
		t.Fatal("duplicate table accepted")
	}
	rows, err := s.Insert(ctx, ws, "quotes", []map[string]any{
		{"currency": "USD", "rate": "5,41", "live": true},
		{"currency": "EUR", "rate": 6.2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["rate"] != 5.41 || rows[0]["live"] != true || rows[1]["id"] != int64(2) {
		t.Fatalf("rows: %v", rows)
	}
	if _, err := s.Insert(ctx, ws, "quotes", []map[string]any{{"curency": "X"}}); err == nil {
		t.Fatal("unknown column accepted")
	}
	res, err := s.Upsert(ctx, ws, "quotes", []string{"currency"}, []map[string]any{{"currency": "USD", "rate": 5.5}, {"currency": "GBP", "rate": 7}, {"currency": "EUR", "rate": 6.2}})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Action != "updated" || res[1].Action != "inserted" || res[2].Action != "unchanged" {
		t.Fatalf("upsert: %+v", res)
	}
	got, total, err := s.Select(ctx, ws, "quotes", Query{Where: []Filter{{Column: "rate", Op: "gt", Value: 6}}, Sort: []Sort{{Column: "rate", Desc: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || got[0]["currency"] != "GBP" {
		t.Fatalf("select: %d %v", total, got)
	}
	agg, err := s.Aggregate(ctx, ws, "quotes", "max", "rate", "", nil)
	if err != nil || agg[0]["value"] != int64(7) {
		t.Fatalf("aggregate: %v %v", agg, err)
	}
	tb, err := s.AlterTable(ctx, ws, "quotes", Change{Add: []Column{{"meta", JSON}}, Rename: map[string]string{"live": "active"}, Drop: []string{}})
	if err != nil || len(tb.Columns) != 4 || tb.Columns[2].Name != "active" {
		t.Fatalf("alter: %+v %v", tb, err)
	}
	if _, err := s.Update(ctx, ws, "quotes", 1, map[string]any{"meta": map[string]any{"src": "api"}}); err != nil {
		t.Fatal(err)
	}
	one, _, _ := s.Select(ctx, ws, "quotes", Query{Where: []Filter{{Column: "id", Value: 1}}})
	if m, ok := one[0]["meta"].(map[string]any); !ok || m["src"] != "api" {
		t.Fatalf("json column: %v", one)
	}
	if _, err := s.Delete(ctx, ws, "quotes", nil, false); err == nil {
		t.Fatal("delete without filter accepted")
	}
	n, err := s.Delete(ctx, ws, "quotes", []Filter{{Column: "currency", Op: "in", Value: []any{"USD", "EUR"}}}, false)
	if err != nil || n != 2 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if err := s.DropTable(ctx, ws, "quotes"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTable(ctx, ws, "quotes"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dropped table: %v", err)
	}
}

func TestEnsureTableInfersColumns(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	rows := []map[string]any{{"name": "a", "n": 1.0, "at": "2026-12-14T10:00:00Z", "tags": []any{"x"}}}
	tb, err := s.EnsureTable(ctx, "w", "events", rows, true, true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ColumnType{"name": Text, "n": Number, "at": Date, "tags": JSON}
	for _, c := range tb.Columns {
		if want[c.Name] != c.Type {
			t.Fatalf("column %s: %s", c.Name, c.Type)
		}
	}
	if _, err := s.EnsureTable(ctx, "w", "missing", rows, false, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("create=false: %v", err)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Cotações do dia": "cotacoes_do_dia", "2024 vendas": "t_2024_vendas", "  ": ""} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// Conditions no row can meet at once are told from those that only found
// nothing.
func TestConditionsNoRowMeets(t *testing.T) {
	f := func(col, op string, v any) Filter { return Filter{Column: col, Op: op, Value: v} }
	noon := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		where []Filter
		want  bool
	}{
		"a month that ends before it begins": {[]Filter{f("day", "gte", "2026-12-01T03:00:00Z"), f("day", "lte", "2026-11-30")}, true},
		"moments":                            {[]Filter{f("day", "gt", noon), f("day", "lt", "2026-12-01T11:00:00Z")}, true},
		"numbers":                            {[]Filter{f("n", "gte", 10), f("n", "gte", 2), f("n", "lt", "5"), f("n", "lt", 8.5)}, true},
		"a month":                            {[]Filter{f("day", "gte", "2026-11-01"), f("day", "lt", "2026-12-01")}, false},
		"a single value":                     {[]Filter{f("n", "gte", 10), f("n", "lte", 10)}, false},
		"two columns":                        {[]Filter{f("a", "gte", 10), f("b", "lt", 5)}, false},
		"words":                              {[]Filter{f("name", "gte", "m"), f("name", "lt", "c")}, false},
		"equal to":                           {[]Filter{f("n", "eq", 10), f("n", "lt", 5)}, false},
		"nothing":                            {nil, false},
	} {
		if got := Impossible(c.where); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A yes/no column nobody touched shows as switched off, so every condition
// reads it as no: "is no", "is not yes" and "is one of".
func TestEmptyYesNoIsNo(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "ws", "quotes", []Column{{Name: "name", Type: Text}, {Name: "answered", Type: Boolean}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "ws", "quotes", []map[string]any{{"name": "Ana", "answered": true}, {"name": "Bruno", "answered": false}, {"name": "Clara"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		op    string
		value any
		want  string
	}{
		{"eq", true, "Ana"}, {"eq", false, "Bruno Clara"}, {"eq", "no", "Bruno Clara"},
		{"ne", true, "Bruno Clara"}, {"ne", false, "Ana"},
		{"in", []any{false}, "Bruno Clara"}, {"in", []any{true}, "Ana"}, {"in", []any{true, false}, "Ana Bruno Clara"},
		{"empty", nil, "Clara"}, {"notEmpty", nil, "Ana Bruno"}, {"eq", nil, "Clara"}, {"ne", nil, "Ana Bruno"},
	} {
		rows, _, err := s.Select(ctx, "ws", "quotes", Query{Where: []Filter{{Column: "answered", Op: c.op, Value: c.value}}, Sort: []Sort{{Column: "id"}}})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, r := range rows {
			names = append(names, r["name"].(string))
		}
		if got := strings.Join(names, " "); got != c.want {
			t.Errorf("answered %s %v: %q, want %q", c.op, c.value, got, c.want)
		}
	}
	// A text nobody wrote is still not a value.
	if _, n, err := s.Select(ctx, "ws", "quotes", Query{Where: []Filter{{Column: "name", Op: "eq", Value: "x"}}}); err != nil || n != 0 {
		t.Errorf("rows named x: %d (%v)", n, err)
	}
}

// Counted by a yes/no column, the same rows go together: yes and no, never a
// third group for what nobody filled in.
func TestEmptyYesNoIsCountedAsNo(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "ws", "quotes", []Column{{Name: "kind", Type: Text}, {Name: "answered", Type: Boolean}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "ws", "quotes", []map[string]any{{"kind": "party", "answered": true}, {"kind": "party", "answered": false}, {"kind": "office"}}); err != nil {
		t.Fatal(err)
	}
	by, err := s.Aggregate(ctx, "ws", "quotes", "count", "", "answered", nil)
	if got := fmt.Sprint(by); err != nil || got != "[map[group:false value:2] map[group:true value:1]]" {
		t.Errorf("by answered: %s %v", got, err)
	}
	by, err = s.AggregateSeries(ctx, "ws", "quotes", "count", "", "kind", "answered", nil)
	if got := fmt.Sprint(by); err != nil || got != "[map[group:office series:false value:1] map[group:party series:false value:1] map[group:party series:true value:1]]" {
		t.Errorf("by kind and answered: %s %v", got, err)
	}
}
