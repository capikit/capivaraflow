package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func TestRealBreaks(t *testing.T) {
	for in, want := range map[string]string{
		`## A\n\n- b`:               "## A\n\n- b",
		`a\r\nb`:                    "a\nb",
		"code `\\n` here\nand more": "code `\\n` here\nand more",
		"plain":                     "plain",
	} {
		if got := realBreaks(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func block(kind string, y, h int, text string) domain.AppBlock {
	return domain.AppBlock{Type: kind, Y: y, W: 12, H: h, Props: map[string]any{"text": text}}
}

// A page of words closes its empty rows; anything laid out by hand stays.
func TestTidyBlocks(t *testing.T) {
	bs := []domain.AppBlock{block("text", 5, 6, "b"), block("heading", 0, 2, "a"), block("heading", 11, 2, "c"), block("text", 13, 4, "d")}
	tidyBlocks(bs)
	for i, want := range []int{1, 0, 3, 4} {
		if bs[i].Y != want || bs[i].H != 1 {
			t.Errorf("block %d: y %d h %d, want y %d h 1", i, bs[i].Y, bs[i].H, want)
		}
	}
	middle := block("text", 0, 6, "x")
	middle.Style.VAlign = "middle"
	for name, bs := range map[string][]domain.AppBlock{
		"with a chart":    {block("text", 0, 6, "x"), {Type: "chart", Y: 6, W: 12, H: 7}},
		"side by side":    {block("text", 0, 6, "x"), block("text", 0, 6, "y")},
		"centred by hand": {middle},
		"only a heading":  {block("heading", 0, 3, "x")},
	} {
		h := bs[0].H
		tidyBlocks(bs)
		if bs[0].H != h {
			t.Errorf("%s: the layout changed", name)
		}
	}
}

func TestAppNotes(t *testing.T) {
	a := domain.App{Pages: []domain.AppPage{
		{Title: "Home", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{
			block("heading", 0, 1, "Visão geral"),
			block("text", 1, 1, "[a](#visao-geral) [b](#Vis\u00e3o-geral) [c](#nope) [d](/cli#the-run-command) [e](/cli#gone) [f](/gone) [g](https://example.com/x) [h](/apps/other) [c](#nope)"),
			{Type: "button", Props: map[string]any{"link": "/lost"}},
		}}}},
		{Title: "CLI", Path: "cli", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{block("text", 0, 1, "## The `run` command\n\ntext")}}}},
		{Title: "Blank", Path: "blank", Sections: []domain.AppSection{{}}},
	}}
	got := strings.Join(appNotes(a), "\n")
	for _, want := range []string{"#nope", "/cli#gone", "path /gone", "path /lost", `"Blank" has no blocks`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if n := len(appNotes(a)); n != 5 {
		t.Errorf("%d notes:\n%s", n, got)
	}
	var many []domain.AppBlock
	for i := range 20 {
		many = append(many, block("text", i, 1, "[x](/gone"+string(rune('a'+i))+")"))
	}
	if n := appNotes(domain.App{Pages: []domain.AppPage{{Title: "P", Sections: []domain.AppSection{{Blocks: many}}}}}); len(n) != 13 {
		t.Errorf("%d notes, want 12 and how many more", len(n))
	}
}

// The answer to a save counts what is left to read, until nothing is.
func TestDocsLeft(t *testing.T) {
	r := &run{}
	if got := r.docsLeft(); got != "" {
		t.Errorf("nothing was read: %q", got)
	}
	read := func(in map[string]any) {
		t.Helper()
		if _, err := r.productDocs(in); err != nil {
			t.Fatal(err)
		}
	}
	read(map[string]any{}) // the list is not reading
	if got := r.docsLeft(); got != "" {
		t.Errorf("only the list was read: %q", got)
	}
	secs := docSections(docPages()["cli"])
	read(map[string]any{"page": "cli", "section": secs[0]})
	got := r.docsLeft()
	if !strings.Contains(got, "Pages not read: agent, infrastructure") || !strings.Contains(got, "cli (1 of") || strings.Contains(got, "left: "+secs[0]) {
		t.Errorf("got %q", got)
	}
	for name := range userDocs {
		for i := range docParts(docPages()[name]) {
			read(map[string]any{"page": name, "part": float64(i + 1)})
		}
	}
	if got := r.docsLeft(); got != "" {
		t.Errorf("everything was read: %q", got)
	}
}

