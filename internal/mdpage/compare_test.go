package mdpage

import (
	"strings"
	"testing"

	"capivaraflow/docs"
	"capivaraflow/internal/mdpage/mdpagetest"
)

// The pages of the user guide, written in another language word by word, have
// everything their sources have; and mending changes nothing in them.
func TestWholePagesPass(t *testing.T) {
	for _, g := range docs.GuidePages() {
		if g.Text == "" {
			continue
		}
		page := mdpagetest.Other(g.Text)
		if left := Lacks(g.Text, page, true); len(left) > 0 {
			t.Errorf("%s: %s", g.Name, strings.Join(left, "\n  "))
		}
		if got := Mend(g.Text, page); strings.TrimSpace(got) != strings.TrimSpace(page) {
			t.Errorf("%s: mending changed a page that was right:\n%s", g.Name, firstDiff(page, got))
		}
		if p := Lacks(g.Text, g.Text, false); len(p) > 0 {
			t.Errorf("%s compared with itself: %s", g.Name, strings.Join(p, "\n  "))
		}
		if whole := strings.Join(Parts(g.Text, 3000), ""); whole != g.Text {
			t.Errorf("%s: its parts together are not the page", g.Name)
		}
	}
}

func firstDiff(a, b string) string {
	la, lb := strings.Split(strings.TrimSpace(a), "\n"), strings.Split(strings.TrimSpace(b), "\n")
	for i := range la {
		if i >= len(lb) || la[i] != lb[i] {
			return la[i] + "\n→ " + strings.Join(lb[min(i, len(lb)):min(i+1, len(lb))], "")
		}
	}
	return "more lines"
}

const source = "# Orders\n\nEach order is a row of the table `orders`, as [Tables](tables.md) explains.\n\n## Add one\n\n1. Open **Data**.\n2. Press **Add row**.\n\n> [!TIP]\n> You can also paste many rows at once.\n\n| Column | What it holds |\n|---|---|\n| `total` | The price of the order |\n| `paid` | Whether it was paid |\n\n## From a terminal\n\n```bash\n# every order of the table\ncapi table rows orders\n```\n\nAsk the assistant for it:\n\n```text\nShow me the orders of this week that nobody paid yet.\n```\n"

const written = "# Pedidos\n\nCada pedido é uma linha da tabela `orders`, como [Tabelas](tables.md) explica.\n\n## Adicionar um\n\n1. Abra **Data**.\n2. Aperte **Add row**.\n\n> [!TIP]\n> Você também pode colar muitas linhas de uma vez.\n\n| Coluna | O que guarda |\n|---|---|\n| `total` | O preço do pedido |\n| `paid` | Se foi pago |\n\n## Pelo terminal\n\n```bash\n# todos os pedidos da tabela\ncapi table rows orders\n```\n\nPeça ao assistente:\n\n```text\nMostre os pedidos desta semana que ninguém pagou ainda.\n```\n"

