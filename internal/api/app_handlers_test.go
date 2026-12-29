package api

import (
	"context"
	"slices"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

func TestBlockData(t *testing.T) {
	ctx := context.Background()
	st := userdata.New(t.TempDir())
	defer st.Close()
	rows := []map[string]any{{"coin": "USD", "price": 5.5, "secret": "x"}, {"coin": "EUR", "price": 6.0, "secret": "y"}, {"coin": "USD", "price": 5.7, "secret": "z"}}
	if _, err := st.EnsureTable(ctx, "ws", "quotes", rows, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Insert(ctx, "ws", "quotes", rows); err != nil {
		t.Fatal(err)
	}
	get := func(typ string, props map[string]any) map[string]any {
		t.Helper()
		out, err := blockData(ctx, st, "ws", domain.AppBlock{Type: typ, Props: props}, nil, time.UTC)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return out
	}
	if v := get("stat", map[string]any{"table": "quotes"})["value"]; v != float64(3) && v != int64(3) {
		t.Errorf("count = %v", v)
	}
	if v := get("stat", map[string]any{"table": "quotes", "op": "latest", "column": "price"})["value"]; v != 5.7 {
		t.Errorf("latest = %v", v)
	}
	tbl := get("table", map[string]any{"table": "quotes", "columns": []any{"coin", "price"}})
	for _, r := range tbl["rows"].([]userdata.Row) {
		if _, leak := r["secret"]; leak {
			t.Fatal("a table block returned a column it does not show")
		}
	}
	pts := get("chart", map[string]any{"table": "quotes", "x": "coin", "y": "price", "op": "avg"})["points"].([]map[string]any)
	if len(pts) != 2 {
		t.Errorf("grouped points = %v", pts)
	}
	if _, err := blockData(ctx, st, "ws", domain.AppBlock{Type: "table", Props: map[string]any{"table": "quotes", "columns": []any{"nope"}}}, nil, time.UTC); err == nil {
		t.Error("unknown column accepted")
	}
}

func TestRateLimiter(t *testing.T) {
	l := newRateLimiter(2)
	if !l.allow("a") || !l.allow("a") || l.allow("a") || !l.allow("b") {
		t.Fatal("limiter allows the wrong requests")
	}
}

func TestFormFields(t *testing.T) {
	fs := formFields(map[string]any{"fields": []any{
		map[string]any{"column": "email", "required": true},
		map[string]any{"column": "bad name; drop"},
	}})
	if len(fs) != 1 || fs[0].Label != "email" || !fs[0].Required {
		t.Fatalf("fields = %+v", fs)
	}
	// The answers of a choice come as a list or as text, one per line.
	for _, given := range []any{[]any{"Site", "Loja, com estoque"}, "Site\n Loja, com estoque\n"} {
		fs = formFields(map[string]any{"fields": []any{map[string]any{"column": "service", "type": "select", "options": given}}})
		if len(fs) != 1 || !slices.Equal(fs[0].Options, []string{"Site", "Loja, com estoque"}) {
			t.Fatalf("%v: %+v", given, fs)
		}
	}
}
