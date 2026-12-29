package mdpage

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Lacks compares a page with the one it was written from (the same page in
// another language, or in other words) and says what is missing, was added
// or is out of place, one line each, for whoever wrote it. Nothing when
// everything is there. translated: the two are in different languages, so a
// sentence that is the same in both was forgotten.
func Lacks(from, page string, translated bool) []string {
	whole, parts := Compare(from, page, translated)
	if whole != "" {
		// Without the same headings what each section holds cannot be
		// compared: the page is looked at as one.
		return append([]string{whole}, lacks(Read(from), Read(page), translated)...)
	}
	var out []string
	sections := Sections(page)
	for i, p := range parts {
		at := ""
		if len(parts) > 1 {
			if at = "before the first heading: "; len(Read(sections[i]).Headings) > 0 {
				at = fmt.Sprintf("under %q: ", Read(sections[i]).Headings[0].Text)
			}
		}
		for _, l := range p {
			out = append(out, at+l)
		}
	}
	return out
}

// Compare is Lacks section by section: what is wrong with each, in the order
// of Sections. whole says that the page has not the headings of its source,
// and then the sections are not compared.
func Compare(from, page string, translated bool) (whole string, parts [][]string) {
	a, b := Sections(from), Sections(page)
	if la, lb := titles(a), titles(b); !sameLevels(a, b) {
		return fmt.Sprintf("the headings are not those of the source, which has %d: %s; the page has %d: %s", len(la), strings.Join(la, " / "), len(lb), strings.Join(lb, " / ")), nil
	}
	parts = make([][]string, len(a))
	for i := range a {
		parts[i] = lacks(Read(a[i]), Read(b[i]), translated)
	}
	return "", parts
}

func lacks(a, b Page, translated bool) (out []string) {
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	count := func(what string, a, b int) {
		if a != b {
			say("the source has %d %s and the page %d", a, what, b)
		}
	}
	count("items in lists", a.Items, b.Items)
	count("blocks of code", len(a.Fences), len(b.Fences))
	count("pictures", len(a.Pictures), len(b.Pictures))
	if len(a.Tables) != len(b.Tables) {
		count("tables", len(a.Tables), len(b.Tables))
	} else {
		for i, t := range a.Tables {
			if t != b.Tables[i] {
				say("a table has %d rows of %d columns in the source and %d rows of %d in the page", t.Rows, t.Columns, b.Tables[i].Rows, b.Tables[i].Columns)
			}
		}
	}
	if !slices.Equal(a.Notes, b.Notes) {
		say("its notes are %s in the source and %s in the page (a note is a quote whose first line is [!TIP], [!NOTE] or [!WARNING], not translated)", list(a.Notes), list(b.Notes))
	}
	// Paragraphs count when nothing above already says what is missing.
	if len(out) == 0 {
		count("paragraphs, items and cells", len(a.Texts), len(b.Texts))
	}
	differ := func(what string, a, b []string, copied string) {
		gone, added := minus(a, b), minus(b, a)
		if len(gone) > 0 {
			say("%s of the source that the page lacks, to be copied letter by letter%s: %s", what, copied, list(gone))
		}
		if len(added) > 0 {
			say("%s that the source does not have: %s", what, list(added))
		}
	}
	differ("code inside sentences", a.Codes, b.Codes, " between ` `")
	differ("words in bold", a.Names, b.Names, "")
	differ("addresses of links", targets(a.Links), targets(b.Links), "")
	if translated {
		if same := untranslated(a, b); len(same) > 0 {
			say("not translated: %s", list(same))
		}
	}
	if n, m := a.Size(), b.Size(); len(out) == 0 && m*2 < n && !dense(b) {
		say("the page says much less than the source (%d characters of text against %d)", m, n)
	}
	return out
}

// Sections cuts a page at its headings, each section beginning with its own.
// Together they are the page.
func Sections(md string) []string {
	var parts []string
	var cur strings.Builder
	eachLine(md, func(line string, at place) {
		if at == prosePlace && headingLine.MatchString(line) && strings.TrimSpace(cur.String()) != "" {
			parts = append(parts, cur.String())
			cur.Reset()
		}
		cur.WriteString(line)
	})
	if strings.TrimSpace(cur.String()) != "" || len(parts) == 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

var (
	headingLine = regexp.MustCompile(`^ {0,3}(#{1,6})\s+\S`)
	fenceLine   = regexp.MustCompile("^\\s*(?:> ?)*\\s*(```+|~~~+)\\s*([^`]*)$")
)

// place is where a line of a page is.
type place int

const (
	prosePlace place = iota
	fenceOpens
	inFence
	fenceCloses
)

// eachLine goes through a page line by line, saying where each one is.
func eachLine(md string, f func(line string, at place)) {
	fence := ""
	for _, line := range strings.SplitAfter(md, "\n") {
		if line == "" {
			continue
		}
		m := fenceLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		switch {
		case fence == "" && m != nil:
			fence = m[1]
			f(line, fenceOpens)
		case fence == "":
			f(line, prosePlace)
		case m != nil && m[1][0] == fence[0] && len(m[1]) >= len(fence) && strings.TrimSpace(m[2]) == "":
			fence = ""
			f(line, fenceCloses)
		default:
			f(line, inFence)
		}
	}
}

func titles(parts []string) []string {
	var out []string
	for _, p := range parts {
		for _, h := range Read(p).Headings {
			out = append(out, strings.Repeat("#", h.Level)+" "+h.Text)
		}
	}
	return out
}

func sameLevels(a, b []string) bool {
	return slices.EqualFunc(a, b, func(a, b string) bool {
		m, n := headingLine.FindStringSubmatch(a), headingLine.FindStringSubmatch(b)
		return (m == nil) == (n == nil) && (m == nil || m[1] == n[1])
	})
}

// minus are the texts of a that b does not have, counting how many times.
func minus(a, b []string) []string {
	left := map[string]int{}
	for _, x := range b {
		left[x]++
	}
	var out []string
	for _, x := range a {
		if left[x] > 0 {
			left[x]--
		} else {
			out = append(out, x)
		}
	}
	return out
}

func targets(ls []Link) (out []string) {
	for _, l := range ls {
		out = append(out, l.To)
	}
	return out
}

// list writes up to a dozen texts, and how many more there are.
func list(texts []string) string {
	if len(texts) == 0 {
		return "none"
	}
	const most = 12
	var out []string
	for i, t := range texts {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(texts)-most))
			break
		}
		if r := []rune(t); len(r) > 120 {
			t = string(r[:120]) + "…"
		}
		out = append(out, "`"+t+"`")
	}
	return strings.Join(out, ", ")
}