func TestLacks(t *testing.T) {
	if p := Lacks(source, written, true); len(p) > 0 {
		t.Fatalf("a whole page: %s", strings.Join(p, "\n"))
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"a heading":           {"## Pelo terminal\n\n", "", `has 3: # Orders / ## Add one / ## From a terminal; the page has 2: # Pedidos / ## Adicionar um`},
		"a step":              {"2. Aperte **Add row**.\n", "", `under "Adicionar um": the source has 2 items in lists and the page 1`},
		"a row":               {"| `paid` | Se foi pago |\n", "", "a table has 2 rows of 2 columns in the source and 1 rows of 2 in the page"},
		"a note":              {"> [!TIP]\n", "> **Dica**\n", "its notes are `TIP` in the source and none in the page"},
		"a paragraph":         {"Peça ao assistente:\n\n", "", `under "Pelo terminal": the source has 1 paragraphs, items and cells and the page 0`},
		"code in a sentence":  {"da tabela `orders`", "da tabela `pedidos`", "to be copied letter by letter between ` `: `orders`"},
		"code nobody asked":   {"| Se foi pago", "| Se foi pago, `sim`", "code inside sentences that the source does not have: `sim`"},
		"a name":              {"**Add row**", "**Adicionar linha**", "words in bold of the source that the page lacks, to be copied letter by letter: `Add row`"},
		"a link":              {"[Tabelas](tables.md)", "Tabelas", "addresses of links of the source that the page lacks"},
		"a sentence":          {"Você também pode colar muitas linhas de uma vez.", "You can also paste many rows at once.", "not translated: `You can also paste many rows at once`"},
		"a comment":           {"# todos os pedidos da tabela", "# every order of the table", "not translated: `# every order of the table`"},
		"a request":           {"Mostre os pedidos desta semana que ninguém pagou ainda.", "Show me the orders of this week that nobody paid yet.", "not translated: `Show me the orders"},
		"a block of code":     {"```bash\n# todos os pedidos da tabela\ncapi table rows orders\n```\n", "", "the source has 2 blocks of code and the page 1"},
		"a picture of others": {"Peça ao assistente:", "Peça ao assistente: ![x](/x.png)", "the source has 0 pictures and the page 1"},
	} {
		t.Run(name, func(t *testing.T) {
			page := strings.Replace(written, c.old, c.new, 1)
			if page == written {
				t.Fatal("nothing was changed")
			}
			if got := strings.Join(Lacks(source, page, true), "\n"); !strings.Contains(got, c.want) {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
		})
	}
	long := "# A\n\n" + strings.Repeat("Many words that say something new each time. ", 20)
	if got := Lacks(long, "# A\n\nPoucas palavras.", true); len(got) != 1 || !strings.Contains(got[0], "says much less") {
		t.Errorf("a summary: %q", got)
	}
	if got := Lacks(long, "# A\n\n毎回何か新しいことを伝える多くの言葉。", true); len(got) != 0 {
		t.Errorf("a script that says much in little: %q", got)
	}
}

func TestMend(t *testing.T) {
	for name, c := range map[string]struct{ old, new string }{
		"words around the page":     {"# Pedidos\n", "Aqui está a página:\n\n# Pedidos\n"},
		"a command changed":         {"capi table rows orders", "capi tabela linhas pedidos"},
		"another language of code":  {"```bash", "```shell"},
		"a note's mark translated":  {"[!TIP]", "[!DICA]"},
		"an address changed":        {"(tables.md)", "(tabelas.md)"},
		"carriage returns":          {"\n1. Abra", "\r\n1. Abra"},
		"a line lost inside a code": {"capi table rows orders\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			page := strings.Replace(written, c.old, c.new, 1)
			if page == written {
				t.Fatal("nothing was changed")
			}
			got := Mend(source, page)
			want := written
			if strings.Contains(c.old, "capi table") { // the block as the source has it
				want = strings.Replace(written, "# todos os pedidos da tabela", "# every order of the table", 1)
			}
			if got != want {
				t.Errorf("got\n%s", firstDiff(want, got))
			}
		})
	}
	if got := Mend(source, "```markdown\n"+strings.ReplaceAll(written, "```", "~~~")+"\n```"); strings.HasPrefix(got, "```") || !strings.HasPrefix(got, "# Pedidos") {
		t.Errorf("a page inside a block of code: %.60s", got)
	}
	// More addresses changed than can be known: left for the comparison.
	two := "See [a](a.md) and [b](b.md).\n"
	if got := Mend(two, "Veja [a](x.md) e b.\n"); got != "Veja [a](x.md) e b.\n" {
		t.Errorf("got %q", got)
	}
	if got := Mend(two, "Veja [b](b.md) e [a](x.md).\n"); got != "Veja [b](b.md) e [a](a.md).\n" {
		t.Errorf("in another order: %q", got)
	}
	// What a program prints is not a request, even when it reads as a sentence.
	const said, translated = `line 3: the field "nmae" is unknown; did you mean "name"?`, `linha 3: o campo "nmae" é desconhecido; você quis dizer "name"?`
	fence := func(info, body string) string { return "Text.\n\n```" + info + "\n" + body + "\n```\n" }
	if got := Mend(fence("text output", said), fence("text output", translated)); got != fence("text output", said) {
		t.Errorf("an output that was translated: %q", got)
	}
	if got := Mend(fence("text", said), fence("text", translated)); got != fence("text", translated) {
		t.Errorf("a request that was translated: %q", got)
	}
	// Code that shows a fence is one block.
	nested := "Text\n\n````text\n```yaml\na: 1\n```\n````\n\nEnd\n"
	if got := Mend(nested, strings.Replace(nested, "a: 1", "a: 2", 1)); got != nested {
		t.Errorf("a fence inside another: %q", got)
	}
}

