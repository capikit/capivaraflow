package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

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
	var was domain.AppPage
	if at >= 0 {
		was = a.Pages[at]
	}
	tidyPage(&p, was)
	if at >= 0 {
		p.ID = was.ID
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
	// The pages of one turn are one version of the app.
	ctx := domain.WithRevisionInfo(r.ctx, domain.RevisionInfo{Source: domain.RevisionAssistant, Actor: r.user.ID})
	out, err := r.a.store.SaveApp(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("%w (app_guide says how an app is written)", err)
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: action, Target: out.ID, TargetName: out.Name, Via: "assistant", Details: map[string]any{"slug": out.Slug, "access": out.Access}})
	blocks := 0
	for _, p := range out.Pages {
		blocks += len(p.AllBlocks())
	}
	r.did.savedApp(out.ID)
	res := map[string]any{"saved": out.Slug, "id": out.ID, "address": r.a.link("/apps/" + out.ID), "editor": r.a.link("/apps/" + out.ID + "/edit"),
		"access": out.Access, "opensFor": whoOpens(out.Access), "pages": pageNames(out), "blocks": blocks}
	if n := append(AppNotes(out), r.appTrouble(out)...); len(n) > 0 {
		res["look"] = n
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

// otherNames are the names models give a setting, by the one the block reads.
var otherNames = map[string][]struct {
	name   string
	others []string
}{
	"text":    {{"text", []string{"content", "markdown", "body", "title"}}},
	"heading": {{"text", []string{"content", "markdown", "title"}}, {"subtitle", []string{"description"}}},
	"card": {{"title", []string{"heading", "name", "label"}}, {"text", []string{"description", "content", "markdown", "body", "subtitle"}},
		{"link", []string{"url", "href"}}, {"linkLabel", []string{"linkText", "buttonText", "buttonLabel"}}},
	"button": {{"label", []string{"text", "title"}}, {"link", []string{"url", "href"}}},
	"image":  {{"url", []string{"src", "image", "link"}}, {"alt", []string{"description", "caption", "title"}}},
	"stat":   {{"label", []string{"title"}}},
	"gauge":  {{"label", []string{"title"}}},
	"chart":  {{"title", []string{"label"}}},
	"table":  {{"title", []string{"label"}}},
	"list":   {{"title", []string{"label"}}},
}

// styleNames are the parts of a block's style that take one of a few words.
var styleNames = map[string][]string{
	"size": {"sm", "lg", "xl"}, "align": {"left", "center", "right"}, "valign": {"top", "middle", "bottom"},
	"weight": {"normal", "medium", "bold"}, "shadow": {"sm", "md", "lg"}, "frame": {"card", "plain"},
}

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
		kind, _ := b["type"].(string)
		for _, set := range otherNames[kind] {
			if _, has := props[set.name]; has {
				continue
			}
			for _, k := range set.others {
				if v, ok := props[k].(string); ok {
					props[set.name] = v
					delete(props, k)
					break
				}
			}
		}
		// How a block looks, written among what it says.
		style, _ := b["style"].(map[string]any)
		for k, looks := range styleNames {
			if v, _ := props[k].(string); slices.Contains(looks, v) && !slices.Contains(domain.AppBlockProps[kind], k) {
				if style == nil {
					style = map[string]any{}
				}
				if _, has := style[k]; !has {
					style[k] = v
				}
				delete(props, k)
				b["style"] = style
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

// tidyApp tidies the pages of an app; was are those it had before.
func tidyApp(a *domain.App, was []domain.AppPage) {
	for i := range a.Pages {
		p := &a.Pages[i]
		var old domain.AppPage
		for _, q := range was {
			if q.Path == strings.Trim(strings.ToLower(strings.TrimSpace(p.Path)), "/") {
				old = q
			}
		}
		tidyPage(p, old)
	}
}

func tidyPage(p *domain.AppPage, was domain.AppPage) {
	// What a page is about stays when a model writes it again without it; so
	// does what it was written from, which then no longer matches the page and
	// so says that somebody changed it.
	for _, k := range []struct{ now, was *string }{{&p.Group, &was.Group}, {&p.Summary, &was.Summary}, {&p.Source, &was.Source}} {
		if *k.now == "" {
			*k.now = *k.was
		}
	}
	old := was.AllBlocks()
	tidyBlocks(p.Blocks, old)
	for i := range p.Sections {
		tidyBlocks(p.Sections[i].Blocks, old)
	}
}

// tidyBlocks mends line breaks that were escaped twice, and closes the empty
// rows of a section that is only reading matter, one block under the other.
// Texts there get one row and grow to their size; a heading keeps an empty
// row above it. A section with anything else keeps its layout, but for the
// boxes much taller than their words (closeRows).
func tidyBlocks(bs, was []domain.AppBlock) {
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
			closeRows(bs, order, was)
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

// closeRows takes the empty rows out of boxes much taller than their words.
// Models guess heights, and a text of three lines in a box of eight rows is a
// hole in the page. Only rows that hold nothing but texts and cards without a
// picture are touched, what is below moves up as much, and a block that was
// there before (was) keeps the size somebody may have given it by hand.
func closeRows(bs []domain.AppBlock, order []int, was []domain.AppBlock) {
	up := 0
	for i := 0; i < len(order); {
		// The blocks that share rows with this one.
		top := bs[order[i]].Y
		j, end, need, loose := i, top+1, 1, true
		for ; j < len(order) && bs[order[j]].Y < end; j++ {
			b := bs[order[j]]
			end = max(end, b.Y+b.H)
			need = max(need, rowsOf(b))
			loose = loose && b.Y == top && fitsWords(b) && !slices.ContainsFunc(was, func(o domain.AppBlock) bool {
				return o.Type == b.Type && o.X == b.X && o.Y == b.Y && o.W == b.W && o.H == b.H
			})
		}
		for _, k := range order[i:j] {
			bs[k].Y -= up
			if loose {
				bs[k].H = max(1, min(bs[k].H, need))
			}
		}
		if loose && end-top > need {
			up += end - top - need
		}
		i = j
	}
}

// fitsWords reports whether nothing but its words says how tall a block is.
func fitsWords(b domain.AppBlock) bool {
	img, _ := b.Props["image"].(string)
	st := b.Style
	return (b.Type == "text" || b.Type == "card" && img == "") && st.VAlign == "" && st.Frame == "" && st.Image == "" && st.Background == ""
}

// rowsOf is about how many rows of the grid (40 px, and 12 between two) a text
// or a card takes on a wide screen, rather one less than one more: a row
// stretches when its words need it.
func rowsOf(b domain.AppBlock) int {
	perLine := 130 * b.W / 12 // characters
	if b.Type == "card" {
		perLine = 148*b.W/12 - 7
	}
	lines := func(prop string) (n int) {
		v, _ := b.Props[prop].(string)
		if v = strings.TrimSpace(v); v == "" {
			return 0
		}
		for _, l := range strings.Split(v, "\n") {
			n += 1 + utf8.RuneCountInString(l)/max(perLine, 8)
		}
		return n
	}
	px := 26 * lines("text")
	if b.Type == "card" {
		px += 60 + 28*lines("title") + 26*lines("eyebrow") + 32*min(lines("link"), 1)
	}
	return max(1, (px+12)/52)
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

// AppNotes says what a person would notice on opening the app: links that
// lead nowhere, pages with nothing on them, settings no block reads (their
// words are on no page).
func AppNotes(a domain.App) []string {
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
					if g, _ := g.(map[string]any); g != nil && !groups[s(g, "name")] {
						out = append(out, fmt.Sprintf("page %q: no page is in the group %q that it lists, so nobody sees it: give the pages that group", p.Title, s(g, "name")))
					}
				}
			}
			for _, k := range slices.Sorted(maps.Keys(b.Props)) {
				if reads := domain.AppBlockProps[b.Type]; !slices.Contains(reads, k) && !seen[b.Type+"."+k] {
					seen[b.Type+"."+k] = true
					note := fmt.Sprintf("page %q: a %s has no %q, so nobody sees it", p.Title, b.Type, k)
					if looks := styleNames[k]; looks != nil {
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
	if anchor != "" && !marks[domain.SlugOf(anchor)] {
		return "no heading there is called that"
	}
	return ""
}
