package mdpage

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

var (
	// A link or a picture: its mark, its words, its address.
	linkMark = regexp.MustCompile(`(!?)\[((?:[^\[\]]|\[[^\[\]]*\])*)\]\(([^()\s]+)\)`)
	noteLine = regexp.MustCompile(`(?m)^(\s*>\s*)\[!([^\]\n]+)\]`)
	codeSpan = regexp.MustCompile("`+[^`\n]*`+")
)

// Mend puts right in a page what can be known from the one it was written
// from, without asking its writer again: what was written around the page
// leaves, blocks of code are again the source's unless only their comments
// changed, and so are the addresses of pictures and links and the marks of
// notes, when there are as many of them.
func Mend(from, page string) string {
	page = strings.TrimSpace(strings.ReplaceAll(page, "\r\n", "\n"))
	a := Read(from)
	page = unwrap(a, page)
	page = mendFences(a, page)
	b := Read(page)
	if len(a.Notes) == strings.Count(noteLine.ReplaceAllString(page, "\x00"), "\x00") && !slices.Equal(a.Notes, b.Notes) {
		n := 0
		page = noteLine.ReplaceAllStringFunc(page, func(m string) string {
			n++
			return noteLine.FindStringSubmatch(m)[1] + "[!" + a.Notes[n-1] + "]"
		})
	}
	pictures, links := targets(a.Pictures), targets(a.Links)
	page = mendTargets(page, true, pictures, len(b.Pictures))
	page = mendTargets(page, false, links, len(b.Links))
	return page + "\n"
}

// unwrap takes a page out of the block of code it was put in, and leaves
// out words before its first heading when the source begins with one.
func unwrap(a Page, page string) string {
	if lines := strings.Split(page, "\n"); len(lines) > 2 {
		first := fenceLine.FindStringSubmatch(lines[0])
		if info := strings.ToLower(strings.TrimSpace(orEmpty(first, 2))); first != nil && (info == "" || info == "markdown" || info == "md") && strings.TrimSpace(lines[len(lines)-1]) == first[1] {
			page = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	if len(a.Headings) == 0 || a.Before != "" {
		return page
	}
	var out strings.Builder
	begun := false
	eachLine(page, func(line string, at place) {
		begun = begun || at == prosePlace && headingLine.MatchString(line)
		if begun {
			out.WriteString(line)
		}
	})
	if !begun {
		return page
	}
	return strings.TrimSpace(out.String())
}

func orEmpty(m []string, i int) string {
	if i < len(m) {
		return m[i]
	}
	return ""
}

// mendFences gives each block of code its text and its language in the
// source, unless only comments or sentences changed.
func mendFences(a Page, page string) string {
	b := Read(page)
	if len(a.Fences) == 0 || len(a.Fences) != len(b.Fences) {
		return page
	}
	n := -1
	var out strings.Builder
	eachLine(page, func(line string, at place) {
		switch at {
		case prosePlace:
			out.WriteString(line)
		case fenceOpens: // the whole block at once
			n++
			mark := fenceLine.FindStringSubmatch(strings.TrimRight(line, "\n"))[1]
			pre := line[:strings.Index(line, mark)]
			body := b.Fences[n].Body
			if !sameCode(a.Fences[n], b.Fences[n]) {
				body = a.Fences[n].Body
			}
			out.WriteString(pre + mark + a.Fences[n].Info + "\n")
			for _, l := range strings.Split(body, "\n") {
				out.WriteString(strings.TrimRight(pre+l, " ") + "\n")
			}
			out.WriteString(pre + mark + "\n")
		}
	})
	return strings.TrimRight(out.String(), "\n")
}

// mendTargets puts back the addresses the source has and the page lost, in
// order, where the page has addresses the source does not.
func mendTargets(page string, pictures bool, want []string, have int) string {
	if len(want) != have || have == 0 {
		return page
	}
	var got []string
	Links(page, func(picture bool, _, to string) string {
		if picture == pictures {
			got = append(got, to)
		}
		return to
	})
	gone, strange := minus(want, got), minus(got, want)
	if len(gone) == 0 || len(gone) != len(strange) {
		return page
	}
	return Links(page, func(picture bool, _, to string) string {
		if i := slices.Index(strange, to); picture == pictures && i >= 0 {
			to = gone[0]
			gone, strange = gone[1:], slices.Delete(strange, i, i+1)
		}
		return to
	})
}

// outside writes a page with f applied to each line that is not in a block of
// code, what is between ` ` set aside meanwhile.
func outside(page string, f func(line string) string) string {
	var out strings.Builder
	eachLine(page, func(line string, at place) {
		if at != prosePlace {
			out.WriteString(line)
			return
		}
		var spans []string
		line = f(codeSpan.ReplaceAllStringFunc(line, func(m string) string {
			spans = append(spans, m)
			return "\x00"
		}))
		for _, s := range spans {
			line = strings.Replace(line, "\x00", s, 1)
		}
		out.WriteString(line)
	})
	return out.String()
}

// Code writes a page with f applied to what it has of code: what is between
// ` ` in a sentence, and each block, whose text f gets with the language
// written after its marks ("" for the code of a sentence).
func Code(page string, f func(info, code string) string) string {
	var out, block strings.Builder
	info := ""
	eachLine(page, func(line string, at place) {
		switch at {
		case prosePlace:
			out.WriteString(codeSpan.ReplaceAllStringFunc(line, func(m string) string {
				n := len(m) - len(strings.TrimLeft(m, "`"))
				return m[:n] + f("", m[n:len(m)-n]) + m[len(m)-n:]
			}))
		case fenceOpens:
			info = strings.TrimSpace(fenceLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))[2])
			block.Reset()
			out.WriteString(line)
		case inFence:
			block.WriteString(line)
		case fenceCloses:
			out.WriteString(f(cmp.Or(info, "text"), block.String()))
			out.WriteString(line)
			block.Reset()
		}
	})
	out.WriteString(block.String()) // a block that never closed
	return out.String()
}

