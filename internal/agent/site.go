package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"capivaraflow/docs"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/mdpage"
)

// A site to read has dozens of pages. A model that writes them in one
// conversation leaves out more with each one, as its context fills, and ends
// by calling complete what is a summary. write_site keeps that work out of
// the conversation: the server goes through the pages of the guide, has the
// model write one at a time in a request of its own (siteWriter), compares
// each with its source until nothing is missing and saves it at once, so a
// site that was interrupted goes on from where it was.

const (
	// siteTime is how long one call goes on starting pages: some of the
	// programs that call tools give up on one that takes half an hour.
	siteTime = 20 * time.Minute
	// siteWriters is how many pages are written at the same time.
	siteWriters = 3
	// sitePart is how many characters of a page a model writes at once: more
	// than that and the end of a long answer is worse than its beginning.
	sitePart = 8000
	// siteAsks is how many times a turn that ends with a site half written is
	// sent back to it.
	siteAsks = 8
)

// guideMark begins the source of a page written from the guide, and homeMark
// is the source of its first page.
const (
	guideMark = "guide/"
	homeMark  = guideMark + "README"
)

// siteMark is what a page keeps of what it was written from: the page of the
// guide, the language, and marks of that text and of what was written. A page
// whose source changed is written again; one that somebody changed is not
// touched.
type siteMark struct{ From, Lang, Source, Text string }

func readMark(v string) (m siteMark, ok bool) {
	f := strings.Fields(v)
	if len(f) != 4 || !strings.HasPrefix(f[0], guideMark) {
		return m, false
	}
	return siteMark{f[0], f[1], f[2], f[3]}, true
}

func (m siteMark) String() string {
	return strings.Join([]string{m.From, strings.ReplaceAll(m.Lang, " ", "_"), m.Source, m.Text}, " ")
}

func (m siteMark) is(l siteLang) bool { return m.Lang == strings.ReplaceAll(l.Code, " ", "_") }

func markOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:5])
}

// pageText is all a page says, for its mark.
func pageText(p domain.AppPage) string {
	var out strings.Builder
	for _, b := range p.AllBlocks() {
		for _, k := range []string{"text", "subtitle"} {
			if v, ok := b.Props[k].(string); ok {
				out.WriteString(v + "\n")
			}
		}
	}
	return out.String()
}

// byHand reports whether somebody changed a page after it was written.
func byHand(p domain.AppPage, m siteMark) bool { return markOf(pageText(p)) != m.Text }

// siteTask is a page of the site still to write.
type siteTask struct {
	page  docs.GuidePage
	was   *domain.AppPage // the page of the site it takes the place of
	tries int             // how many times it could not be written
}

// siteOwed is a site a turn began and did not finish.
type siteOwed struct {
	left  int
	asked int
	again string // the call that goes on with it
}

func (r *run) writeSite(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	lang, err := readLang(s(in, "language"))
	if err != nil {
		return nil, err
	}
	app, isNew, err := r.siteApp(in)
	if err != nil {
		return nil, err
	}
	provider, info, model, err := r.provider(r.opts.ProviderID, r.opts.Model)
	if err != nil {
		return nil, err
	}
	window := r.contextWindow(provider, info.Kind, model)
	if n := llm.RequestLimit(provider, model); n > 0 {
		window = min(window, n)
	}
	w := &siteWriter{lang: lang, notes: s(in, "notes"), part: partFor(window), ask: func(system, text string) (string, error) {
		resp, err := streamRetrying(&local{r: r}, provider, llm.Request{Model: model, System: system,
			Messages:  []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: text}}}},
			MaxTokens: min(16000, window/2), Effort: "low", Reasoning: offFor(r.opts.Effort)}, siteRetries, func(llm.Event) {})
		if err != nil {
			return "", err
		}
		text = strings.TrimSpace(resp.Message.Text())
		if text == "" {
			return "", errors.New("the model answered with nothing")
		}
		return text, nil
	}}
	return r.fillSite(in, app, isNew, w)
}

