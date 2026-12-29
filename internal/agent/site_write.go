package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"capivaraflow/docs"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/mdpage"
)

// siteWriter has a model write pages in another language, one request for
// each, and holds every page against the one it was written from: a model
// that translates forty pages leaves out a row here and a command there, and
// says it is done all the same.
type siteWriter struct {
	// ask sends one request to the model and gives its answer.
	ask       func(system, text string) (string, error)
	lang      siteLang
	notes     string // what the person asked about how it is written
	part      int    // how many characters of a page are written at once
	readTwice bool   // each page is read again beside its source (proofread)
}

// siteLang is the language of a site.
type siteLang struct {
	Code  string // en, pt-BR, es, or the name it was asked by
	Name  string // what the model is told
	Voice string // how it speaks to the reader
}

var siteLangs = []siteLang{
	{"en", "English", ""},
	{"pt-BR", "Brazilian Portuguese", `Call the reader "você". Use the words of Brazil ("celular", "senha", "tela", "clique"), never those of Portugal. capivaraflow is masculine: "o capivaraflow", "do capivaraflow".`},
	{"es", "Spanish", `Speak to the reader as "tú" ("abre", "elige", "tu servidor"), never "usted" nor "vos". capivaraflow is masculine and takes no article: "capivaraflow guarda tus datos".`},
}

var otherLangs = map[string]string{"fr": "French", "de": "German", "it": "Italian", "nl": "Dutch", "pl": "Polish", "ro": "Romanian", "cs": "Czech", "sv": "Swedish",
	"da": "Danish", "nb": "Norwegian", "fi": "Finnish", "hu": "Hungarian", "el": "Greek", "tr": "Turkish", "ru": "Russian", "uk": "Ukrainian", "ar": "Arabic", "he": "Hebrew",
	"hi": "Hindi", "id": "Indonesian", "vi": "Vietnamese", "th": "Thai", "ja": "Japanese", "ko": "Korean", "zh": "Chinese (simplified)", "pt-pt": "European Portuguese"}

// ownNames are the names of the languages of the screens in those languages.
var ownNames = map[string]string{"português": "pt-br", "portugues": "pt-br", "português do brasil": "pt-br", "português brasileiro": "pt-br",
	"español": "es", "espanol": "es", "castellano": "es", "espanhol": "es", "inglês": "en", "ingles": "en", "inglés": "en"}

var langName = regexp.MustCompile(`^\p{L}[\p{L} ()-]{1,38}$`)

// readLang reads the language a model asked for: a code (pt-BR, es, fr) or a
// name in English.
func readLang(v string) (siteLang, error) {
	v = strings.TrimSpace(v)
	key := strings.ToLower(strings.ReplaceAll(v, "_", "-"))
	if code := ownNames[key]; code != "" {
		key = code
	}
	if name := otherLangs[key]; name != "" {
		return siteLang{Code: key, Name: name}, nil
	}
	for _, l := range siteLangs {
		code, _, _ := strings.Cut(strings.ToLower(l.Code), "-")
		if key == code || strings.HasPrefix(key, code+"-") || key == strings.ToLower(l.Name) || strings.HasSuffix(strings.ToLower(l.Name), " "+key) {
			return l, nil
		}
	}
	for code, name := range otherLangs {
		if strings.HasPrefix(key, code+"-") || strings.EqualFold(v, name) {
			return siteLang{Code: code, Name: name}, nil
		}
	}
	if !langName.MatchString(v) || utf8.RuneCountInString(v) < 4 {
		return siteLang{}, fmt.Errorf("language: say which one the site is written in: pt-BR, es, en, or another by its code or its name in English")
	}
	return siteLang{Code: key, Name: v}, nil
}

