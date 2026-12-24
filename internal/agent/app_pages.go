package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
)

// What the assistant saves of an app is tidied and looked over first: small
// models escape line breaks twice, guess heights and link to what is not
// there, and none of it is an error the save itself would notice.

// saveAppPage adds one page to an app that exists, or replaces the page with
// the same path. A site of many pages is built this way: each call carries
// one page, and what is saved stays if the conversation is cut.
func (r *run) saveAppPage(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	var p domain.AppPage
	b, _ := json.Marshal(in["page"])
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("page: %w (app_guide says how a page is written)", err)
	}
	p.Title = strings.TrimSpace(p.Title)
	if p.Title == "" {
		return nil, fmt.Errorf("page: give it a title")
	}
	if len(p.AllBlocks())+len(p.Blocks) == 0 {
		return nil, fmt.Errorf("page %q has no blocks (app_guide says how a page is written)", p.Title)
	}
	// One page at a time: calls of the same answer run side by side, and
	// each reads the app, changes it and writes it back.
	r.a.appMu.Lock()
	defer r.a.appMu.Unlock()
	a, err := r.a.store.App(r.ctx, r.wsID, s(in, "app"))
	if err != nil {
		return nil, fmt.Errorf("app %q not found; save_app creates it with its first page", s(in, "app"))
	}
	path := strings.Trim(strings.ToLower(strings.TrimSpace(p.Path)), "/")
	at := -1
	for i, q := range a.Pages {
		if q.Path == path {
			at = i
		}
	}
	tidyPage(&p)
	if at >= 0 {
		p.ID = a.Pages[at].ID
		a.Pages[at] = p
	} else {
		a.Pages = append(a.Pages, p)
	}
	return r.storeApp(a, "app.update")
}

// storeApp saves an app, records it and answers with its address, its pages
// and what is worth another look.
func (r *run) storeApp(a domain.App, action string) (any, error) {
	out, err := r.a.store.SaveApp(r.ctx, a)
	if err != nil {
		return nil, fmt.Errorf("%w (app_guide says how an app is written)", err)
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: action, Target: out.ID, TargetName: out.Name, Via: "assistant", Details: map[string]any{"slug": out.Slug, "access": out.Access}})
	blocks := 0
	pages := make([]string, 0, len(out.Pages))
	for _, p := range out.Pages {
		blocks += len(p.AllBlocks())
		pages = append(pages, "/"+p.Path+" "+p.Title)
	}
	res := map[string]any{"saved": out.Slug, "id": out.ID, "address": r.a.link("/apps/" + out.ID), "editor": r.a.link("/apps/" + out.ID + "/edit"),
		"access": out.Access, "pages": pages, "blocks": blocks}
	if n := appNotes(out); len(n) > 0 {
		res["look"] = n
	}
	if left := r.docsLeft(); left != "" {
		res["documentationLeft"] = left
	}
	return res, nil
}

// words are the blocks whose height is their text's.
func words(b domain.AppBlock) bool { return b.Type == "text" || b.Type == "heading" }

func tidyApp(a *domain.App) {
	for i := range a.Pages {
		tidyPage(&a.Pages[i])
	}
}

func tidyPage(p *domain.AppPage) {
	tidyBlocks(p.Blocks)
	for i := range p.Sections {
		tidyBlocks(p.Sections[i].Blocks)
	}
}

// tidyBlocks mends line breaks that were escaped twice, and closes the empty
// rows of a section that is only reading matter, one block under the other.
// Texts there get one row and grow to their size; a heading keeps an empty
// row above it. A section with anything else stays as it was laid out.
func tidyBlocks(bs []domain.AppBlock) {
	for i := range bs {
		for _, k := range []string{"text", "subtitle"} {
			if v, ok := bs[i].Props[k].(string); ok && bs[i].Type != "form" {
				bs[i].Props[k] = realBreaks(v)
			}
		}
	}
	order := make([]int, len(bs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return bs[order[i]].Y < bs[order[j]].Y })
	texts, end := 0, 0
	for _, i := range order {
		b := bs[i]
		if !(words(b) || b.Type == "divider") || b.Style.VAlign != "" || b.Style.Frame != "" || b.Y < end {
			return
		}
		end = b.Y + max(b.H, 1)
		if b.Type == "text" {
			texts++
		}
	}
	if texts == 0 {
		return
	}
	y := 0
	for n, i := range order {
		if n > 0 && bs[i].Type == "heading" {
			y++
		}
		bs[i].Y, bs[i].H = y, 1
		y++
	}
}

// realBreaks turns \n written as two characters into line breaks, when the
// text has no real one (a text about code that shows \n has).
func realBreaks(v string) string {
	if strings.Contains(v, "\n") || !strings.Contains(v, `\n`) {
		return v
	}
	return strings.ReplaceAll(strings.ReplaceAll(v, `\r`, ""), `\n`, "\n")
}

var (
	mdLink    = regexp.MustCompile(`\]\(([#/][^)\s]*)\)`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6} +(.+?) *#*$`)
	mdMarks   = regexp.MustCompile("[*_`]|\\]\\([^)]*\\)|\\[")
)

// anchors are the places of a page a link can jump to: its headings.
func anchors(p domain.AppPage) map[string]bool {
	out := map[string]bool{}
	for _, b := range p.AllBlocks() {
		text, _ := b.Props["text"].(string)
		if b.Type == "heading" {
			out[domain.SlugOf(text)] = true
			continue
		}
		for _, m := range mdHeading.FindAllStringSubmatch(text, -1) {
			out[domain.SlugOf(mdMarks.ReplaceAllString(m[1], ""))] = true
		}
	}
	return out
}

// appNotes says what a person would notice on opening the app: links that
// lead nowhere, pages with nothing on them.
func appNotes(a domain.App) []string {
	pages := map[string]map[string]bool{}
	for _, p := range a.Pages {
		pages[p.Path] = anchors(p)
	}
	var out []string
	for _, p := range a.Pages {
		if len(p.AllBlocks()) == 0 {
			out = append(out, fmt.Sprintf("page %q has no blocks", p.Title))
		}
		seen := map[string]bool{}
		for _, b := range p.AllBlocks() {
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
	if anchor != "" && !marks[domain.SlugOf(anchor)] {
		return "no heading there is called that"
	}
	return ""
}