// siteRetries is how many times a page is asked for when the provider is
// busy: about four minutes, longer than a limit of requests in a minute.
const siteRetries = 11

// partFor is how much of a page a model writes at once: the source and what
// is written from it take the window together, beside the instructions.
func partFor(window int) int { return min(sitePart, max(1200, (window-2500)*3/5)) }

// siteApp finds the app the site goes in, or makes the one it will be.
func (r *run) siteApp(in map[string]any) (a domain.App, isNew bool, err error) {
	name, key := s(in, "name"), s(in, "app")
	if key == "" {
		key = domain.SlugOf(name)
	}
	if name == "" && s(in, "app") == "" {
		return a, false, errors.New("name: say what the site is called, in its language; or app, the one to write it in")
	}
	project, err := r.projectID(in)
	if err != nil {
		return a, false, err
	}
	a, err = r.a.store.App(r.ctx, r.wsID, key)
	if isNew = err != nil; isNew {
		if name == "" {
			return a, false, fmt.Errorf("app %q not found: see list_apps, or give a name to make a new one", key)
		}
		if project == "" {
			project = r.flowProject()
		}
		a = domain.App{Name: name, WorkspaceID: r.wsID, CreatedBy: r.user.ID, Access: domain.AppInternal, Theme: domain.AppTheme{Layout: "docs"}}
	}
	if project != "" {
		a.ProjectID = project
	}
	if s(in, "access") == domain.AppPublic && a.Access != domain.AppPublic {
		if !askedPublic(s(in, "publicBecause"), r.personSaid()) {
			return a, false, errors.New(`nothing was written: opening the site to everybody takes the user's own words. If they asked for that, call again with publicBecause: their words, copied from their message; if not, leave access out and tell them who can open it`)
		}
		a.Access = domain.AppPublic
	}
	return a, isNew, nil
}

// fillSite writes the pages the site lacks, and those whose source changed.
func (r *run) fillSite(in map[string]any, app domain.App, isNew bool, w *siteWriter) (any, error) {
	began := time.Now()
	replace, _ := in["replace"].(bool)
	tasks, kept, gone := siteTasks(app, w.lang, nameList(in["rewrite"]))
	home := siteHome(app)
	newHome := home == nil || ours(home) && staleHome(home, w.lang) || replace && !ours(home)
	if len(tasks) == 0 && len(gone) == 0 && !newHome && !(replace && othersIn(app)) {
		return r.siteResult(app, 0, 0, nil, kept, nil, "Every page is there and up to date: nothing had to be written.")
	}
	r.siteProgress(in, 0, len(tasks), "")

	// The names first: the menu, the titles, the words of the links.
	names, err := r.siteNames(app, w, tasks, newHome)
	if err != nil {
		return nil, fmt.Errorf("nothing was written yet: %w", err)
	}
	site := &siteAt{r: r, id: app.ID}
	if isNew {
		app.Description = firstLine(names.index.Intro)
		app.Pages = []domain.AppPage{names.home(nil)}
		if app, err = r.a.store.SaveApp(r.ctx, app); err != nil {
			return nil, err
		}
		site.id = app.ID
		r.audit("app.create", app)
	} else if newHome && (home == nil || ours(home)) {
		// The first page somebody made stays until the site is whole.
		if err := site.change(func(a *domain.App) { names.regroup(a); putPage(a, names.home(home)) }); err != nil {
			return nil, err
		}
	}
	defer r.did.savedApp(site.id)

	left, wrong, failed := r.sitePages(in, w, site, tasks, names, began)
	if left == 0 && (replace || len(gone) > 0) {
		err := site.change(func(a *domain.App) {
			first := siteHome(*a)
			if replace && first != nil && !ours(first) && names.index.Title != "" {
				names.regroup(a)
				putPage(a, names.home(first))
				a.Theme.Layout = "docs"
			}
			a.Pages = slices.DeleteFunc(a.Pages, func(p domain.AppPage) bool {
				_, mine := readMark(p.Source)
				return slices.Contains(gone, p.ID) || replace && !mine && p.Path != ""
			})
		})
		if err != nil {
			return nil, err
		}
	}
	out, err := r.a.store.App(r.ctx, r.wsID, site.id)
	if err != nil {
		return nil, err
	}
	if !isNew {
		r.audit("app.update", out)
	}
	note := "The site is whole."
	switch {
	case failed != nil && left > 0:
		note = fmt.Sprintf("The model stopped answering and %d pages are still to be written: %v. What was written is saved. Tell the person so: the same request goes on from there later, also with another model.", left, failed)
	case left > 0:
		note = fmt.Sprintf("%d pages are still to be written: call write_site again now, with app: %q and the same settings, to go on.", left, out.Slug)
	}
	r.owe(out.Slug, w.lang, left, failed != nil)
	return r.siteResult(out, len(tasks)-left, left, wrong, kept, failed, note)
}