// system tells the model how a page is written. It is the same for every
// page of a site, so providers keep it from one request to the next.
func (w *siteWriter) system() string {
	var b strings.Builder
	fmt.Fprintf(&b, `You translate the pages of a guide from English into %[1]s. Who reads it wants to learn to use a program: some have never seen a server, some work with them every day.

How it is written:
- It says all that the source says and nothing else: every paragraph, step, row, note and example, in the same order. Nothing is summed up, explained further or left out.
- It reads as if it had been written in %[1]s by somebody who explains things well: plain words, short sentences, the order of words that is natural in that language. Never word by word.
`, w.lang.Name)
	if w.lang.Voice != "" {
		b.WriteString("- " + w.lang.Voice + "\n")
	}
	b.WriteString(`
What is copied letter by letter:
- What is **in bold**. It is the name of something on the screen and is in the reader's language already: copy it with its asterisks even if you would word it otherwise. Nothing else goes in bold.
- What is between ` + "` `" + `, and the address of a link, the part between ( ). The words of a link, between [ ], are translated.
- Code, between lines of ` + "```" + `, with the word that follows the first of them (bash, yaml, text…). In it only the comments, after # or //, are translated; and a block that holds a request or a message written by a person, in plain sentences, is translated whole.
- Names of people, companies and products.

What keeps its shape:
- As many headings as the source, each with as many #. As many steps, items, rows and columns.
- A note is a quote whose first line is [!TIP], [!NOTE] or [!WARNING]: that line stays as it is.

You answer with the text in Markdown, from its first line to its last, and with nothing before or after it.`)
	if w.notes != "" {
		b.WriteString("\n\nThe person who asked for the site also said: " + w.notes)
	}
	return b.String()
}

// term is a word of the guide and what a language calls it.
type term struct {
	en, here string
	stem     string         // what a text in lower case has whenever one of these is in it: quick to look for
	said     *regexp.Regexp // the word in an English text
	left     *regexp.Regexp // the word where a text of the language left it in English; nil when it has the same word
}

// falseFriends are English words that mean something else in a language
// ("role a página" is to scroll it).
var falseFriends = map[string][]string{"pt-BR": {"role"}}

// slips are mistakes a language invites, and what to write in their place: a
// model gives the name of the product the gender of the capybara in it, and
// the canvas that of a screen.
var slips = map[string][]struct {
	said *regexp.Regexp
	why  string
}{
	"pt-BR": {
		{regexp.MustCompile(`(?i)(?:^|\PL)(?:a|da|na|à|pela|uma|esta|essa|desta|dessa|nesta|nessa) capivaraflow(?:\PL|$)`), `capivaraflow is masculine: "o capivaraflow", "do capivaraflow"`},
		{regexp.MustCompile(`(?i)(?:^|\PL)(?:a|da|na|à|pela|uma|esta|essa|desta|dessa|nesta|nessa) canvas(?:\PL|$)`), `canvas is masculine: "o canvas", "no canvas"`},
	},
	"es": {{regexp.MustCompile(`(?i)(?:^|\PL)(?:la|una|esta|esa) capivaraflow(?:\PL|$)`), `capivaraflow takes no article: "capivaraflow", "de capivaraflow"`}},
}

var langTerms sync.Map // the code of a language → []term

func termsOf(code string) []term {
	if v, ok := langTerms.Load(code); ok {
		return v.([]term)
	}
	var out []term
	words := docs.Words().Terms
	for _, en := range slices.Sorted(maps.Keys(words)) {
		here := words[en][code]
		if here == "" {
			continue
		}
		// "to publish" is said "publish", and "copy of a container" "copy".
		word, _, _ := strings.Cut(strings.TrimPrefix(en, "to "), " of a ")
		stem, many := word, word+"s?"
		if v, ok := strings.CutSuffix(word, "y"); ok && !strings.HasSuffix(v, "e") {
			stem, many = v, v+"(?:y|ies)"
		}
		first, n := utf8.DecodeRuneInString(many)
		// With a capital in the middle of a sentence, or with a hyphen, it is
		// part of a name (Server-Sent Events).
		left := regexp.MustCompile(`(?m)(?:^|[^\p{L}-])` + many + `(?:[^\p{L}-]|$)|(?:^[\s>#*|-]*(?:\d+\. )?|[|.!?:] +)` +
			string(unicode.ToUpper(first)) + many[n:] + `(?:[^\p{L}-]|$)`)
		t := term{en: en, here: here, stem: strings.ToLower(stem), said: regexp.MustCompile(`(?i)(?:^|\PL)` + many + `(?:\PL|$)`)}
		if !left.MatchString(here) && !slices.Contains(falseFriends[code], en) {
			t.left = left
		}
		out = append(out, t)
	}
	langTerms.Store(code, out)
	return out
}

