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
	shapePage(in["page"])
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
	if err := wordless([]domain.AppPage{p}); err != nil {
		return nil, err
	}
	// One page at a time: calls of the same answer run side by side, and
	// each reads the app, changes it and writes it back.
	r.a.appMu.Lock()
	defer r.a.appMu.Unlock()
	a, err := r.a.store.App(r.ctx, r.wsID, s(in, "app"))
	if err != nil {
		return nil, fmt.Errorf("app %q not found; save_app creates it with its first page", s(in, "app"))
	}
	filled := tablesOfForms(a)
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
	if err := r.othersForms(a, filled); err != nil {
		return nil, err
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
	r.docsMu.Lock()
	r.docsSite = &out
	r.docsMu.Unlock()
	r.did.savedApp(out.ID)
	res := map[string]any{"saved": out.Slug, "id": out.ID, "address": r.a.link("/apps/" + out.ID), "editor": r.a.link("/apps/" + out.ID + "/edit"),
		"access": out.Access, "opensFor": whoOpens(out.Access), "pages": pages, "blocks": blocks}
	if n := append(appNotes(out), r.appTrouble(out)...); len(n) > 0 {
		res["look"] = n
	}
	var left []string
	for _, s := range []string{r.docsLeft(), r.docsThin(out)} {
		if s != "" {
			left = append(left, s)
		}
	}
	if len(left) > 0 {
		res["documentationLeft"] = strings.Join(left, " ")
	}
	return res, nil
}

// eachPage calls f on every page of an app as the model wrote it.
func eachPage(app any, f func(any)) {
	a, _ := app.(map[string]any)
	pages, _ := a["pages"].([]any)
	for _, p := range pages {
		f(p)
	}
}

// shapePage puts the blocks of a page the way they are read. Models leave
// out the "props" around a block's settings, which would then be dropped
// without a word, and leave out where each block goes.
func shapePage(page any) {
	p, _ := page.(map[string]any)
	shapeBlocks(p["blocks"])
	sections, _ := p["sections"].([]any)
	for _, s := range sections {
		if sec, ok := s.(map[string]any); ok {
			shapeBlocks(sec["blocks"])
		}
	}
}

// blockKeys are the keys of a block itself; the rest are its settings.
var blockKeys = map[string]bool{"id": true, "type": true, "x": true, "y": true, "w": true, "h": true, "props": true, "style": true, "with": true}

func shapeBlocks(list any) {
	bs, _ := list.([]any)
	placed := len(bs) < 2
	for _, x := range bs {
		b, ok := x.(map[string]any)
		if !ok {
			continue
		}
		props, _ := b["props"].(map[string]any)
		if props == nil {
			props = map[string]any{}
		}
		if with, ok := b["with"].(map[string]any); ok { // the name in YAML files
			for k, v := range with {
				props[k] = v
			}
		}
		delete(b, "with")
		for k, v := range b {
			if blockKeys[k] {
				continue
			}
			if _, has := props[k]; !has {
				props[k] = v
			}
			delete(b, k)
		}
		if _, has := props["text"]; !has && (b["type"] == "text" || b["type"] == "heading") {
			for _, k := range []string{"content", "markdown", "title"} {
				if v, ok := props[k].(string); ok {
					props["text"] = v
					delete(props, k)
					break
				}
			}
		}
		b["props"] = props
		if y, _ := b["y"].(float64); y > 0 {
			placed = true
		}
	}
	if !placed {
		place(bs)
	}
}

// place lays blocks that say no row one after the other, side by side while
// their widths fit.
func place(bs []any) {
	x, y, row := 0, 0, 0
	for _, v := range bs {
		b, ok := v.(map[string]any)
		if !ok {
			continue
		}
		num := func(k string, or int) int {
			if n, ok := b[k].(float64); ok && n >= 1 {
				return int(n)
			}
			return or
		}
		w, h := min(num("w", 12), 12), num("h", 2)
		if x+w > 12 {
			x, y, row = 0, y+row, 0
		}
		b["x"], b["y"], b["w"], b["h"] = float64(x), float64(y), float64(w), float64(h)
		x, row = x+w, max(row, h)
	}
}

// wordless refuses pages whose texts say nothing: the words were written
// somewhere they are not read, and the page would be blank.
func wordless(pages []domain.AppPage) error {
	for _, p := range pages {
		for _, b := range append(p.AllBlocks(), p.Blocks...) {
			if v, _ := b.Props["text"].(string); words(b) && strings.TrimSpace(v) == "" {
				return fmt.Errorf(`nothing was saved: page %q has a %s block without text. A block is {"type": "text", "x": 0, "y": 0, "w": 12, "h": 1, "props": {"text": "the Markdown"}}; write the whole text of the page, or leave the block out`, p.Title, b.Type)
			}
		}
	}
	return nil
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
		tidyOrder(bs[i])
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

// tidyOrder reads an order written into the column's name ("-created_at",
// "created_at desc") as the column and its direction.
func tidyOrder(b domain.AppBlock) {
	v, ok := b.Props["sort"].(string)
	if !ok || b.Type != "table" && b.Type != "list" {
		return
	}
	col, down := strings.CutPrefix(strings.TrimSpace(v), "-")
	if name, word, two := strings.Cut(col, " "); two && (strings.EqualFold(word, "desc") || strings.EqualFold(word, "asc")) {
		col, down = name, down || strings.EqualFold(word, "desc")
	}
	b.Props["sort"] = col
	if down {
		b.Props["desc"] = true
	}
}

// realBreaks turns \n written as two characters into line breaks, when the
// text has no real one (a text about code that shows \n has).
func realBreaks(v string) string {
	if strings.Contains(v, "\n") {
		// Between two rows of a table it can only be a break.
		return strings.ReplaceAll(v, `|\n|`, "|\n|")
	}
	if !strings.Contains(v, `\n`) {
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