// siteWords are the names of a site in its language.
type siteWords struct {
	lang   siteLang
	index  siteIndex
	titles map[string]string // by the file of each page of the guide
	was    map[string]string // the same in the guide
	groups map[string]string // by the group's title in the guide
	paths  map[string]string // by the file of each page
}

// siteNames has the names of what is new written, in one request, and takes
// the others from the pages that are there.
func (r *run) siteNames(app domain.App, w *siteWriter, tasks []siteTask, newHome bool) (siteWords, error) {
	guide := docs.Guide()
	n := siteWords{lang: w.lang, titles: map[string]string{}, was: map[string]string{}, groups: map[string]string{}, paths: map[string]string{}}
	group := map[string]string{} // of each page of the guide
	for _, p := range docs.GuidePages() {
		n.was[p.Name+".md"], group[guideMark+p.Name] = p.Title, p.Group
	}
	taken := map[string]bool{"": true, "edit": true}
	for _, p := range app.Pages {
		taken[p.Path] = true
		m, ok := readMark(p.Source)
		if !ok {
			continue
		}
		file := strings.TrimPrefix(m.From, guideMark) + ".md"
		n.paths[file] = p.Path
		if m.is(w.lang) {
			n.titles[file] = p.Title
			if g := group[m.From]; g != "" && !newHome {
				n.groups[g] = p.Group
			}
		}
	}
	ask := siteIndex{Groups: map[string]siteLine{}, Pages: map[string]siteLine{}}
	if newHome {
		ask.Title, ask.Intro, ask.Home = guide.Title, guide.Intro, "Home"
	}
	for i, g := range guide.Groups {
		if n.groups[g.Title] == "" {
			ask.Groups[fmt.Sprint(i+1)] = siteLine{g.Title, g.About}
		}
	}
	for _, t := range tasks {
		if n.titles[t.page.Name+".md"] == "" {
			ask.Pages[t.page.Name] = siteLine{t.page.Title, t.page.Summary}
		}
	}
	n.index = ask
	if w.lang.Code != "en" && (newHome || len(ask.Pages)+len(ask.Groups) > 0) {
		var err error
		if n.index, err = w.index(ask); err != nil {
			return n, err
		}
	}
	for i, g := range guide.Groups {
		if l, ok := n.index.Groups[fmt.Sprint(i+1)]; ok {
			n.groups[g.Title] = l.Title
		}
	}
	for _, p := range docs.GuidePages() {
		file := p.Name + ".md"
		if l, ok := n.index.Pages[p.Name]; ok {
			n.titles[file] = l.Title
		}
		if _, ok := n.paths[file]; !ok && n.titles[file] != "" {
			n.paths[file] = sitePath(n.titles[file], p.Name, w.lang, taken)
			taken[n.paths[file]] = true
		}
	}
	return n, nil
}

