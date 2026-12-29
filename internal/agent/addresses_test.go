package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/userdata"
)

func TestMiscopied(t *testing.T) {
	const page, other = "01a2c1ee-98bc-7665-8271-8596e30b9e20", "01a2c1ee-7ba7-7d90-bf0a-782bb3a952af" // made in the same minute
	twin := page[:35] + "1"
	for name, c := range map[string]struct {
		id   string
		ids  []string
		want string
	}{
		"as it is":              {page, []string{other, page}, ""},
		"a group written twice": {"01a2c1ee-98bc-98bc-8271-8596e30b9e20", []string{other, page}, page},
		"one figure changed":    {"01a2c1ee-98bc-7665-8271-8596e30b9e21", []string{page, other}, page},
		"a group left out":      {"01a2c1ee-98bc-8271-8596e30b9e20", []string{page, other}, page},
		"a figure too many":     {"01a2c1ee-98bc-76655-8271-8596e30b9e20", []string{page}, page},
		"as it is, with a twin": {page, []string{twin, page}, ""},
		"near two of them":      {page[:35] + "2", []string{twin, page}, ""},
		"another minute's":      {"01a2bfb4-3e53-776b-81cd-8bf41452511c", []string{page, other}, ""},
		"half of it invented":   {"01a2c1ee-98bc-7665-bf0a-000000000000", []string{page, other}, ""},
		"a name":                {"news-of-the-day", []string{page, other}, ""},
		"nothing there":         {page, nil, ""},
	} {
		if got := miscopied(c.id, c.ids); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// What a tool is called with, and what the person wrote, stay as they are.
func TestOnlyWordsAreMended(t *testing.T) {
	o := newOffice(t)
	wrong := o.wfID[:14] + o.wfID[9:13] + o.wfID[18:]
	in := []llm.Part{{Type: "tool_call", Name: "fetch_url", Input: []byte(`{"url":"/workflow/` + wrong + `"}`)}, {Type: "text", Text: "Veja /workflow/" + wrong}}
	out := o.mendAddresses(in)
	if string(out[0].Input) != string(in[0].Input) || out[1].Text != "Veja /workflow/"+o.wfID || in[1].Text != "Veja /workflow/"+wrong {
		t.Errorf("mended: %+v\nwhat it was given: %+v", out, in)
	}
	if same := []llm.Part{{Type: "text", Text: "Veja /workflow/" + o.wfID}}; &o.mendAddresses(same)[0] != &same[0] {
		t.Error("words with nothing wrong were copied")
	}
}

// A page that opens at "today" when the newest row is of last week shows
// nothing, and looks broken to whoever asked for it.
func TestAPageThatOpensWithNothingToShow(t *testing.T) {
	o := newOffice(t)
	o.opts.TimeZone = "America/Sao_Paulo"
	if _, err := o.a.data.CreateTable(o.ctx, o.wsID, "news", []userdata.Column{{Name: "title", Type: userdata.Text}, {Name: "day", Type: userdata.Date}, {Name: "seen", Type: userdata.Date}}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.a.data.Insert(o.ctx, o.wsID, "news", []map[string]any{{"title": "A launch", "day": "2020-05-02"}, {"title": "Another", "day": "2020-05-03"}}); err != nil {
		t.Fatal(err)
	}
	list := domain.AppBlock{Type: "list", Props: map[string]any{"table": "news", "titleColumn": "title"}}
	for name, c := range map[string]struct {
		filter domain.AppFilter
		blocks []domain.AppBlock
		want   string
	}{
		"nothing today":        {domain.AppFilter{Kind: "period", Column: "day", Default: "today"}, []domain.AppBlock{list, list}, `it starts at the period "today", and no row of the table news has a day in it (2 rows; the newest is 2020-05-03`},
		"nothing this year":    {domain.AppFilter{Kind: "period", Column: "day", Default: "year"}, []domain.AppBlock{list}, `it starts at the period "year"`},
		"a date nobody filled": {domain.AppFilter{Kind: "period", Column: "seen", Default: "7d"}, []domain.AppBlock{list}, "(2 rows; none has one)"},
		"all of it":            {domain.AppFilter{Kind: "period", Column: "day", Default: "all"}, []domain.AppBlock{list}, ""},
		"added today":          {domain.AppFilter{Kind: "period", Column: "created_at", Default: "today"}, []domain.AppBlock{list}, ""},
		"no such column":       {domain.AppFilter{Kind: "period", Column: "when", Default: "today"}, []domain.AppBlock{list}, ""},
		"another kind":         {domain.AppFilter{Kind: "select", Column: "title", Default: "today"}, []domain.AppBlock{list}, ""},
		"an empty table":       {domain.AppFilter{Kind: "period", Default: "today"}, []domain.AppBlock{{Type: "list", Props: map[string]any{"table": "empty"}}}, ""},
		"no table":             {domain.AppFilter{Kind: "period", Default: "today"}, []domain.AppBlock{{Type: "list", Props: map[string]any{"table": "gone"}}}, ""},
		"a form to fill in":    {domain.AppFilter{Kind: "period", Column: "day", Default: "today"}, []domain.AppBlock{{Type: "form", Props: map[string]any{"table": "news"}}}, ""},
	} {
		page := domain.AppPage{Title: "Home", Filters: []domain.AppFilter{c.filter}, Sections: []domain.AppSection{{Blocks: c.blocks}}}
		got := o.opensEmpty(domain.App{Pages: []domain.AppPage{page}})
		if c.want == "" && len(got) == 0 {
			continue
		}
		if c.want == "" || len(got) != 1 || !strings.Contains(got[0], c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}

	// Saving the page says it, and so does the look at the end of the turn.
	saved, err := o.storeApp(domain.App{WorkspaceID: o.wsID, Name: "News", Slug: "news", Access: domain.AppInternal, Pages: []domain.AppPage{{Title: "Home",
		Filters: []domain.AppFilter{{Kind: "period", Column: "day", Default: "today"}}, Sections: []domain.AppSection{{Blocks: []domain.AppBlock{{Type: "list", W: 12, H: 4, Props: list.Props}}}}}}}, "app.create")
	if err != nil {
		t.Fatal(err)
	}
	said, _ := saved.(map[string]any)["look"].([]string)
	var f findings
	o.lookAtApps([]string{saved.(map[string]any)["id"].(string)}, &f)
	for where, lines := range map[string][]string{"the answer": said, "the look": f.facts} {
		if !strings.Contains(strings.Join(lines, "\n"), `page "Home" shows nothing when it is opened`) {
			t.Errorf("%s does not say it: %q", where, lines)
		}
	}
	if o.a.data = nil; o.opensEmpty(domain.App{}) != nil {
		t.Error("no tables, and still a word about a page")
	}
}
