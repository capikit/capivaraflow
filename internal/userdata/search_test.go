package userdata

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A word is found as people write it, in whatever column holds it, and goes
// with the filters.
func TestSearchFindsWordsInAnyColumn(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "customers", []Column{
		{Name: "name", Type: Text}, {Name: "city", Type: Text}, {Name: "orders", Type: Number}, {Name: "active", Type: Boolean}, {Name: "since", Type: Date}, {Name: "tags", Type: JSON},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "w", "customers", []map[string]any{
		{"name": "João Álvares", "city": "São Paulo", "orders": 12, "active": true, "since": "2026-03-01"},
		{"name": "Ana Lima", "city": "Belém", "orders": 7, "active": false, "since": "2026-12-20", "tags": []any{"VIP"}},
		{"name": "Bruno Reis", "city": "Sao Luis", "orders": 120.5, "active": true},
	}); err != nil {
		t.Fatal(err)
	}
	find := func(q Query) string {
		t.Helper()
		q.Sort = []Sort{{Column: "id"}}
		rows, total, err := s.Select(ctx, "w", "customers", q)
		if err != nil {
			t.Fatal(err)
		}
		if q.Limit == 0 && int(total) != len(rows) {
			t.Fatalf("%q: total %d, rows %d", q.Search, total, len(rows))
		}
		var ids []string
		for _, r := range rows {
			ids = append(ids, fmt.Sprint(r["id"]))
		}
		return strings.Join(ids, " ")
	}
	for search, want := range map[string]string{
		"":              "1 2 3",
		"  ":            "1 2 3",
		"joao":          "1",
		"JOÃO":          "1",
		"sao":           "1 3", // with or without its accent
		"sao paulo":     "1",   // every word, in whatever column
		"paulo álvares": "1",
		"2026-12":       "2",
		"120.5":         "3",
		"vip":           "2",
		"2":             "1 2 3", // a number of the row, or a digit in a column
		"3":             "1 3",
		"true":          "", // a yes or a no is what a filter is for
		"100%":          "",
		"nobody":        "",
	} {
		if got := find(Query{Search: search}); got != want {
			t.Errorf("searching %q: rows %q, want %q", search, got, want)
		}
	}
	if got := find(Query{Search: "sao", Where: []Filter{{Column: "orders", Op: "gt", Value: 100}}}); got != "3" {
		t.Errorf("a search with a filter: %q", got)
	}
	if _, _, err := s.Select(ctx, "w", "customers", Query{Search: "sao", Where: []Filter{{Column: "nope", Op: "eq", Value: 1}}}); err == nil {
		t.Error("an unknown column in the filter must be an error")
	}
}

// Yes and no are read in the languages of the screens, in a new column and in
// one that exists.
func TestYesAndNoAreRead(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "people", []Column{{Name: "active", Type: Boolean}}); err != nil {
		t.Fatal(err)
	}
	for word, want := range map[string]any{
		"Sim": true, "sí": true, "si": true, "Yes": true, "verdadeiro": true, "true": true, "1": true, "on": true,
		"Não": false, "nao": false, "NO": false, "falso": false, "false": false, "0": false, "off": false, " ": nil,
	} {
		rows, err := s.Insert(ctx, "w", "people", []map[string]any{{"active": word}})
		if err != nil || rows[0]["active"] != want {
			t.Errorf("%q: %v (%v), want %v", word, rows, err, want)
		}
	}
	if _, err := s.Insert(ctx, "w", "people", []map[string]any{{"active": "perhaps"}}); err == nil {
		t.Error("a word that is neither must be an error")
	}
}