// regroup puts the pages that are there under the names the groups have now.
func (n siteWords) regroup(a *domain.App) {
	group := map[string]string{}
	for _, p := range docs.GuidePages() {
		group[guideMark+p.Name] = p.Group
	}
	for i := range a.Pages {
		if m, ok := readMark(a.Pages[i].Source); ok && n.groups[group[m.From]] != "" {
			a.Pages[i].Group = n.groups[group[m.From]]
		}
	}
}

// home is the first page of the site: what it is about, where to begin and
// every page in its group. was is the one it takes the place of.
func (n siteWords) home(was *domain.AppPage) domain.AppPage {
	lead, rest, _ := strings.Cut(strings.TrimSpace(n.index.Intro), "\n\n")
	list := []any{}
	for i := range docs.Guide().Groups {
		g := n.index.Groups[fmt.Sprint(i+1)]
		list = append(list, map[string]any{"name": g.Title, "text": g.About})
	}
	blocks := []domain.AppBlock{{Type: "heading", W: 12, H: 1, Props: map[string]any{"text": n.index.Title, "subtitle": lead}}}
	if rest = strings.TrimSpace(rest); rest != "" {
		blocks = append(blocks, domain.AppBlock{Type: "text", Y: 1, W: 12, H: 1, Props: map[string]any{"text": rest}})
	}
	blocks = append(blocks, domain.AppBlock{Type: "pages", Y: 2, W: 12, H: 1, Props: map[string]any{"groups": list}})
	p := domain.AppPage{Title: n.index.Home, Sections: []domain.AppSection{{Blocks: blocks}}}
	if was != nil {
		p.ID = was.ID
	}
	p.Source = siteMark{homeMark, n.lang.Code, markOf(homeSource()), markOf(pageText(p))}.String()
	return p
}

// page makes a page of the site from the text of its source written in the
// site's language. Its links still lead to files of the guide: settle gives
// them the addresses of the site.
func (n siteWords) page(t siteTask, text string) domain.AppPage {
	file := t.page.Name + ".md"
	p := domain.AppPage{Title: n.titles[file], Path: n.paths[file], Group: n.groups[t.page.Group], Summary: t.page.Summary}
	if l, ok := n.index.Pages[t.page.Name]; ok {
		p.Summary = l.About
	} else if t.was != nil {
		p.Summary = t.was.Summary
	}
	if t.was != nil {
		p.ID = t.was.ID
	}
	pictures := n.lang.Code
	if !slices.ContainsFunc(siteLangs, func(l siteLang) bool { return l.Code == pictures }) {
		pictures = "en"
	}
	text = mdpage.Links(text, func(picture bool, _, to string) string {
		if m := guidePicture.FindStringSubmatch(to); picture && m != nil {
			return "/guide/" + pictures + "/" + m[1]
		}
		return to
	})
	// The title of the page is the one of the menu.
	if first, rest, ok := strings.Cut(strings.TrimSpace(text), "\n"); ok && strings.HasPrefix(first, "# ") {
		text = "# " + p.Title + "\n" + rest
	}
	p.Sections = []domain.AppSection{{Blocks: []domain.AppBlock{{Type: "text", W: 12, H: 1, Props: map[string]any{"text": strings.TrimSpace(text) + "\n"}}}}}
	p.Source = siteMark{guideMark + t.page.Name, n.lang.Code, markOf(t.page.Text), markOf(pageText(p))}.String()
	return p
}

var guidePicture = regexp.MustCompile(`static/guide/en/([\w.-]+)$`)