// terms lists what the language of the site calls the things a text speaks of:
// one thing has one name in all of it.
func (w *siteWriter) terms(text string) string {
	var out []string
	low := strings.ToLower(text)
	for _, t := range termsOf(w.lang.Code) {
		if strings.Contains(low, t.stem) && t.said.MatchString(text) {
			out = append(out, t.en+" = "+t.here)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "One thing has one name all over the guide, always this one: " + strings.Join(out, "; ") + "."
}

// ready puts what a page of the guide names in the language of the site: the
// names on the screen, the made-up names of the examples, in the text and in
// the code, and the titles of the pages it links to (titles: by their file).
func (l siteLang) ready(text string, titles map[string]string, was map[string]string) string {
	examples := docs.Words().Examples
	for _, en := range slices.SortedFunc(maps.Keys(examples), func(a, b string) int { return len(b) - len(a) }) {
		name := examples[en][l.Code]
		if name == "" {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(en); unicode.IsUpper(r) {
			text = swapWord(text, en, name)
			continue
		}
		// An everyday word is a name only where it is code.
		text = mdpage.Code(text, func(_, code string) string { return swapWord(code, en, name) })
	}
	names := docs.ScreenNames()
	text = mdpage.Names(text, func(n string) string {
		if v := names[n][l.Code]; v != "" {
			return v
		}
		return n
	})
	return mdpage.Words(text, func(words, to string) string {
		file, _, _ := strings.Cut(to, "#")
		title := titles[file]
		if title == "" || !strings.EqualFold(words, was[file]) {
			return words
		}
		if a, _ := utf8.DecodeRuneInString(words); unicode.IsLower(a) {
			r, n := utf8.DecodeRuneInString(title)
			title = string(unicode.ToLower(r)) + title[n:]
		}
		return title
	})
}

// swapWord changes a word for another where it stands alone: "orders" also in
// "orders_2026", never in "reorders".
func swapWord(s, old, by string) string {
	var out strings.Builder
	for {
		i := strings.Index(s, old)
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+len(old):])
		out.WriteString(s[:i])
		if unicode.IsLetter(before) || unicode.IsLetter(after) {
			out.WriteString(old)
		} else {
			out.WriteString(by)
		}
		s = s[i+len(old):]
	}
}

// siteTries is how many times a part of a page that lacks something is asked
// for again.
const siteTries = 2

// page writes a page from its source, ready for this language, and says what
// is still wrong with it, if anything.
func (w *siteWriter) page(title, source string) (string, []string, error) {
	var out, wrong []string
	parts := mdpage.Parts(titled(source, title), w.part)
	for i, p := range parts {
		about := fmt.Sprintf("the page %q", title)
		if len(parts) > 1 {
			about = fmt.Sprintf("part %d of %d of the page %q", i+1, len(parts), title)
		}
		text, left, err := w.piece(about, p, "")
		if err != nil {
			return "", nil, err
		}
		if w.readTwice {
			text = w.proofread(p, text, "")
		}
		out, wrong = append(out, text), append(wrong, left...)
	}
	return titled(inOrder(source, strings.Join(out, "\n\n")), title), wrong, nil
}

// again writes a page whose source changed. The sections that did not change
// (marks: those of the source now) stay letter by letter, with their headings
// and so the addresses that lead to them; the others are written beside what
// they said. wrote names these, and is nil when the page is written whole, as
// one of which nothing is known.
func (w *siteWriter) again(title, source string, marks []string, was earlier) (page string, wrote, wrong []string, err error) {
	from, kept := mdpage.Sections(titled(source, title)), 0
	at := map[string][]int{} // where a section with this mark is in the page of before
	for i, m := range was.marks {
		at[m] = append(at[m], i)
	}
	same, used := make([]int, len(marks)), make([]bool, len(was.marks))
	for i, m := range marks {
		if same[i] = -1; len(at[m]) > 0 {
			same[i], at[m] = at[m][0], at[m][1:]
			used[same[i]] = true
			kept++
		}
	}
	if kept == 0 || slices.Equal(marks, was.marks) || len(marks) != len(from) {
		page, wrong, err = w.page(title, source)
		return page, nil, wrong, err
	}
	var out []string
	wrote = []string{}
	next := 0 // the section of before that would come now
	for i, s := range from {
		if j := same[i]; j >= 0 {
			out, next = append(out, strings.TrimSpace(was.text[j])), j+1
			continue
		}
		old := ""
		if next < len(used) && !used[next] {
			old, used[next] = strings.TrimSpace(was.text[next]), true
			next++
		}
		text, left, err := w.piece(fmt.Sprintf("a section of the page %q", title), s, old)
		if err != nil {
			return "", nil, nil, err
		}
		if w.readTwice {
			text = w.proofread(s, text, old)
		}
		out, wrote, wrong = append(out, text), append(wrote, sectionName(text)), append(wrong, left...)
	}
	return titled(strings.Join(out, "\n\n"), title), wrote, wrong, nil
}

// sectionName is what people call a section: its heading, or the beginning of
// the page.
func sectionName(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if level := len(first) - len(strings.TrimLeft(first, "#")); level < 2 {
		return "the beginning"
	}
	return strings.TrimSpace(strings.TrimLeft(first, "#"))
}

var stretch = regexp.MustCompile(`^## ([A-Z]) to [A-Z]\s*$`)

// inOrder puts the words of a glossary in alphabetical order again: in another
// language each begins with another letter. A glossary is a page whose
// sections are stretches of the alphabet ("A to C"), each with its table.
func inOrder(source, text string) string {
	from, to := mdpage.Sections(strings.TrimSpace(source)), mdpage.Sections(strings.TrimSpace(text))
	if len(from) != len(to) || len(from) < 3 {
		return text
	}
	type row struct{ key, line string }
	var rows []row
	starts, tops := make([]string, len(from)), make([]string, len(from))
	for i := 1; i < len(from); i++ {
		first, _, _ := strings.Cut(from[i], "\n")
		m := stretch.FindStringSubmatch(first)
		if m == nil {
			return text
		}
		starts[i] = strings.ToLower(m[1])
		n := 0
		for line := range strings.Lines(to[i]) {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "|") {
				if n > 0 && line != "" {
					return text // something after its table
				}
				tops[i] += line + "\n"
				continue
			}
			if n++; n <= 2 { // the names of the columns and the line under them
				tops[i] = strings.TrimRight(tops[i], "\n") + map[int]string{1: "\n\n", 2: "\n"}[n] + line
				continue
			}
			word, _, _ := strings.Cut(strings.TrimPrefix(line, "|"), "|")
			key := domain.SlugOf(mdpage.Prose(strings.Trim(word, " *`")))
			if key[0] < 'a' || key[0] > 'z' || key == "app" && !strings.Contains(strings.ToLower(word), "app") {
				return text // an alphabet with other letters has another order
			}
			rows = append(rows, row{key, line})
		}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return strings.Compare(a.key, b.key) })
	out := []string{strings.TrimSpace(to[0])}
	for i := 1; i < len(from); i++ {
		part := strings.TrimSpace(tops[i])
		for _, r := range rows {
			if (i == 1 || r.key[:1] >= starts[i]) && (i == len(from)-1 || r.key[:1] < starts[i+1]) {
				part += "\n" + r.line
			}
		}
		out = append(out, part)
	}
	return strings.Join(out, "\n\n")
}

