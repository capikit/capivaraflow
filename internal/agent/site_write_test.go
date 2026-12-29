package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"capivaraflow/docs"
	"capivaraflow/internal/mdpage"
	"capivaraflow/internal/mdpage/mdpagetest"
)

// asked is what a request to write a page asks: the source, and what was
// wrong with the attempt before ("" the first time).
func asked(text string) (source, wrong string) {
	_, rest, _ := strings.Cut(text, ":\n\n")
	source, tail, _ := strings.Cut(rest, "\n\nThis is how it was written in ")
	if tail == "" {
		source, _, _ = strings.Cut(rest, "\n\nWrite it in ")
		return source, ""
	}
	_, wrong, _ = strings.Cut(tail, "What is wrong with it:\n")
	return source, wrong
}

// writer is a siteWriter whose model is f.
func writer(t *testing.T, lang string, f func(source, wrong string) string) (*siteWriter, *int) {
	t.Helper()
	l, err := readLang(lang)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	return &siteWriter{lang: l, part: sitePart, ask: func(_, text string) (string, error) {
		n++
		return f(asked(text)), nil
	}}, &n
}

const shopPage = `# Tablesez

A table keeps **Orders** safe.

## Add rows

1. Open **Data**.
2. Press **Add row**.

| Column | What it holds |
|---|---|
| total | What the person paid |
| when | The day of the order |

## With a command

` + "```bash\n# see every order\ncapi table rows orders\n```\n"

