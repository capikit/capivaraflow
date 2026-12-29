package agent

import (
	"slices"
	"strings"
	"testing"

	"capivaraflow/docs"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/mdpage"
	"capivaraflow/internal/mdpage/mdpagetest"
)

// A link to a heading that the page did not have when the link was written is
// put right once it has it.
func TestLinksToHeadings(t *testing.T) {
	guide := docs.GuidePages()
	source := guide[slices.IndexFunc(guide, func(p docs.GuidePage) bool { return p.Name == "connections" })]
	whole := mdpagetest.Other(source.Text)
	heads := mdpage.Read(source.Text).Headings
	last := heads[len(heads)-1].Text
	first, _, _ := strings.Cut(whole, "\n## "+mdpagetest.Words(last))
	if first == whole {
		t.Fatalf("no heading %q in the other language", last)
	}

	page := func(name, path, text string) domain.AppPage {
		p := domain.AppPage{ID: name, Title: name, Path: path, Sections: []domain.AppSection{{Blocks: []domain.AppBlock{
			{Type: "text", W: 12, H: 1, Props: map[string]any{"text": text}}}}}}
		p.Source = siteMark{From: guideMark + name, Lang: "pt-BR", Source: "0", Text: pageMark(p)}.String()
		return p
	}
	before := page("connections", "contas", first)
	known := domain.SlugOf(mdpagetest.Words(heads[1].Text))
	a := domain.App{Pages: []domain.AppPage{before, page("first-automation", "primeira",
		"[later](connections.md#"+domain.SlugOf(last)+"), [there](/contas#"+known+"), [page](connections.md), [none](/contas#nowhere) and [other](https://example.com/contas#a)")}}
	settle(&a)
	links := func() string { return pageText(a.Pages[1]) }
	if want := "[later](/contas#" + domain.SlugOf(last) + "), [there](/contas#" + known + "), [page](/contas), [none](/contas#nowhere) and [other](https://example.com/contas#a)"; strings.TrimSpace(links()) != want {
		t.Fatalf("before the heading is there:\n%s\nwant\n%s", links(), want)
	}

	now := page("connections", "contas", whole)
	moved(&a, before, now)
	putPage(&a, now)
	settle(&a)
	if want := "[later](/contas#" + domain.SlugOf(mdpagetest.Words(last)) + "), [there](/contas#" + known + "), [page](/contas), [none](/contas#nowhere)"; !strings.HasPrefix(strings.TrimSpace(links()), want) {
		t.Fatalf("once it is there:\n%s\nwant\n%s", links(), want)
	}
	if m, _ := readMark(a.Pages[1].Source); byHand(a.Pages[1], m) {
		t.Fatal("a page whose links were put right counts as changed by hand")
	}
}
