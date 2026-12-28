package domain

import (
	"strings"
	"testing"
)

func TestAppNotes(t *testing.T) {
	block := func(kind, text string) AppBlock { return AppBlock{Type: kind, Props: map[string]any{"text": text}} }
	a := App{Pages: []AppPage{
		{Title: "Home", Sections: []AppSection{{Blocks: []AppBlock{
			block("heading", "Visão geral"),
			block("text", "[a](#visao-geral) [b](#Vis\u00e3o-geral) [c](#nope) [d](/cli#the-run-command) [e](/cli#gone) [f](/gone) [g](https://example.com/x) [h](/apps/other) [c](#nope)"),
			{Type: "button", Props: map[string]any{"link": "/lost"}},
			{Type: "card", Props: map[string]any{"title": "Steps", "summary": "What they do"}},
			{Type: "card", Props: map[string]any{"title": "Apps", "summary": "What they show"}},
			{Type: "divider", Props: map[string]any{"color": "red", "size": 2}},
			{Type: "image", Props: map[string]any{"src": "https://example.com/a.png"}},
		}}}},
		{Title: "CLI", Path: "cli", Sections: []AppSection{{Blocks: []AppBlock{block("text", "## The `run` command\n\ntext")}}}},
		{Title: "Blank", Path: "blank", Sections: []AppSection{{}}},
	}}
	got := strings.Join(AppNotes(a), "\n")
	for _, want := range []string{"#nope", "/cli#gone", "path /gone", "path /lost", `"Blank" has no blocks`,
		`page "Home": a card has no "summary", so nobody sees it; it has eyebrow, title, text, image, link, linkLabel`, `a divider has no "color", so nobody sees it`, `an image has no "src"`,
		`a divider has no "size", so nobody sees it; it goes in the block's style: sm, lg, xl`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if n := len(AppNotes(a)); n != 9 {
		t.Errorf("%d notes:\n%s", n, got)
	}
	var many []AppBlock
	for i := range 20 {
		many = append(many, block("text", "[x](/gone"+string(rune('a'+i))+")"))
	}
	if n := AppNotes(App{Pages: []AppPage{{Title: "P", Sections: []AppSection{{Blocks: many}}}}}); len(n) != 13 {
		t.Errorf("%d notes, want 12 and how many more", len(n))
	}
}
