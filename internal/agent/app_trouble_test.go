package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// What a block shows or does when somebody opens the app is checked when the
// app is saved: a block that shows nothing, a form that sends its answers
// nowhere, a button that runs a workflow nobody can call.
func TestBlocksThatShowOrDoNothingAreNamed(t *testing.T) {
	version := "v1"
	tables := []userdata.Table{{Name: "Quotes", Columns: []userdata.Column{{Name: "coin", Type: userdata.Text}, {Name: "price", Type: userdata.Number}}}}
	flows := []store.WorkflowSummary{
		{ID: "called", Name: "Answer", NodeTypes: []string{"trigger.called"}, PublishedVersionID: &version},
		{ID: "draft", Name: "Draft", NodeTypes: []string{"trigger.called"}},
		{ID: "clock", Name: "Clock", NodeTypes: []string{"trigger.schedule"}, PublishedVersionID: &version},
	}
	block := func(kind string, props map[string]any) domain.AppBlock {
		return domain.AppBlock{Type: kind, Props: props}
	}
	choice := func(options any) map[string]any {
		return map[string]any{"label": "Service", "column": "service", "type": "select", "options": options}
	}
	for name, c := range map[string]struct {
		access string
		blocks []domain.AppBlock
		want   string // "" when nothing is wrong
	}{
		"a number of a table": {blocks: []domain.AppBlock{block("stat", map[string]any{"table": "quotes", "op": "sum", "column": "Price"})}},
		"a count needs no column": {blocks: []domain.AppBlock{
			block("stat", map[string]any{"table": "quotes", "op": "count", "column": "nothing"}),
		}},
		"the fields every table has": {blocks: []domain.AppBlock{
			block("chart", map[string]any{"table": "quotes", "x": "created_at", "y": "price", "series": "coin"}),
		}},
		"no table":       {blocks: []domain.AppBlock{block("chart", map[string]any{})}, want: `page "Home", chart block: it names no table`},
		"a missing one":  {blocks: []domain.AppBlock{block("table", map[string]any{"table": "sales"})}, want: `there is no table "sales"`},
		"missing column": {blocks: []domain.AppBlock{block("list", map[string]any{"table": "Quotes", "titleColumn": "name"})}, want: `the table Quotes has no column "name" (it has: coin, price)`},
		"missing column of a filter": {
			blocks: []domain.AppBlock{block("stat", map[string]any{"table": "Quotes", "where": []any{map[string]any{"column": "day", "op": "eq", "value": "1"}}})},
			want:   `has no column "day"`,
		},
		"a form that sends nowhere":     {blocks: []domain.AppBlock{block("form", map[string]any{"fields": []any{}})}, want: "it sends its answers nowhere"},
		"a button that does nothing":    {blocks: []domain.AppBlock{block("button", map[string]any{"label": "Go"})}, want: "it does nothing"},
		"a button that opens a page":    {blocks: []domain.AppBlock{block("button", map[string]any{"label": "Go", "link": "/about"})}},
		"a button that runs a workflow": {blocks: []domain.AppBlock{block("button", map[string]any{"workflow": "called"})}},
		"a workflow that is not there":  {blocks: []domain.AppBlock{block("button", map[string]any{"workflow": "gone"})}, want: `there is no workflow named "gone"`},
		"one nobody can call":           {blocks: []domain.AppBlock{block("form", map[string]any{"workflow": "clock"})}, want: `"Clock" cannot be called: it needs to start with trigger.called`},
		"one not published":             {blocks: []domain.AppBlock{block("form", map[string]any{"workflow": "draft"})}, want: `"Draft" is not published yet`},
		"a choice with answers": {blocks: []domain.AppBlock{
			block("form", map[string]any{"table": "requests", "fields": []any{choice([]any{"Site", "Shop"})}}),
			block("form", map[string]any{"table": "requests", "fields": []any{choice("Site\nShop")}}),
		}},
		"a choice without any": {
			blocks: []domain.AppBlock{block("form", map[string]any{"table": "requests", "fields": []any{choice(nil), "not a field"}})},
			want:   `form block: the choice "Service" offers no answers`,
		},
		"a choice known by its column": {
			blocks: []domain.AppBlock{block("form", map[string]any{"table": "requests", "fields": []any{map[string]any{"column": "kind", "type": "select", "options": " \n"}}})},
			want:   `the choice "kind" offers no answers`,
		},
		// The table of a form is made by the first answer: reading it is fine.
		"what a form fills": {blocks: []domain.AppBlock{
			block("form", map[string]any{"table": "requests"}), block("table", map[string]any{"table": "Requests"}),
		}},
		"what visitors sent, open to everybody": {
			access: domain.AppPublic,
			blocks: []domain.AppBlock{block("form", map[string]any{"table": "quotes"}), block("list", map[string]any{"table": "quotes", "titleColumn": "coin"})},
			want:   "anyone who opens this app reads what everybody sent through its form (the table quotes)",
		},
	} {
		a := domain.App{Access: c.access, Pages: []domain.AppPage{{Title: "Home", Sections: []domain.AppSection{{Blocks: c.blocks}}}}}
		got := blockTrouble(a, tables, flows)
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || !strings.Contains(got[0], c.want)) {
			t.Errorf("%s: %q, expected %q", name, got, c.want)
		}
	}
}

// Only the person's own words open an app to everybody.
func TestAskedPublic(t *testing.T) {
	said := []string{"Quero um painel de vendas para os clientes", "Deixe o painel público, sem login"}
	for because, want := range map[string]bool{
		"Deixe o painel público, sem login": true,
		"deixe o painel publico":            true,
		"público":                           true, // the one word that says it
		"clientes":                          false,
		"painel":                            false,
		"the customers must reach it":       false,
		"os clientes vão abrir de casa":     false,
		"":                                  false,
		"  , ":                              false,
	} {
		if got := askedPublic(because, said); got != want {
			t.Errorf("askedPublic(%q) = %v, want %v", because, got, want)
		}
	}
}