// sitePages writes the pages, some at a time, and saves each when it is
// ready. It says how many were not, what is still wrong in the others and why
// the model stopped answering, if it did.
func (r *run) sitePages(in map[string]any, w *siteWriter, site *siteAt, tasks []siteTask, names siteWords, began time.Time) (left int, wrong []map[string]any, failed error) {
	var mu sync.Mutex
	total, done, inARow := len(tasks), 0, 0
	queue := slices.Clone(tasks)
	take := func() (t siteTask, ok bool) {
		mu.Lock()
		defer mu.Unlock()
		if len(queue) == 0 || inARow > 1 || r.ctx.Err() != nil || time.Since(began) > siteTime {
			return t, false
		}
		t, queue = queue[0], queue[1:]
		return t, true
	}
	var wg sync.WaitGroup
	for range siteWriters {
		wg.Go(func() {
			for {
				t, ok := take()
				if !ok {
					return
				}
				title := names.titles[t.page.Name+".md"]
				text, bad, err := t.page.Text, []string(nil), error(nil)
				if w.lang.Code != "en" {
					text, bad, err = w.page(title, w.lang.ready(t.page.Text, names.titles, names.was))
				}
				var p domain.AppPage
				if err == nil {
					p = names.page(t, text)
					err = site.change(func(a *domain.App) { putPage(a, p) })
				}
				mu.Lock()
				if err != nil {
					inARow++
					failed = err
					if t.tries++; t.tries < 2 {
						queue = append(queue, t)
					}
				} else {
					inARow, done = 0, done+1
					if len(bad) > 0 {
						wrong = append(wrong, map[string]any{"page": p.Title, "path": "/" + p.Path, "what": shortened(bad)})
					}
				}
				n := done
				mu.Unlock()
				r.siteProgress(in, n, total, title)
			}
		})
	}
	wg.Wait()
	if done == total {
		failed = nil
	} else if failed == nil {
		failed = r.ctx.Err()
	}
	return total - done, wrong, failed
}

// shortened cuts what is said of a page to what fits a tool's answer.
func shortened(lines []string) []string {
	out := make([]string, 0, 4)
	for i, l := range lines {
		if i == 3 {
			return append(out, fmt.Sprintf("and %d more", len(lines)-3))
		}
		if utf8.RuneCountInString(l) > 300 {
			l = string([]rune(l)[:300]) + "…"
		}
		out = append(out, l)
	}
	return out
}

// siteTasks goes through the guide: which pages the site lacks, which have to
// be written again, which somebody changed and are left as they are, and which
// the guide no longer has.
func siteTasks(app domain.App, lang siteLang, again []string) (tasks []siteTask, kept []string, gone []string) {
	have := map[string]*domain.AppPage{}
	for i := range app.Pages {
		if m, ok := readMark(app.Pages[i].Source); ok {
			have[m.From] = &app.Pages[i]
		}
	}
	asked := func(p docs.GuidePage, q *domain.AppPage) bool {
		return slices.ContainsFunc(again, func(v string) bool {
			v = strings.Trim(strings.ToLower(v), "/ ")
			return v == p.Name || v == strings.ToLower(p.Title) || q != nil && (v == q.Path || v == strings.ToLower(q.Title))
		})
	}
	known := map[string]bool{homeMark: true}
	for _, p := range docs.GuidePages() {
		from := guideMark + p.Name
		known[from] = true
		q := have[from]
		if q == nil {
			tasks = append(tasks, siteTask{page: p})
			continue
		}
		m, _ := readMark(q.Source)
		switch {
		case asked(p, q):
		case byHand(*q, m):
			kept = append(kept, q.Title)
			continue
		case m.is(lang) && m.Source == markOf(p.Text):
			continue
		}
		tasks = append(tasks, siteTask{page: p, was: q})
	}
	for from, q := range have {
		if m, _ := readMark(q.Source); !known[from] && !byHand(*q, m) {
			gone = append(gone, q.ID)
		}
	}
	return tasks, kept, gone
}

// homeSource is what the first page is written from.
func homeSource() string {
	g := docs.Guide()
	said := []string{g.Title, g.Intro}
	for _, p := range g.Groups {
		said = append(said, p.Title, p.About)
	}
	return strings.Join(said, "\n")
}