// Prose is what a page says in sentences: its text without code, without what
// is in bold and without addresses.
func Prose(page string) string {
	var out strings.Builder
	eachLine(page, func(line string, at place) {
		if at != prosePlace {
			return
		}
		line = boldMark.ReplaceAllString(codeSpan.ReplaceAllString(line, " "), " ")
		out.WriteString(linkMark.ReplaceAllString(line, "$2"))
	})
	return out.String()
}

// Links writes a page with other addresses: f gives, for each address of a
// link or a picture outside code, the one to put in its place.
func Links(page string, f func(picture bool, words, to string) string) string {
	return outside(page, func(line string) string {
		return linkMark.ReplaceAllStringFunc(line, func(m string) string {
			p := linkMark.FindStringSubmatch(m)
			return p[1] + "[" + p[2] + "](" + f(p[1] == "!", p[2], p[3]) + ")"
		})
	})
}

// Words writes a page with other words in its links: f gives, for each link
// outside code, the words to put in place of those it has.
func Words(page string, f func(words, to string) string) string {
	return outside(page, func(line string) string {
		return linkMark.ReplaceAllStringFunc(line, func(m string) string {
			p := linkMark.FindStringSubmatch(m)
			if p[1] == "!" {
				return m
			}
			return "[" + f(p[2], p[3]) + "](" + p[3] + ")"
		})
	})
}

// Names writes a page with other words in bold, outside code: f gives, for
// each, the words to put in its place.
func Names(page string, f func(name string) string) string {
	return outside(page, func(line string) string {
		return boldMark.ReplaceAllStringFunc(line, func(m string) string {
			return "**" + f(m[2:len(m)-2]) + "**"
		})
	})
}

var boldMark = regexp.MustCompile(`\*\*[^*\n]+\*\*`)

// Parts cuts a long page at its headings into pieces of at most about max
// characters, so each can be written at once.
func Parts(md string, max int) []string {
	var out []string
	for _, p := range Sections(md) {
		if n := len(out); n > 0 && len(out[n-1])+len(p) <= max {
			out[n-1] += p
			continue
		}
		out = append(out, p)
	}
	return out
}
