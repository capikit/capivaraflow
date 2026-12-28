package domain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// AppStyleWords are the parts of a block's style that take one of a few words.
var AppStyleWords = map[string][]string{
	"size": {"sm", "lg", "xl"}, "align": {"left", "center", "right"}, "valign": {"top", "middle", "bottom"},
	"weight": {"normal", "medium", "bold"}, "shadow": {"sm", "md", "lg"}, "frame": {"card", "plain"},
}

var (
	mdLink    = regexp.MustCompile(`\]\(([#/][^)\s]*)\)`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6} +(.+?) *#*$`)
	mdMarks   = regexp.MustCompile("[*_`]|\\]\\([^)]*\\)|\\[")
)

// PlainMarkdown is a line of Markdown without its marks.
func PlainMarkdown(line string) string { return mdMarks.ReplaceAllString(line, "") }

// anchors are the places of a page a link can jump to: its headings.
func anchors(p AppPage) map[string]bool {
	out := map[string]bool{}
	for _, b := range p.AllBlocks() {
		text, _ := b.Props["text"].(string)
		if b.Type == "heading" {
			out[SlugOf(text)] = true
			continue
		}
		for _, m := range mdHeading.FindAllStringSubmatch(text, -1) {
			out[SlugOf(PlainMarkdown(m[1]))] = true
		}
	}
	return out
}

// AppNotes says what a person would notice on opening the app: links that
// lead nowhere, pages with nothing on them, settings no block reads (their
// words are on no page).
func AppNotes(a App) []string {
	pages := map[string]map[string]bool{}
	for _, p := range a.Pages {
		pages[p.Path] = anchors(p)
	}
	groups := map[string]bool{}
	for _, p := range a.Pages {
		groups[p.Group] = true
	}
	var out []string
	for _, p := range a.Pages {
		if len(p.AllBlocks()) == 0 {
			out = append(out, fmt.Sprintf("page %q has no blocks", p.Title))
		}
		seen := map[string]bool{}
		for _, b := range p.AllBlocks() {
			if list, _ := b.Props["groups"].([]any); b.Type == "pages" {
				for _, g := range list {
					g, _ := g.(map[string]any)
					if name, _ := g["name"].(string); g != nil && !groups[name] {
						out = append(out, fmt.Sprintf("page %q: no page is in the group %q that it lists, so nobody sees it: give the pages that group", p.Title, name))
					}
				}
			}
			for _, k := range slices.Sorted(maps.Keys(b.Props)) {
				if reads := AppBlockProps[b.Type]; !slices.Contains(reads, k) && !seen[b.Type+"."+k] {
					seen[b.Type+"."+k] = true
					a := "a"
					if strings.IndexAny(b.Type, "aeiou") == 0 {
						a = "an"
					}
					note := fmt.Sprintf("page %q: %s %s has no %q, so nobody sees it", p.Title, a, b.Type, k)
					if looks := AppStyleWords[k]; looks != nil {
						note += fmt.Sprintf("; it goes in the block's style: %s", strings.Join(looks, ", "))
					} else if len(reads) > 0 {
						note += "; it has " + strings.Join(reads, ", ")
					}
					out = append(out, note)
				}
			}
			var links []string
			for _, k := range []string{"text", "link"} {
				v, _ := b.Props[k].(string)
				if k == "link" {
					links = append(links, v)
					continue
				}
				for _, m := range mdLink.FindAllStringSubmatch(v, -1) {
					links = append(links, m[1])
				}
			}
			for _, l := range links {
				if why := deadLink(l, p.Path, pages); why != "" && !seen[l] {
					seen[l] = true
					out = append(out, fmt.Sprintf("page %q: the link %s leads nowhere: %s", p.Title, l, why))
				}
			}
		}
	}
	if len(out) > 12 {
		out = append(out[:12], fmt.Sprintf("and %d more", len(out)-12))
	}
	return out
}

// deadLink says why an address inside the app has nothing at the other end.
func deadLink(l, from string, pages map[string]map[string]bool) string {
	if l == "" || (l[0] != '#' && l[0] != '/') || strings.HasPrefix(l, "//") {
		return ""
	}
	path, anchor, _ := strings.Cut(l, "#")
	page := from
	if path != "" {
		page = strings.Trim(path, "/")
		if strings.Contains(page, "/") { // another address of the server
			return ""
		}
	}
	marks, ok := pages[page]
	if !ok {
		return "no page has the path /" + page
	}
	if anchor != "" && !marks[SlugOf(anchor)] {
		return "no heading there is called that"
	}
	return ""
}