func siteHome(a domain.App) *domain.AppPage {
	for i := range a.Pages {
		if a.Pages[i].Path == "" {
			return &a.Pages[i]
		}
	}
	return nil
}

// ours reports whether a page is one this tool wrote and nobody changed.
func ours(p *domain.AppPage) bool {
	m, ok := readMark(p.Source)
	return ok && !byHand(*p, m)
}

func staleHome(p *domain.AppPage, lang siteLang) bool {
	m, _ := readMark(p.Source)
	return !m.is(lang) || m.Source != markOf(homeSource())
}

func othersIn(a domain.App) bool {
	return slices.ContainsFunc(a.Pages, func(p domain.AppPage) bool { _, ok := readMark(p.Source); return !ok })
}

// sitePath is the address of a page: its title, or its file's name where a
// title gives none (another alphabet) or a page has it already.
func sitePath(title, file string, lang siteLang, taken map[string]bool) string {
	path := domain.SlugOf(title)
	if lang.Code == "en" || path == "app" || utf8.RuneCountInString(title) > 3*len(path) || taken[path] {
		path = file
	}
	for n, base := 2, path; taken[path]; n++ {
		path = fmt.Sprintf("%s-%d", base, n)
	}
	return path
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if first, _, ok := strings.Cut(line, ". "); ok {
		line = first + "."
	}
	return strings.TrimSpace(mdMarks.ReplaceAllString(line, ""))
}

// siteAt is a site being written, whatever else changes in the app meanwhile.
type siteAt struct {
	r  *run
	id string
}

func (s *siteAt) change(f func(a *domain.App)) error {
	s.r.a.appMu.Lock()
	defer s.r.a.appMu.Unlock()
	a, err := s.r.a.store.App(s.r.ctx, s.r.wsID, s.id)
	if err != nil {
		return err
	}
	f(&a)
	settle(&a)
	sortSite(&a)
	_, err = s.r.a.store.SaveApp(s.r.ctx, a)
	return err
}

// putPage adds a page, or puts it in the place of the one with its id.
func putPage(a *domain.App, p domain.AppPage) {
	for i := range a.Pages {
		if p.ID != "" && a.Pages[i].ID == p.ID {
			a.Pages[i] = p
			return
		}
	}
	a.Pages = append(a.Pages, p)
}

// sortSite puts the pages in the order they are read: the first page, those of
// the guide in its order, then the others as they were.
func sortSite(a *domain.App) {
	at := map[string]int{}
	for i, p := range docs.GuidePages() {
		at[guideMark+p.Name] = i + 1
	}
	order := func(p domain.AppPage) int {
		if p.Path == "" {
			return 0
		}
		if m, ok := readMark(p.Source); ok && at[m.From] > 0 {
			return at[m.From]
		}
		return len(at) + 1
	}
	slices.SortStableFunc(a.Pages, func(p, q domain.AppPage) int { return order(p) - order(q) })
}

