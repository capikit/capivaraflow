package docs

import (
	"embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
)

// The guide is written for the people who use capivaraflow, the ones who have
// never seen a server and the ones who run it: the other pages of this folder
// are for those who change its code. guide/README.md lists its pages in
// reading order, in groups; guide/names.json has the translations of the
// names on the screen the guide mentions, and guide/terms.json the word each
// language uses for each idea.
//
//go:embed guide/*.md guide/names.json guide/terms.json
var guideFiles embed.FS

// GuidePage is one page of the guide.
type GuidePage struct {
	Name    string // its file, without .md
	Title   string
	Summary string // one line: what it is for
	Group   string // the group of the index it is in
	Text    string // the page in Markdown, its title included
}

// GuideGroup is a group of pages of the guide.
type GuideGroup struct {
	Title string
	About string // who it is for and what it holds
	Pages []GuidePage
}

var guideLine = regexp.MustCompile(`^- \[([^\]]+)\]\(([a-z0-9-]+)\.md\): (.+)$`)

// Guide is the guide's title, its opening words and its pages by group, in
// reading order.
var Guide = sync.OnceValue(func() (g struct {
	Title, Intro string
	Groups       []GuideGroup
}) {
	index, _ := guideFiles.ReadFile("guide/README.md")
	var intro []string
	for _, line := range strings.Split(string(index), "\n") {
		line = strings.TrimRight(line, " ")
		if t, ok := strings.CutPrefix(line, "# "); ok && g.Title == "" {
			g.Title = t
			continue
		}
		if t, ok := strings.CutPrefix(line, "## "); ok {
			g.Groups = append(g.Groups, GuideGroup{Title: t})
			continue
		}
		if len(g.Groups) == 0 {
			intro = append(intro, line)
			continue
		}
		at := &g.Groups[len(g.Groups)-1]
		if m := guideLine.FindStringSubmatch(line); m != nil {
			text, _ := guideFiles.ReadFile("guide/" + m[2] + ".md")
			at.Pages = append(at.Pages, GuidePage{Name: m[2], Title: m[1], Summary: m[3], Group: at.Title, Text: string(text)})
		} else if line != "" && len(at.Pages) == 0 {
			at.About = strings.TrimSpace(at.About + " " + line)
		}
	}
	g.Intro = strings.TrimSpace(strings.Join(intro, "\n"))
	return g
})

// GuidePages are the pages of the guide in reading order.
func GuidePages() []GuidePage {
	var out []GuidePage
	for _, g := range Guide().Groups {
		out = append(out, g.Pages...)
	}
	return out
}

// GuideFile is a file of the guide's folder, for its tests.
func GuideFile(name string) ([]byte, error) { return guideFiles.ReadFile("guide/" + name) }

// ScreenNames are the names on the screen the guide writes in bold: English
// name → language ("pt-BR", "es") → what a screen in that language shows.
var ScreenNames = sync.OnceValue(func() map[string]map[string]string {
	b, _ := guideFiles.ReadFile("guide/names.json")
	out := map[string]map[string]string{}
	_ = json.Unmarshal(b, &out)
	return out
})

// GuideWords are the words a page of the guide is written with in another
// language, by language ("pt-BR", "es").
type GuideWords struct {
	// Terms is the word for each idea ("workflow" → "fluxo"): the one the
	// screens use, always the same.
	Terms map[string]map[string]string `json:"terms"`
	// Examples are the names of the made-up tables, workflows and columns the
	// examples use ("quotes" → "orcamentos") and the texts they write, in the
	// text and in the code.
	Examples map[string]map[string]string `json:"examples"`
}

// Words are the words of the guide in other languages.
var Words = sync.OnceValue(func() (w GuideWords) {
	b, _ := guideFiles.ReadFile("guide/terms.json")
	_ = json.Unmarshal(b, &w)
	return w
})