// titled gives a page the title it has in the menu.
func titled(page, title string) string {
	page = strings.TrimSpace(page)
	if first, rest, ok := strings.Cut(page, "\n"); ok && strings.HasPrefix(first, "# ") {
		return "# " + title + "\n" + rest
	}
	return page
}

// proofread has the model read what it wrote beside the source: also one that
// writes well swaps a meaning here and there ("signs you out" became "closes
// your account"). It only names the sentences to change, so nothing that was
// right gets lost, and a change that takes away something of the source is
// not made, nor one in a sentence that was in the page before (old).
func (w *siteWriter) proofread(source, text, old string) string {
	answer, err := w.ask(fmt.Sprintf(`You are a careful %[1]s editor. You get a page of a guide in English and its version in %[1]s, and you look for sentences of the version that are wrong:
- they say something else than the source, or leave out part of what it says;
- they have a mistake of grammar, or a word is missing;
- a native speaker would stumble over them, because they were translated word by word;
- a word stayed in English though %[1]s has one of its own for it.
Do not touch what is only a matter of taste, nor anything that is in bold, between backquotes, in a link's address or in a block of code.

Answer with a JSON list, one entry for each sentence to change: {"is": "the sentence exactly as it is in the version, with its Markdown", "should": "the same sentence put right", "why": "a few words"}. When nothing is wrong, answer [].`, w.lang.Name),
		strings.TrimSpace(fmt.Sprintf("The source:\n\n%s\n\n---\n\nThe version in %s:\n\n%s\n\n---\n\n%s", strings.TrimSpace(source), w.lang.Name, text, w.terms(source))))
	i, j := strings.Index(answer, "["), strings.LastIndex(answer, "]")
	var list []struct{ Is, Should string }
	if err != nil || i < 0 || j < i || json.Unmarshal([]byte(answer[i:j+1]), &list) != nil {
		return text // the page is whole without a second reading
	}
	was := weight(w.wrong(source, text))
	for _, c := range list {
		is, should := strings.TrimSpace(c.Is), strings.TrimSpace(c.Should)
		if is == "" || should == "" || strings.Count(text, is) != 1 || len(should) > 2*len(is)+80 || strings.Contains(old, is) {
			continue
		}
		now := strings.Replace(text, is, should, 1)
		if n := weight(w.wrong(source, now)); n <= was {
			text, was = now, n
		}
	}
	return text
}