// Blocks written without "props", with YAML's "with" or without places are
// read as they were meant; a text block that says nothing is refused.
func TestShapePage(t *testing.T) {
	raw := map[string]any{"title": "P", "blocks": []any{
		map[string]any{"type": "heading", "title": "Hello"},
		map[string]any{"type": "text", "text": "Words", "style": map[string]any{"size": "lg"}},
		map[string]any{"type": "stat", "w": 6.0, "h": 3.0, "with": map[string]any{"label": "A"}},
		map[string]any{"type": "stat", "w": 6.0, "h": 3.0, "props": map[string]any{"label": "B"}, "label": "ignored"},
		map[string]any{"type": "text", "content": "End"},
		"not a block",
	}, "sections": []any{map[string]any{"blocks": []any{
		map[string]any{"type": "text", "props": map[string]any{"text": "a"}},
		map[string]any{"type": "text", "y": 7.0, "props": map[string]any{"text": "b"}},
	}}, "not a section"}}
	eachPage(map[string]any{"pages": []any{raw}}, shapePage)
	want := []struct {
		x, y      float64
		key, text string
	}{{0, 0, "text", "Hello"}, {0, 2, "text", "Words"}, {0, 4, "label", "A"}, {6, 4, "label", "B"}, {0, 7, "text", "End"}}
	for i, w := range want {
		b := raw["blocks"].([]any)[i].(map[string]any)
		if b["x"] != w.x || b["y"] != w.y || b["props"].(map[string]any)[w.key] != w.text {
			t.Errorf("block %d: %v", i, b)
		}
	}
	second := raw["sections"].([]any)[0].(map[string]any)["blocks"].([]any)[1].(map[string]any)
	if second["y"] != 7.0 {
		t.Errorf("a block that says its row keeps it: %v", second)
	}
	if err := wordless([]domain.AppPage{{Title: "P", Blocks: []domain.AppBlock{block("text", 0, 1, " ")}}}); err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Errorf("a blank page was accepted: %v", err)
	}
	if err := wordless([]domain.AppPage{{Title: "P", Blocks: []domain.AppBlock{{Type: "divider"}, block("text", 0, 1, "x")}}}); err != nil {
		t.Error(err)
	}
}

// A page about a documentation page is compared with what was read of it.
func TestDocsThin(t *testing.T) {
	r := &run{}
	site := func(text string) domain.App {
		return domain.App{Pages: []domain.AppPage{
			{Title: "Home", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{block("text", 0, 1, "Welcome")}}}},
			{Title: "CLI", Path: "cli", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{block("text", 0, 1, text)}}}},
		}}
	}
	if got := r.docsThin(site("short")); got != "" {
		t.Errorf("nothing was read: %q", got)
	}
	for i := range docParts(docPages()["cli"]) {
		if _, err := r.productDocs(map[string]any{"page": "cli", "part": float64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.docsThin(site("short")); !strings.Contains(got, "/cli (5 characters, from ") || !strings.Contains(got, "at least 6000") || strings.Contains(got, "Home") {
		t.Errorf("got %q", got)
	}
	if got := r.docsThin(site(strings.Repeat("word ", 1300))); got != "" {
		t.Errorf("a full page: %q", got)
	}
}

// A turn that wrote a site of the documentation goes back once for each page
// left out or only summarised; a turn about one subject, a subagent and a
// site that holds its pages in full end as they are.
func TestDocsNext(t *testing.T) {
	page := func(path string, n int) domain.AppPage {
		return domain.AppPage{Title: path, Path: path, Sections: []domain.AppSection{{Blocks: []domain.AppBlock{block("text", 0, 1, strings.Repeat("a", n))}}}}
	}
	r := &run{docsSite: &domain.App{Pages: []domain.AppPage{page("infra", 700)}}}
	for i, n := range []string{"agent", "cli", "nodes"} {
		r.noteRead(n, []string{"x"})
		if got := r.docsNext(); got != "" {
			t.Fatalf("after %d pages read: %q", i+1, got)
		}
	}
	r.noteRead("infrastructure", []string{"x"})
	r.sub = &subState{}
	if got := r.docsNext(); got != "" {
		t.Fatalf("a subagent: %q", got)
	}
	r.sub = nil
	var all []string
	for range len(userDocs) {
		all = append(all, r.docsNext())
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{`/infra holds 700 characters of the documentation page "infrastructure"`, "/infra (same path)", `no page of the site has the path of the documentation page "security"`, "at least 6000 characters"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if got := r.docsNext(); got != "" {
		t.Errorf("asked again: %q", got)
	}
	full := &domain.App{}
	for n := range userDocs {
		full.Pages = append(full.Pages, page(n, fullPage))
	}
	r.docsSite, r.docsAsked = full, nil
	if got := r.docsNext(); got != "" {
		t.Errorf("a full site: %q", got)
	}
	if aboutDoc("", "cli") || aboutDoc("in", "infrastructure") || !aboutDoc("cli-commands", "cli") {
		t.Error("which page is about which documentation page")
	}
}

// An order written into the column's name is the column and its direction.
func TestTidyOrder(t *testing.T) {
	for _, c := range []struct {
		kind, sort, want string
		down             any
	}{
		{"table", "-created_at", "created_at", true}, {"list", "created_at desc", "created_at", true}, {"table", " price ASC ", "price", nil},
		{"table", "price", "price", nil}, {"table", "the price", "the price", nil}, {"chart", "-x", "-x", nil},
	} {
		b := domain.AppBlock{Type: c.kind, Props: map[string]any{"sort": c.sort}}
		tidyOrder(b)
		if b.Props["sort"] != c.want || b.Props["desc"] != c.down {
			t.Errorf("%s by %q: %v", c.kind, c.sort, b.Props)
		}
	}
	tidyOrder(domain.AppBlock{Type: "table", Props: map[string]any{}})
}