var sentenceEnd = regexp.MustCompile(`[.!?:;]\s+`)

// untranslated are the sentences the page has as the source does. Names and
// code are the same everywhere, so only what has several plain words counts.
func untranslated(a, b Page) (out []string) {
	have := strings.ToLower(strings.Join(b.Said, "\n"))
	for _, t := range a.Said {
		for _, s := range sentenceEnd.Split(t, -1) {
			if s = strings.Trim(s, " .!?:;"); plainWords(s) >= 5 && strings.Contains(have, strings.ToLower(s)) {
				out = append(out, s)
			}
		}
	}
	for i, f := range a.Fences {
		if i >= len(b.Fences) {
			break
		}
		body := "\n" + b.Fences[i].Body + "\n"
		for _, l := range strings.Split(f.Body, "\n") {
			_, note := bare(f.Info, l)
			if prose(f) {
				note = l
			}
			if plainWords(note) >= 4 && strings.Contains(body, note+"\n") {
				out = append(out, strings.TrimSpace(note))
			}
		}
	}
	return out
}

// plainWords counts the words of a sentence that are not names, numbers nor
// code: those that begin with a small letter.
func plainWords(s string) (n int) {
	for _, w := range strings.Fields(s) {
		if r := []rune(strings.Trim(w, `"'(),.“”‘’`)); len(r) > 0 && unicode.IsLower(r[0]) && !strings.ContainsAny(w, "_/={}<>$@.:") {
			n++
		}
	}
	return n
}

// dense reports a page in a script that says in a few characters what others
// write in many (Chinese, Japanese, Korean).
func dense(p Page) bool {
	n, all := 0, 0
	for _, t := range p.Texts {
		for _, r := range t {
			all++
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
				n++
			}
		}
	}
	return n*5 > all
}

// comments are how each language of code begins a comment.
var comments = map[string]*regexp.Regexp{}

func init() {
	hash, slashes, dashes := regexp.MustCompile(`(^|\s)#($|[^!].*$)`), regexp.MustCompile(`(^|\s)//.*$`), regexp.MustCompile(`(^|\s)--($|\s.*$)`)
	for _, l := range []string{"bash", "sh", "shell", "console", "yaml", "yml", "python", "py", "toml", "ini", "conf", "dockerfile", "docker", "ruby", "make", "nginx", "env"} {
		comments[l] = hash
	}
	for _, l := range []string{"js", "javascript", "ts", "typescript", "go", "java", "c", "cpp", "rust", "php", "kotlin", "swift", "jsonc", "css"} {
		comments[l] = slashes
	}
	comments["sql"], comments["lua"] = dashes, dashes
}

// bare is a line of code without its comment, and the comment.
func bare(info, line string) (code, comment string) {
	lang, _, _ := strings.Cut(strings.ToLower(info), " ")
	re := comments[lang]
	if re == nil {
		return line, ""
	}
	at := re.FindStringIndex(line)
	if at == nil {
		return strings.TrimRight(line, " \t"), ""
	}
	return strings.TrimRight(line[:at[0]], " \t"), line[at[0]:]
}

// prose reports a block that holds sentences and not code: a request to copy,
// a message to send. What a program prints may read as a sentence too, and is
// marked "text output".
func prose(f Fence) bool {
	if f.Info != "" && f.Info != "text" && f.Info != "txt" {
		return false
	}
	some := false
	for _, l := range strings.Split(f.Body, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if !strings.ContainsAny(l[len(l)-1:], ".!?") || plainWords(l) < 4 {
			return false
		}
		some = true
	}
	return some
}

// sameCode reports whether two blocks are the same code, whatever their
// comments say; a block of sentences may be written in any words.
func sameCode(a, b Fence) bool {
	if prose(a) {
		return strings.TrimSpace(b.Body) != ""
	}
	la, lb := strings.Split(a.Body, "\n"), strings.Split(b.Body, "\n")
	return slices.EqualFunc(la, lb, func(x, y string) bool {
		x, _ = bare(a.Info, x)
		y, _ = bare(a.Info, y)
		return x == y
	})
}