// piece writes some sections of a page and has mended those that lack
// something. When the headings do not come out as they are in the source,
// each section is written by itself. old is what was written from an earlier
// text of the same section, if anything: what it says and still holds stays.
func (w *siteWriter) piece(about, source, old string) (string, []string, error) {
	sys := w.system()
	ask := strings.TrimSpace(fmt.Sprintf("This is %s:\n\n%s\n\nWrite it in %s. %s", about, strings.TrimSpace(source), w.lang.Name, w.terms(source)))
	if old != "" {
		ask += "\n\nThis is how it was written from an earlier text of the same section:\n\n" + old +
			"\n\nKeep, letter by letter, the heading, the sentences and the rows of it that still say what the section says now. Write anew only what is new or says something else, and leave out what the section no longer has."
	}
	answer, err := w.ask(sys, ask)
	if err != nil {
		return "", nil, err
	}
	text := mdpage.Mend(source, answer)
	from := mdpage.Sections(source)
	whole, _ := mdpage.Compare(source, text, true)
	if whole != "" && len(from) > 1 {
		var out, wrong []string
		for _, s := range from {
			t, left, err := w.piece("a section of "+strings.TrimPrefix(about, "a section of "), s, "")
			if err != nil {
				return "", nil, err
			}
			out, wrong = append(out, t), append(wrong, left...)
		}
		return strings.Join(out, "\n\n"), wrong, nil
	}
	got := []string{text}
	if whole == "" {
		got = mdpage.Sections(text)
	}
	var wrong []string
	for i, s := range from {
		bad := w.wrong(s, got[i])
		for try := 0; len(bad) > 0 && try < siteTries; try++ {
			answer, err := w.ask(sys, fmt.Sprintf("This is a section of a page:\n\n%s\n\nThis is how it was written in %s:\n\n%s\n\nWhat is wrong with it:\n- %s\n\nWrite this section again in %[2]s, all of it, with that put right. %[5]s",
				strings.TrimSpace(s), w.lang.Name, strings.TrimSpace(got[i]), strings.Join(bad, "\n- "), w.terms(s)))
			if err != nil {
				return "", nil, err
			}
			again := mdpage.Mend(s, answer)
			if left := w.wrong(s, again); weight(left) < weight(bad) {
				got[i], bad = again, left
			}
		}
		got[i] = strings.TrimSpace(got[i])
		wrong = append(wrong, bad...)
	}
	return strings.Join(got, "\n\n"), wrong, nil
}