// settle gives the links between pages of the guide their addresses in the
// site: "tables.md#add" becomes "/tabelas#adicionar". A link to a page that is
// not there yet stays as it is until that page is saved. Pages somebody
// changed are not touched.
func settle(a *domain.App) {
	type page struct {
		path  string
		heads map[string]string // the anchor of a heading in the guide → in the site
	}
	texts := map[string]string{}
	for _, p := range docs.GuidePages() {
		texts[guideMark+p.Name] = p.Text
	}
	to := map[string]page{}
	for _, p := range a.Pages {
		m, ok := readMark(p.Source)
		if !ok {
			continue
		}
		heads := map[string]string{}
		from, here := mdpage.Read(texts[m.From]).Headings, mdpage.Read(pageText(p)).Headings
		for i, h := range from {
			if len(from) == len(here) {
				heads[domain.SlugOf(h.Text)] = domain.SlugOf(here[i].Text)
			}
		}
		to[strings.TrimPrefix(m.From, guideMark)+".md"] = page{p.Path, heads}
	}
	for i := range a.Pages {
		p := &a.Pages[i]
		m, ok := readMark(p.Source)
		if !ok || byHand(*p, m) {
			continue
		}
		own := to[strings.TrimPrefix(m.From, guideMark)+".md"]
		for _, b := range p.AllBlocks() {
			for _, k := range []string{"text", "subtitle"} {
				text, _ := b.Props[k].(string)
				if text == "" {
					continue
				}
				b.Props[k] = mdpage.Links(text, func(picture bool, _, l string) string {
					file, anchor, cut := strings.Cut(l, "#")
					if file == "" && own.heads[anchor] != "" { // a heading of this page
						return "#" + own.heads[anchor]
					}
					t, ok := to[file]
					if picture || !ok {
						return l
					}
					if l = "/" + t.path; cut {
						if h := t.heads[anchor]; h != "" {
							anchor = h
						}
						l += "#" + anchor
					}
					return l
				})
			}
		}
		m.Text = markOf(pageText(*p))
		p.Source = m.String()
	}
}

// siteProgress tells who is watching how far the site is.
func (r *run) siteProgress(in map[string]any, done, total int, page string) {
	id := s(in, "_callId")
	if id == "" || total == 0 {
		return
	}
	r.emit("agent.tool", map[string]any{"id": id, "name": "write_site", "status": "running", "done": done, "total": total, "about": page})
}

// owe remembers a site that is not whole, so the turn does not end on it.
func (r *run) owe(slug string, lang siteLang, left int, failed bool) {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if left == 0 || failed {
		r.site = nil
		return
	}
	asked := 0
	if r.site != nil {
		asked = r.site.asked
	}
	r.site = &siteOwed{left: left, asked: asked, again: fmt.Sprintf("write_site with app: %q, language: %q", slug, lang.Code)}
}

// siteLeft sends a turn that would end with a site half written back to it.
func (r *run) siteLeft() string {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if r.site == nil || r.site.asked >= siteAsks {
		return ""
	}
	r.site.asked++
	return fmt.Sprintf("(From capivaraflow, not from the person.) The site is not whole: %d pages are still to be written. Call %s now, to go on from where it stopped.", r.site.left, r.site.again)
}

func (r *run) audit(action string, a domain.App) {
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: action, Target: a.ID, TargetName: a.Name, Via: "assistant", Details: map[string]any{"slug": a.Slug, "access": a.Access}})
}

func (r *run) siteResult(a domain.App, written, left int, wrong []map[string]any, kept []string, failed error, note string) (any, error) {
	if failed != nil && written == 0 && r.ctx.Err() == nil {
		return nil, fmt.Errorf("no page could be written: %w", failed)
	}
	res := map[string]any{"saved": a.Slug, "id": a.ID, "address": r.a.link("/apps/" + a.ID), "editor": r.a.link("/apps/" + a.ID + "/edit"),
		"access": a.Access, "opensFor": whoOpens(a.Access), "written": written, "pages": len(a.Pages), "left": left, "note": note}
	if len(wrong) > 0 {
		res["toCheck"] = wrong
		res["note"] = note + ` In the pages under "toCheck" something still differs from the source after three attempts: tell the person which, or have one written again with rewrite.`
	}
	if len(kept) > 0 {
		res["changedByHand"] = kept
	}
	if left == 0 {
		if n := append(AppNotes(a), r.appTrouble(a)...); len(n) > 0 {
			res["look"] = n
		}
	}
	return res, nil
}

// nameList reads a list of names a model wrote, or one alone.
func nameList(v any) (out []string) {
	switch v := v.(type) {
	case string:
		return splitNames(v)
	case []any:
		for _, e := range v {
			if n, ok := e.(string); ok && strings.TrimSpace(n) != "" {
				out = append(out, strings.TrimSpace(n))
			}
		}
	}
	return out
}