func TestLinksWordsNames(t *testing.T) {
	md := "See [Tables](tables.md#add) and `[x](no.md)` in **Data** or `**no**`.\n\n```md\n[y](no.md) **no**\n```\n\n![p](p.webp)\n"
	got := Links(md, func(picture bool, words, to string) string {
		if picture {
			return "/pictures/" + to
		}
		return "/" + strings.Replace(to, ".md", "", 1)
	})
	got = Words(got, func(words, to string) string { return words + "!" })
	got = Names(got, func(n string) string { return strings.ToUpper(n) })
	want := "See [Tables!](/tables#add) and `[x](no.md)` in **DATA** or `**no**`.\n\n```md\n[y](no.md) **no**\n```\n\n![p](/pictures/p.webp)\n"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

func TestCodeAndProse(t *testing.T) {
	md := "The table `quotes` in **Data**, see [Tables](tables.md).\n\n```bash\ncapi table show quotes\n```\n\n```\nquotes\n```\n"
	var infos []string
	got := Code(md, func(info, code string) string {
		infos = append(infos, info)
		return strings.ReplaceAll(code, "quotes", "orders")
	})
	if want := strings.ReplaceAll(md, "quotes", "orders"); got != want {
		t.Errorf("got\n%s", got)
	}
	if strings.Join(infos, ",") != ",bash,text" {
		t.Errorf("languages %q", infos)
	}
	if got := Code("```bash\nnever closed\n", func(_, c string) string { return c + "!" }); got != "```bash\nnever closed\n" {
		t.Errorf("a block that never closes: %q", got)
	}
	if got := strings.Join(strings.Fields(Prose(md)), " "); got != "The table in , see Tables." {
		t.Errorf("prose %q", got)
	}
}

// Each section is compared with its own, and a page without the headings of
// its source is not cut in sections.
func TestCompare(t *testing.T) {
	whole, parts := Compare(source, strings.Replace(written, "**Add row**", "Add row", 1), true)
	if whole != "" || len(parts) != 3 || len(parts[0])+len(parts[2]) != 0 || len(parts[1]) != 1 {
		t.Errorf("whole %q, parts %q", whole, parts)
	}
	whole, parts = Compare(source, strings.Replace(written, "## Pelo terminal", "### Pelo terminal", 1), true)
	if whole == "" || parts != nil {
		t.Errorf("another level: whole %q, parts %q", whole, parts)
	}
}

func TestParts(t *testing.T) {
	md := "# A\n\none\n\n## B\n\ntwo\n\n```\n## not a heading\n```\n\n## C\n\nthree\n"
	if got := Parts(md, 10); len(got) != 3 || !strings.HasPrefix(got[1], "## B") || !strings.Contains(got[1], "## not a heading") {
		t.Errorf("%q", got)
	}
	if got := Parts(md, 10000); len(got) != 1 || got[0] != md {
		t.Errorf("%q", got)
	}
}