// weight is about how much is wrong, to choose between two attempts.
func weight(wrong []string) int { return len(strings.Join(wrong, "\n")) }

var quotedText = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”|«[^»\n]*»`)

// wrong says what a section lacks of its source, which words of the screens
// were left in English, and the slips of the language in it.
func (w *siteWriter) wrong(source, text string) []string {
	out := mdpage.Lacks(source, text, true)
	prose := quotedText.ReplaceAllString(mdpage.Prose(text), " ")
	low := strings.ToLower(prose)
	var left []string
	for _, t := range termsOf(w.lang.Code) {
		if t.left != nil && strings.Contains(low, t.stem) && t.left.MatchString(prose) {
			left = append(left, fmt.Sprintf("%q is %q here", t.en, t.here))
		}
	}
	if len(left) > 0 {
		out = append(out, "words left in English: "+strings.Join(left, ", "))
	}
	for _, s := range slips[w.lang.Code] {
		if s.said.MatchString(prose) {
			out = append(out, s.why)
		}
	}
	return out
}

// siteIndex is what a site shows of its pages before one opens them: names,
// a line about each, the groups of the menu.
type siteIndex struct {
	Title string `json:"title,omitempty"`
	Intro string `json:"intro,omitempty"`
	Home  string `json:"home,omitempty"` // what the first page is called in the menu
	// By a key of the source: the group's number, the page's file.
	Groups map[string]siteLine `json:"groups,omitempty"`
	Pages  map[string]siteLine `json:"pages"`
}

type siteLine struct {
	Title string `json:"title"`
	About string `json:"about"`
}

// index writes the names of a site in its language, all in one request where
// the model has room for that, so that they go together.
func (w *siteWriter) index(source siteIndex) (siteIndex, error) {
	if source.Groups == nil {
		source.Groups = map[string]siteLine{}
	}
	out := siteIndex{Groups: map[string]siteLine{}, Pages: map[string]siteLine{}}
	part := siteIndex{Title: source.Title, Intro: source.Intro, Home: source.Home, Groups: source.Groups, Pages: map[string]siteLine{}}
	names := slices.Sorted(maps.Keys(source.Pages))
	for i, n := range names {
		part.Pages[n] = source.Pages[n]
		if b, _ := json.Marshal(part); i < len(names)-1 && len(b) < w.part*3/2 {
			continue
		}
		if err := w.indexPart(part, &out); err != nil {
			return out, err
		}
		part = siteIndex{Pages: map[string]siteLine{}}
	}
	if len(names) == 0 {
		return out, w.indexPart(part, &out)
	}
	return out, nil
}

func (w *siteWriter) indexPart(source siteIndex, all *siteIndex) error {
	in, _ := json.MarshalIndent(source, "", " ")
	sys := fmt.Sprintf(`You translate the index of a guide about a program from English into %s: its title, its opening words, the groups of its pages, and the title and a line about each page. Who reads it wants to find the page they need: some have never seen a server, some work with them every day.