func TestPageIsWrittenAndCompared(t *testing.T) {
	right := func(s string) string { return mdpagetest.Other(s) }
	whole := strings.TrimSpace(strings.Replace(right(shopPage), "# Tablesezez\n", "# Tablesez\n", 1))
	t.Run("all there", func(t *testing.T) {
		w, n := writer(t, "pt-BR", func(s, _ string) string { return "```markdown\n" + right(s) + "\n```" })
		got, wrong, err := w.page("Tablesez", shopPage)
		if err != nil || len(wrong) > 0 || *n != 1 || strings.TrimSpace(got) != whole {
			t.Fatalf("%d requests, wrong %q (%v):\n%s", *n, wrong, err, got)
		}
	})
	t.Run("a row is missing, then it is not", func(t *testing.T) {
		var asks []string
		w, n := writer(t, "pt-BR", func(s, wrong string) string {
			asks = append(asks, wrong)
			if wrong == "" {
				return strings.Replace(right(s), "| whenez | Theez dayez ofez theez orderez |\n", "", 1)
			}
			if !strings.HasPrefix(s, "## Add rows") || strings.Contains(s, "With a command") {
				t.Errorf("only the section that lacks something is asked for again, not:\n%s", s)
			}
			return right(s)
		})
		got, wrong, err := w.page("Tablesez", shopPage)
		if err != nil || len(wrong) > 0 || *n != 2 || !strings.Contains(asks[1], "a table has 2 rows") || strings.TrimSpace(got) != whole {
			t.Fatalf("%d requests %q, wrong %q (%v):\n%s", *n, asks, wrong, err, got)
		}
	})
	t.Run("a heading is missing", func(t *testing.T) {
		w, n := writer(t, "pt-BR", func(s, _ string) string {
			return strings.Replace(right(s), "\n## Withez aez commandez\n", "\n", 1) // only seen where it is not the first line
		})
		got, wrong, err := w.page("Tablesez", shopPage)
		if err != nil || len(wrong) > 0 || *n != 4 || strings.TrimSpace(got) != whole {
			t.Fatalf("%d requests, wrong %q (%v):\n%s", *n, wrong, err, got)
		}
	})
	t.Run("it never gets a name right", func(t *testing.T) {
		n := 0
		w, _ := writer(t, "pt-BR", func(s, wrong string) string {
			n++
			s = strings.Replace(right(s), "**Add row**", "**Adicionar**", 1)
			if n == 2 {
				s = strings.Replace(s, "| totalez | Whatez theez personez paidez |\n", "", 1)
			}
			return s
		})
		got, wrong, err := w.page("Tablesez", shopPage)
		if err != nil || len(wrong) != 2 || !strings.Contains(wrong[0], "Add row") || n != 1+siteTries || !strings.Contains(got, "totalez") {
			t.Fatalf("%d requests, wrong %q (%v): the best attempt is kept, not the last\n%s", n, wrong, err, got)
		}
	})
	t.Run("the model fails", func(t *testing.T) {
		w := &siteWriter{part: sitePart, ask: func(string, string) (string, error) { return "", errors.New("no credit") }}
		if _, _, err := w.page("Tablesez", shopPage); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("the title of the menu", func(t *testing.T) {
		w, _ := writer(t, "pt-BR", func(s, _ string) string { return s })
		if got, _, err := w.page("Tabelas", "# Tables\n\nOne."); err != nil || got != "# Tabelas\n\nOne." {
			t.Fatalf("%q (%v)", got, err)
		}
	})
	t.Run("in parts", func(t *testing.T) {
		w, n := writer(t, "pt-BR", func(s, _ string) string { return right(s) })
		w.part = 120
		got, wrong, err := w.page("Tablesez", shopPage)
		if err != nil || len(wrong) > 0 || *n != 3 || strings.TrimSpace(got) != whole {
			t.Fatalf("%d requests, wrong %q (%v):\n%s", *n, wrong, err, got)
		}
	})
}

// A word of the screens left in English is something to put right.
func TestEnglishWordsLeft(t *testing.T) {
	w, _ := writer(t, "pt-BR", func(s, _ string) string { return s })
	source := "Each workflow has a trigger."
	if got := w.wrong(source, "Cada workflow tem um gatilho."); len(got) != 1 || !strings.Contains(got[0], `"workflow" is "fluxo" here`) {
		t.Errorf("one word: %q", got)
	}
	for _, ok := range []string{"Cada fluxo tem um gatilho.", "Cada fluxo tem um gatilho (em inglês, \"workflow\").", "Cada fluxo usa Server-Sent Events.",
		"Cada fluxo abre o Google Domain Watch. Role a página até o fim."} {
		if got := w.wrong(source, ok); len(got) != 0 {
			t.Errorf("%q: %q", ok, got)
		}
	}
	// At the beginning of a cell or of a sentence a word has a capital.
	for _, left := range []string{"| Word | What it is |\n|---|---|\n| Domain | Um nome na internet |", "- Folders guardam arquivos.", "Está pronto. Drafts não rodam.", "As activities ficam na lista."} {
		if got := w.wrong("", left); !strings.Contains(strings.Join(got, "\n"), "words left in English") {
			t.Errorf("%q: %q", left, got)
		}
	}
	if got := w.wrong("Run `capi workflow list` now.", "Rode `capi workflow list` agora."); len(got) != 0 {
		t.Errorf("code: %q", got)
	}
}

// The word for the work of making an image is not that for making a workflow.
func TestBuildOfAProgram(t *testing.T) {
	pt, _ := readLang("pt-BR")
	if got := (&siteWriter{lang: pt}).terms("The assistant builds it."); !strings.Contains(got, "build of a program = build") {
		t.Errorf("%q", got)
	}
}

// The product's name has one gender in each language.
func TestTheNameOfTheProduct(t *testing.T) {
	const source = "It is all in capivaraflow."
	for lang, texts := range map[string]struct{ right, wrong []string }{
		"pt-BR": {[]string{"O capivaraflow guarda tudo no capivaraflow.", "Dentro do capivaraflow, a tela é clara."},
			[]string{"A capivaraflow corrige este texto.", "Ninguém da capivaraflow confere.", "Entre na capivaraflow.", "Vá à capivaraflow", "Use esta capivaraflow, a sua."}},
		"es": {[]string{"capivaraflow guarda la tabla de capivaraflow."}, []string{"La capivaraflow guarda todo.", "Abre la capivaraflow"}},
	} {
		w, _ := writer(t, lang, func(s, _ string) string { return s })
		for _, s := range texts.right {
			if got := w.wrong(source, s); len(got) != 0 {
				t.Errorf("%s: %q: %q", lang, s, got)
			}
		}
		for _, s := range texts.wrong {
			if got := w.wrong(source, s); len(got) != 1 || !strings.Contains(got[0], "capivaraflow") {
				t.Errorf("%s: %q: %q", lang, s, got)
			}
		}
	}
	w, _ := writer(t, "pt-BR", func(s, _ string) string { return s })
	if got := w.wrong("The canvas.", "Confira os nomes na canvas."); len(got) != 1 || !strings.Contains(got[0], "no canvas") {
		t.Errorf("the canvas: %q", got)
	}
	if got := w.wrong("The canvas.", "Confira os nomes no canvas."); len(got) != 0 {
		t.Errorf("the canvas: %q", got)
	}
}

// The second reading changes only sentences, and only when the page keeps all
// that its source has.
func TestProofread(t *testing.T) {
	const source = "# Account\n\n- **Sign out**: signs you out on this device.\n- Press **Save**.\n\nIt ends. It ends."
	const text = "# Conta\n\n- **Sign out**: encerra a sua conta neste dispositivo.\n- Aperte **Save**.\n\nAcaba. Acaba."
	pt, _ := readLang("pt-BR")
	for name, c := range map[string]struct {
		answer string
		err    error
		want   string
	}{
		"a meaning": {"```json\n" + `[{"is": "**Sign out**: encerra a sua conta neste dispositivo.", "should": "**Sign out**: desconecta você neste dispositivo.", "why": "x"}]` + "\n```", nil,
			strings.Replace(text, "encerra a sua conta", "desconecta você", 1)},
		"a name gone":     {`[{"is": "Aperte **Save**.", "should": "Aperte **Salvar**."}]`, nil, text},
		"found twice":     {`[{"is": "Acaba.", "should": "Termina."}]`, nil, text},
		"not in the page": {`[{"is": "Nada disso.", "should": "Outra coisa."}, {"is": "", "should": "x"}]`, nil, text},
		"an essay":        {`[{"is": "Aperte **Save**.", "should": "Aperte **Save**. ` + strings.Repeat("E mais. ", 30) + `"}]`, nil, text},
		"nothing":         {"[]", nil, text},
		"no list":         {"It is all right.", nil, text},
		"no answer":       {"", errors.New("no credit"), text},
	} {
		w := &siteWriter{lang: pt, part: sitePart, ask: func(sys, ask string) (string, error) {
			if !strings.Contains(sys, "Brazilian Portuguese editor") || !strings.Contains(ask, source) || !strings.Contains(ask, text) {
				t.Errorf("%s: what it was asked: %s", name, ask)
			}
			return c.answer, c.err
		}}
		if got := w.proofread(source, text, ""); got != c.want {
			t.Errorf("%s:\n%s", name, got)
		}
		// A sentence the page had before was read then.
		if got := w.proofread(source, text, text); got != text {
			t.Errorf("%s, in a page that was there:\n%s", name, got)
		}
	}
}

// Of a page whose source changed, the sections that did not change stay letter
// by letter, and each of the others is written beside what it said.
func TestOnlyWhatChangedIsWrittenAgain(t *testing.T) {
	const (
		intro, add = "# Shop\n\nWhat it sells.\n\n", "## Add rows\n\n1. Open **Data**.\n\n"
		share, bye = "## Share\n\nOld words.\n\n", "## Delete\n\nIt goes.\n"
		gone       = "## Gone\n\nNothing.\n\n"
	)
	was := earlier{marks: partMarks(intro + add + share + gone + bye), text: mdpage.Sections("# Loja\n\nO que ela vende.\n\n## Ponha linhas\n\n1. Abra **Data**.\n\n## Divida\n\nPalavras velhas.\n\n## Sumiu\n\nNada.\n\n## Apague\n\nVai embora.")}
	const mine, rows, last = "# Loja\n\nO que ela vende.", "## Ponha linhas\n\n1. Abra **Data**.", "## Apague\n\nVai embora."
	pt, _ := readLang("pt-BR")
	for name, c := range map[string]struct {
		source string
		was    earlier
		want   []string // sections; one that begins with + is written now, and a page with none stays whole
		beside string   // what the first request shows of before
	}{
		"one section":        {intro + add + "## Share\n\nNew words.\n\n" + bye, was, []string{mine, rows, "+## Share\n\nNew words.", last}, "## Divida\n\nPalavras velhas."},
		"a new section":      {intro + "## Look\n\nSee.\n\n" + add + share + bye, was, []string{mine, "+## Look\n\nSee.", rows, "## Divida\n\nPalavras velhas.", last}, ""},
		"another order":      {intro + share + add + bye, was, []string{mine, "## Divida\n\nPalavras velhas.", rows, last}, ""},
		"the beginning":      {"# Shop\n\nWhat it buys.\n\n" + add + bye, was, []string{"+# Shop\n\nWhat it buys.", rows, last}, mine},
		"nothing in common":  {"# Shop\n\nAll new.\n\n## Buy\n\nPay.", was, []string{"+# Shop\n\nAll new.", "+## Buy\n\nPay."}, ""},
		"no marks of before": {intro + add, earlier{}, []string{"+" + strings.TrimSpace(intro), "+" + strings.TrimSpace(add)}, ""},
	} {
		var asks []string
		w := &siteWriter{lang: pt, part: sitePart, ask: func(_, text string) (string, error) {
			asks = append(asks, text)
			source, _ := asked(text)
			return mdpagetest.Other(source), nil
		}}
		got, wrote, wrong, err := w.again("Loja", c.source, partMarks(c.source), c.was)
		var want, names []string
		written := 0
		for _, s := range c.want {
			if n, ok := strings.CutPrefix(s, "+"); ok {
				s = mdpagetest.Other(n)
				names = append(names, sectionName(s))
				written++
			}
			want = append(want, strings.TrimSpace(s))
		}
		if whole := titled(strings.Join(want, "\n\n"), "Loja"); err != nil || len(wrong) > 0 || got != whole {
			t.Errorf("%s: %v %v\n%s\n--- want\n%s", name, err, wrong, got, whole)
		}
		if len(asks) > written || (len(asks) > 0) != (written > 0) {
			t.Errorf("%s: %d requests for %d sections", name, len(asks), written)
		}
		if whole := written == len(c.want); whole != (wrote == nil) || !whole && !slices.Equal(wrote, names) {
			t.Errorf("%s: the sections it says it wrote: %q, not %q", name, wrote, names)
		}
		if len(asks) > 0 && strings.Contains(asks[0], "from an earlier text of the same section") != (c.beside != "") || c.beside != "" && !strings.Contains(asks[0], c.beside+"\n\nKeep, letter by letter") {
			t.Errorf("%s: what it was shown: %s", name, asks[0])
		}
	}
	if partMarks("# Words\n\nAll.\n\n## A to F\n\n| Word | What it means |\n|---|---|\n| App | A screen. |\n") != nil {
		t.Error("the rows of a glossary change sections in another language")
	}
	w := &siteWriter{lang: pt, part: sitePart, ask: func(string, string) (string, error) { return "", errors.New("no credit") }}
	if _, _, _, err := w.again("Loja", intro+add+"## Share\n\nNew words.\n\n"+bye, partMarks(intro+add+"## Share\n\nNew words.\n\n"+bye), was); err == nil {
		t.Error("a section that could not be written was left out in silence")
	}
}

// In another language the words of a glossary begin with other letters: they
// go to the part of the alphabet they belong to.
func TestGlossaryInOrder(t *testing.T) {
	const head = "\n\n| Word | What it means |\n|---|---|\n"
	source := "# Words\n\nEvery term.\n\n## A to F" + head + "| App | A screen. |\n| Draft | Not published. |\n\n## G to P" + head + "| Key | A long password. |\n| [Owner](people.md) | Who made it. |\n\n## Q to Z" + head + "| Step | One action. |\n| Update | A new version. |\n"
	const cap = "\n\n| Palavra | O que significa |\n|---|---|\n"
	text := "# Palavras\n\nCada termo.\n\n## De A a F" + cap + "| App | Uma tela. |\n| Rascunho | Não publicado. |\n\n## De G a P" + cap + "| Chave | Uma senha longa. |\n| [Dono](people.md) | Quem criou. |\n\n## De Q a Z" + cap + "| Passo | Uma ação. |\n| Última versão | A mais nova. |"
	want := "# Palavras\n\nCada termo.\n\n## De A a F" + cap + "| App | Uma tela. |\n| Chave | Uma senha longa. |\n| [Dono](people.md) | Quem criou. |\n\n## De G a P" + cap + "| Passo | Uma ação. |\n\n## De Q a Z" + cap + "| Rascunho | Não publicado. |\n| Última versão | A mais nova. |"
	if got := inOrder(source, text); got != want {
		t.Errorf("in order:\n%s", got)
	}
	for name, c := range map[string][2]string{
		"another alphabet":     {source, strings.Replace(text, "| Passo |", "| Шаг |", 1)},
		"words after a table":  {source, text + "\n\nAnd more."},
		"a section is missing": {source, strings.Replace(text, "## De G a P", "De G a P", 1)},
		"no glossary":          {strings.Replace(source, "## G to P", "## More words", 1), text},
	} {
		if got := inOrder(c[0], c[1]); got != c[1] {
			t.Errorf("%s: it was changed:\n%s", name, got)
		}
	}
	// The one of the guide, in its own language, is in order already.
	words, err := docs.GuideFile("words.md")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.TrimSpace(string(words))
	if got := inOrder(page, page); got != page {
		t.Errorf("the words of the guide are not in alphabetical order:\n%s", got)
	}
}

// A page is told only of the words it has, each with one name.
func TestTermsOfAPage(t *testing.T) {
	pt, _ := readLang("pt-BR")
	fr, _ := readLang("fr")
	w := &siteWriter{lang: pt}
	got := w.terms("Copies of a container share the visits. Publish it, then see its activities.")
	want := "One thing has one name all over the guide, always this one: activity = atividade; container = contêiner; copy of a container = cópia; to publish = publicar."
	if got != want {
		t.Errorf("%s", got)
	}
	if got := w.terms("Nothing of ours."); got != "" {
		t.Errorf("%q", got)
	}
	if got := (&siteWriter{lang: fr}).terms("A container"); got != "" {
		t.Errorf("a language without a list: %q", got)
	}
}

func TestReadLang(t *testing.T) {
	for in, want := range map[string]string{"pt-BR": "pt-BR", "pt_br": "pt-BR", "pt": "pt-BR", "Portuguese": "pt-BR", "Brazilian Portuguese": "pt-BR", "português": "pt-BR",
		"es": "es", "es-MX": "es", "Spanish": "es", "en": "en", "en-US": "en", "English": "en", "fr": "fr", "fr-CA": "fr", "French": "fr", "pt-PT": "pt-pt", "Esperanto": "esperanto"} {
		if got, err := readLang(in); err != nil || got.Code != want {
			t.Errorf("%q: %q (%v), want %q", in, got.Code, err, want)
		}
	}
	for _, in := range []string{"", "xx", "write it well: 100%"} {
		if got, err := readLang(in); err == nil {
			t.Errorf("%q: %+v", in, got)
		}
	}
}

func TestSwapWord(t *testing.T) {
	for _, c := range [][2]string{
		{"orders", "pedidos"}, {"orders_2026 and reorders", "pedidos_2026 and reorders"}, {"`orders`, \"orders\"", "`pedidos`, \"pedidos\""}, {"ordersmith", "ordersmith"}, {"no word", "no word"},
	} {
		if got := swapWord(c[0], "orders", "pedidos"); got != c[1] {
			t.Errorf("%q: %q, want %q", c[0], got, c[1])
		}
	}
}

// What a page names is put in the language of the site before a model sees it.
func TestReady(t *testing.T) {
	pt, _ := readLang("pt-BR")
	titles := map[string]string{"tables.md": "Tabelas", "cli.md": "O comando capi"}
	was := map[string]string{"tables.md": "Tables", "cli.md": "The capi command"}
	got := pt.ready("Press **Save** in **Quote requests**. See [Tables](tables.md#add), [tables](tables.md) and [how](cli.md).\n\nThe orders are in `orders`.\n\n```bash\ncapi table rows orders\n```\n", titles, was)
	want := "Press **Salvar** in **Pedidos de orçamento**. See [Tabelas](tables.md#add), [tabelas](tables.md) and [how](cli.md).\n\nThe orders are in `pedidos`.\n\n```bash\ncapi table rows pedidos\n```\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	fr, _ := readLang("fr")
	if text := "Press **Save** and see `orders`."; fr.ready(text, nil, nil) != text {
		t.Error("a language the screens do not have keeps their names")
	}
}

// What an example says is in the reader's language too, also inside its code.
func TestReadyExamples(t *testing.T) {
	pt, _ := readLang("pt-BR")
	for _, p := range docs.GuidePages() {
		if p.Name != "data" {
			continue
		}
		got := pt.ready(p.Text, nil, nil)
		for _, want := range []string{"`Olá, {{ $json.name }}! Recebemos o seu pedido.`", `"Olá, Ana Lima! Recebemos o seu pedido."`, "$json.phone, 'sem telefone')", "| `sem telefone` |", "| Grãos, Filtros, Canecas |", "`[\"Grãos\",\"Filtros\"]`"} {
			if !strings.Contains(got, want) {
				t.Errorf("the page has no %s", want)
			}
		}
	}
}

// answerIndex answers a request for the index of a site as a model does.
func answerIndex(t *testing.T, text string, f func(*siteIndex)) string {
	t.Helper()
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	var in siteIndex
	if err := json.Unmarshal([]byte(text[i:j+1]), &in); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	each := func(m map[string]siteLine) {
		for k, l := range m {
			m[k] = siteLine{mdpagetest.Words(l.Title), mdpagetest.Words(l.About)}
		}
	}
	in.Title, in.Intro, in.Home = mdpagetest.Words(in.Title), mdpagetest.Other(in.Intro), mdpagetest.Words(in.Home)
	each(in.Groups)
	each(in.Pages)
	if f != nil {
		f(&in)
	}
	out, _ := json.Marshal(in)
	return "Here it is:\n```json\n" + string(out) + "\n```"
}

func TestIndexOfASite(t *testing.T) {
	guide := docs.Guide()
	source := siteIndex{Title: guide.Title, Intro: guide.Intro, Home: "Home", Groups: map[string]siteLine{"1": {"Start here", "The first hour"}},
		Pages: map[string]siteLine{"cli": {"The capi command", "Work from the terminal."}, "tables": {"Tables", "Keep data."}, "apps": {"Apps", "Make screens."}}}
	pt, _ := readLang("pt-BR")
	n := 0
	w := &siteWriter{lang: pt, part: sitePart, notes: "formal", ask: func(sys, text string) (string, error) {
		n++
		if !strings.Contains(sys, "formal") || !strings.Contains(sys, "step = passo") {
			t.Errorf("the model is told what the person asked and the words of the screens:\n%s", sys)
		}
		switch n {
		case 1:
			return answerIndex(t, text, func(i *siteIndex) { i.Pages["cli"] = i.Pages["tables"] }), nil
		case 2:
			if !strings.Contains(text, "have the same title") {
				t.Errorf("the second time it is told what was wrong:\n%s", text)
			}
			text, _, _ = strings.Cut(text, "\n\nYou answered this before")
			return answerIndex(t, text, func(i *siteIndex) { i.Pages["extra"] = siteLine{"One more", "Nobody asked"} }), nil
		}
		return "", errors.New("asked too often")
	}}
	got, err := w.index(source)
	if err != nil || n != 2 || got.Title == "" || got.Home != "Homeez" || got.Groups["1"].Title != "Startez hereez" || got.Pages["cli"].Title != "Theez capiez commandez" || len(got.Pages) != 3 {
		t.Fatalf("%d requests: %+v (%v)", n, got, err)
	}

	// A model with little room gets it in parts, and knows the titles it gave.
	n, w.part = 0, 40
	w.notes = ""
	w.ask = func(_, text string) (string, error) {
		if n++; n == 3 && !strings.Contains(text, "The other pages are already called: Appsez; ") {
			t.Errorf("the third part:\n%s", text)
		}
		body, _, _ := strings.Cut(text, "\n\nThe other pages")
		return answerIndex(t, body, nil), nil
	}
	if got, err := w.index(source); err != nil || n != 3 || len(got.Pages) != 3 || got.Pages["tables"].About != "Keepez dataez." || got.Title == "" {
		t.Fatalf("in parts, %d requests: %+v (%v)", n, got, err)
	}
	if got, err := w.index(siteIndex{Groups: source.Groups}); err != nil || got.Groups["1"].Title == "" {
		t.Fatalf("only groups: %+v (%v)", got, err)
	}
	w.ask = func(string, string) (string, error) { return "I cannot do that.", nil }
	if _, err := w.index(source); err == nil || !strings.Contains(err.Error(), "not a JSON object") {
		t.Fatalf("no index: %v", err)
	}
}

func TestReadIndex(t *testing.T) {
	source := siteIndex{Title: "Guide", Intro: "Read [Tables](tables.md).", Home: "Home", Groups: map[string]siteLine{"1": {"Start", "First"}}, Pages: map[string]siteLine{"a": {"A", "About a"}, "b": {"B", ""}}}
	for name, c := range map[string]struct{ answer, want string }{
		"right":      {`{"title":"Guia","intro":"Leia [Tabelas](tables.md).","home":"Início","groups":{"1":{"title":"Comece","about":"Antes"}},"pages":{"a":{"title":"**A1**","about":"Sobre a"},"b":{"title":"B1"}}}`, ""},
		"no JSON":    {`{"title": }`, "not valid JSON"},
		"no title":   {`{"intro":"x"}`, `"title" is missing`},
		"no link":    {`{"title":"G","intro":"Leia as tabelas.","home":"I"}`, "in the intro"},
		"no page":    {`{"title":"G","intro":"Leia [Tabelas](tables.md).","home":"I","groups":{"1":{"title":"C","about":"x"}},"pages":{"a":{"title":"A1","about":"x"}}}`, `the page "b" has no title`},
		"long title": {fmt.Sprintf(`{"title":"G","intro":"Leia [Tabelas](tables.md).","home":"I","groups":{"1":{"title":%q,"about":"x"}}}`, strings.Repeat("t", 61)), "61 characters"},
		"long line":  {fmt.Sprintf(`{"title":"G","intro":"Leia [Tabelas](tables.md).","home":"I","groups":{"1":{"title":"C","about":%q}}}`, strings.Repeat("t", 301)), "too long"},
		"same title": {`{"title":"G","intro":"Leia [Tabelas](tables.md).","home":"I","groups":{"1":{"title":"C","about":"x"}},"pages":{"a":{"title":"Uma","about":"x"},"b":{"title":"uma"}}}`, "have the same title"},
	} {
		var out siteIndex
		if got := readIndex(c.answer, source, &out); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if name == "right" && out.Pages["a"].Title != "A1" {
			t.Errorf("a title in bold: %+v", out.Pages["a"])
		}
	}
}

// Every page of the guide, written word by word in another language, comes
// out of the writer whole at the first request for each of its parts.
func TestGuideThroughTheWriter(t *testing.T) {
	titles, was := map[string]string{}, map[string]string{}
	for _, p := range docs.GuidePages() {
		titles[p.Name+".md"], was[p.Name+".md"] = mdpagetest.Words(p.Title), p.Title
	}
	for _, p := range docs.GuidePages() {
		w, n := writer(t, "es", func(s, _ string) string { return mdpagetest.Other(s) })
		source := w.lang.ready(p.Text, titles, was)
		_, wrong, err := w.page(p.Title, source)
		if parts := len(mdpage.Parts(source, w.part)); err != nil || len(wrong) > 0 || *n != parts {
			t.Errorf("%s: %d requests for %d parts, wrong %q (%v)", p.Name, *n, parts, wrong, err)
		}
	}
}
