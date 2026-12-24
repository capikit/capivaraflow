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