- A title is short and says what one will do or find, as a person would say it, with a capital letter only at its beginning and in names. Two pages never have the same title.
- "about" is a line of plain text, at most 160 characters.
- "intro" is Markdown: its links keep their addresses, and their words are the titles you gave to those pages.
`, w.lang.Name)
	if w.lang.Voice != "" {
		sys += "- " + w.lang.Voice + "\n"
	}
	if t := w.terms(string(in)); t != "" {
		sys += "- " + t + "\n"
	}
	if w.notes != "" {
		sys += "- The person who asked for the site also said: " + w.notes + "\n"
	}
	sys += `You get a JSON object and answer with the same object, the same keys, and only the values translated: no other text.`
	text := string(in)
	if len(all.Pages) > 0 {
		var taken []string
		for _, l := range all.Pages {
			taken = append(taken, l.Title)
		}
		sort.Strings(taken)
		text += "\n\nThe other pages are already called: " + strings.Join(taken, "; ") + "."
	}
	ask, why := text, ""
	for try := 0; try <= siteTries; try++ {
		answer, err := w.ask(sys, ask)
		if err != nil {
			return err
		}
		var out siteIndex
		if why = readIndex(answer, source, &out); why == "" {
			if source.Title != "" {
				all.Title, all.Intro, all.Home = out.Title, out.Intro, out.Home
			}
			// Only what was asked for: a model may add keys of its own.
			for k := range source.Groups {
				all.Groups[k] = out.Groups[k]
			}
			for k := range source.Pages {
				all.Pages[k] = out.Pages[k]
			}
			return nil
		}
		ask = fmt.Sprintf("%s\n\nYou answered this before, and it was not right: %s. Answer again with the whole object.", text, why)
	}
	return errors.New("the model did not write the index of the site as asked: " + why)
}

// readIndex reads what the model answered to index, and says what is wrong
// with it ("" when nothing is).
func readIndex(answer string, source siteIndex, out *siteIndex) string {
	i, j := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if i < 0 || j < i {
		return "it is not a JSON object"
	}
	if err := json.Unmarshal([]byte(answer[i:j+1]), out); err != nil {
		return "it is not valid JSON: " + err.Error()
	}
	for _, t := range []struct{ what, was, is string }{{"title", source.Title, out.Title}, {"intro", source.Intro, out.Intro}, {"home", source.Home, out.Home}} {
		if t.was != "" && strings.TrimSpace(t.is) == "" {
			return fmt.Sprintf("%q is missing", t.what)
		}
	}
	if source.Intro != "" {
		out.Intro = strings.TrimSpace(mdpage.Mend(source.Intro, out.Intro))
		if l := mdpage.Lacks(source.Intro, out.Intro, true); len(l) > 0 {
			return "in the intro, " + strings.Join(l, "; ")
		}
	}
	for _, kind := range []struct {
		what    string
		was, is map[string]siteLine
		most    int
	}{{"group", source.Groups, out.Groups, 60}, {"page", source.Pages, out.Pages, 80}} {
		seen := map[string]string{}
		for _, k := range slices.Sorted(maps.Keys(kind.was)) {
			l := kind.is[k]
			l.Title, l.About = strings.Trim(strings.TrimSpace(l.Title), "*`\""), strings.Join(strings.Fields(l.About), " ")
			if l.Title == "" || l.About == "" && kind.was[k].About != "" {
				return fmt.Sprintf("the %s %q has no title or no line about it", kind.what, k)
			}
			if n := utf8.RuneCountInString(l.Title); n > kind.most {
				return fmt.Sprintf("the title of the %s %q has %d characters: at most %d", kind.what, k, n, kind.most)
			}
			if utf8.RuneCountInString(l.About) > 300 {
				return fmt.Sprintf("the line about the %s %q is too long", kind.what, k)
			}
			if other := seen[strings.ToLower(l.Title)]; other != "" {
				return fmt.Sprintf("the %ss %q and %q have the same title", kind.what, other, k)
			}
			seen[strings.ToLower(l.Title)] = k
			kind.is[k] = l
		}
	}
	return ""
}
