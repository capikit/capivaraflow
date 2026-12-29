package agent

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
// touched. Parts are the marks of the sections of that text, one after the
// other, so that only the sections that changed are written again: a page
// written before there were any has none.
type siteMark struct{ From, Lang, Source, Text, Parts string }

func readMark(v string) (m siteMark, ok bool) {
	f := strings.Fields(v)
	if len(f) != 4 && len(f) != 5 || !strings.HasPrefix(f[0], guideMark) {
		return m, false
	}
	return siteMark{f[0], f[1], f[2], f[3], strings.Join(f[4:], "")}, true
}

func (m siteMark) String() string {
	return strings.TrimSpace(strings.Join([]string{m.From, strings.ReplaceAll(m.Lang, " ", "_"), m.Source, m.Text, m.Parts}, " "))
}

func (m siteMark) is(l siteLang) bool { return m.Lang == strings.ReplaceAll(l.Code, " ", "_") }

func markOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:5])
}

// pageText is all a page says.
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

// pageMark tells a page from the same one with other words or blocks.
func pageMark(p domain.AppPage) string {
	kinds := ""
	for _, b := range p.AllBlocks() {
		kinds += b.Type + " "
	}
	return markOf(kinds + "\n" + pageText(p))
}

// byHand reports whether somebody changed a page after it was written.
func byHand(p domain.AppPage, m siteMark) bool { return pageMark(p) != m.Text }

// partMark is how many characters the mark of a section has.
const partMark = 6

// partMarks are the marks of the sections of a page of the guide. A glossary
// has none: its rows change places in another language (inOrder), so what a
// section of the site says is not what that section of its source does.
func partMarks(text string) (marks []string) {
	for _, s := range mdpage.Sections(strings.TrimSpace(text)) {
		if first, _, _ := strings.Cut(s, "\n"); stretch.MatchString(first) {
			return nil
		}
		marks = append(marks, markOf(strings.TrimSpace(s))[:partMark])
	}
	return marks
}

// siteTask is a page of the site still to write.
type siteTask struct {
	page  docs.GuidePage
	was   *domain.AppPage // the page of the site it takes the place of
	whole bool            // the person asked for it to be written again
	tries int             // how many times it could not be written
}

// earlier is what a page of the site says in each section, with the marks of
// the sections of the source it was written from.
type earlier struct{ marks, text []string }

// before gives what the page says now, to write only what changed. Nothing
// when it is written for the first time, in another language or whole, and
// for a page of when no marks of the sections were kept.
func (t siteTask) before(l siteLang) (e earlier) {
	if t.was == nil || t.whole {
		return e
	}
	m, _ := readMark(t.was.Source)
	text := mdpage.Sections(strings.TrimSpace(pageText(*t.was)))
	if !m.is(l) || len(m.Parts) != len(text)*partMark {
		return e
	}
	for i := range text {
		e.marks = append(e.marks, m.Parts[i*partMark:(i+1)*partMark])
	}
	e.text = text
	return e
}

// siteOwed is a site a turn began and did not finish.
type siteOwed struct {
	app    string // its id
	left   int
	asked  int
	again  string // the call that goes on with it
	failed bool   // the model stopped answering
}

func (r *run) writeSite(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	lang, err := readLang(s(in, "language"))
	if err != nil {
		return nil, err
	}
	site, app, err := r.siteApp(in)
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
	w := &siteWriter{lang: lang, notes: s(in, "notes"), part: partFor(window), readTwice: partFor(window) == sitePart, ask: func(system, text string) (string, error) {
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
	return r.fillSite(in, site, app, w)
}

// siteRetries is how many times a page is asked for when the provider is
// busy: about four minutes, longer than a limit of requests in a minute.
const siteRetries = 11

// siteIcon stands for the site in its header, in the browser's tab and on a
// phone's home screen: the guide is about capivaraflow, so it is its mark.
const siteIcon = "/icon-192.png"

// partFor is how much of a page a model writes at once: the source and what
// is written from it take the window together, beside the instructions.
func partFor(window int) int { return min(sitePart, max(1200, (window-2500)*3/5)) }

// siteApp finds the app the site goes in; one that is not there yet comes
// without an id.
func (r *run) siteApp(in map[string]any) (*siteAt, domain.App, error) {
	name, key := s(in, "name"), s(in, "app")
	if name == "" && key == "" {
		return nil, domain.App{}, errors.New("name: say what the site is called, in its language; or app, the one to write it in")
	}
	if key == "" {
		key = domain.SlugOf(name)
	}
	project, err := r.projectID(in)
	if err != nil {
		return nil, domain.App{}, err
	}
	a, err := r.a.store.App(r.ctx, r.wsID, key)
	if err != nil {
		if name == "" {
			return nil, a, fmt.Errorf("app %q not found: see list_apps, or give a name to make a new one", key)
		}
		a = domain.App{Name: name, WorkspaceID: r.wsID, CreatedBy: r.user.ID, Access: domain.AppInternal, Icon: siteIcon, Theme: domain.AppTheme{Layout: "docs"}}
		if project == "" {
			project = r.flowProject()
		}
	}
	site := &siteAt{r: r, id: a.ID, project: project}
	if s(in, "access") == domain.AppPublic && a.Access != domain.AppPublic {
		if !askedPublic(s(in, "publicBecause"), r.personSaid()) {
			return nil, a, errors.New(`nothing was written: opening the site to everybody takes the user's own words. If they asked for that, call again with publicBecause: their words, copied from their message; if not, leave access out and tell them who can open it`)
		}
		site.access = domain.AppPublic
	}
	site.settings(&a)
	return site, a, nil
}

// fillSite writes the pages the site lacks, and those whose source changed.
func (r *run) fillSite(in map[string]any, site *siteAt, app domain.App, w *siteWriter) (any, error) {
	began, isNew := time.Now(), app.ID == ""
	replace, _ := in["replace"].(bool)
	tasks, kept, gone := siteTasks(app, w.lang, nameList(in["rewrite"]))
	home := siteHome(app)
	newHome := home == nil || ours(home) && staleHome(home, w.lang) || replace && !ours(home)
	r.siteProgress(in, 0, len(tasks), "")

	// The names first: the menu, the titles, the words of the links.
	names, err := r.siteNames(app, w, tasks, newHome)
	if err != nil {
		return nil, fmt.Errorf("nothing was written yet: %w", err)
	}
	if isNew {
		app.Description = firstLine(names.index.Intro)
		app.Pages = []domain.AppPage{names.home(nil)}
		if app, err = r.a.store.SaveApp(r.ctx, app); err != nil {
			return nil, err
		}
		site.id = app.ID
		r.auditSite("app.create", app)
	} else if err := site.change(func(a *domain.App) {
		// A first page that somebody made stays until the site is whole.
		if newHome && (home == nil || ours(home)) {
			names.regroup(a)
			putPage(a, names.home(home))
		}
	}); err != nil {
		return nil, err
	}
	r.did.savedApp(site.id)

	res := r.sitePages(in, w, site, tasks, names, began)
	res.kept, res.left = kept, len(tasks)-res.written
	if res.left == 0 && (replace || len(gone) > 0) {
		if err := site.change(func(a *domain.App) {
			if first := siteHome(*a); replace && first != nil && !ours(first) {
				names.regroup(a)
				putPage(a, names.home(first))
				a.Theme.Layout, a.Icon = "docs", cmp.Or(a.Icon, siteIcon)
			}
			a.Pages = slices.DeleteFunc(a.Pages, func(p domain.AppPage) bool {
				_, mine := readMark(p.Source)
				return slices.Contains(gone, p.ID) || replace && !mine && p.Path != ""
			})
		}); err != nil {
			return nil, err
		}
	}
	out, err := r.a.store.App(r.ctx, r.wsID, site.id)
	if err != nil {
		return nil, err
	}
	if !isNew && site.changed {
		r.auditSite("app.update", out)
	}
	r.owe(out, w.lang, res)
	return r.siteAnswer(out, res)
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
	rewritten := map[string]bool{}
	for _, t := range tasks {
		if t.was != nil {
			rewritten[t.was.ID] = true
		}
	}
	taken := map[string]bool{"": true, "edit": true}
	for _, p := range app.Pages {
		m, ok := readMark(p.Source)
		if !ok || !m.is(w.lang) {
			// A page to be written in another language gets another address.
			taken[p.Path] = !rewritten[p.ID]
			continue
		}
		taken[p.Path] = true
		file := strings.TrimPrefix(m.From, guideMark) + ".md"
		n.paths[file], n.titles[file] = p.Path, p.Title
		if g := group[m.From]; g != "" && !newHome {
			n.groups[g] = p.Group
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
	p.Source = siteMark{homeMark, n.lang.Code, markOf(homeSource()), pageMark(p), ""}.String()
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
	p.Sections = []domain.AppSection{{Blocks: []domain.AppBlock{{Type: "text", W: 12, H: 1, Props: map[string]any{"text": strings.TrimSpace(text) + "\n"}}}}}
	p.Source = siteMark{guideMark + t.page.Name, n.lang.Code, markOf(t.page.Text), pageMark(p), strings.Join(partMarks(t.page.Text), "")}.String()
	return p
}

var guidePicture = regexp.MustCompile(`static/guide/en/([\w.-]+)$`)

// sitePages writes the pages, some at a time, and saves each when it is
// ready. It gives how many those are, what is still wrong in them and why the
// model stopped answering, if it did.
func (r *run) sitePages(in map[string]any, w *siteWriter, site *siteAt, tasks []siteTask, names siteWords, began time.Time) (did siteResult) {
	var mu sync.Mutex
	total, inARow := len(tasks), 0
	wrote := map[string]bool{} // by the name of the page in the guide
	var moves []move           // of this call; only inside site.change, one at a time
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
				text, parts, bad, err := t.page.Text, []string(nil), []string(nil), error(nil)
				if w.lang.Code != "en" {
					text, parts, bad, err = w.again(title, w.lang.ready(t.page.Text, names.titles, names.was), partMarks(t.page.Text), t.before(w.lang))
				}
				var p domain.AppPage
				if err == nil {
					err = site.change(func(a *domain.App) {
						// What stayed of the page was read before others moved.
						for _, m := range moves {
							text = m.links(text, false)
						}
						p = names.page(t, text)
						if t.was != nil {
							to := moved(a, *t.was, p)
							p = names.page(t, to.links(text, true))
							moves = append(moves, to)
						}
						putPage(a, p)
					})
				}
				mu.Lock()
				if err != nil {
					inARow++
					did.failed = err
					if t.tries++; t.tries < 2 {
						queue = append(queue, t)
					}
				} else {
					r.wroteSite(site.id, p.Path)
					inARow, wrote[t.page.Name] = 0, true
					if parts != nil {
						did.partly = append(did.partly, map[string]any{"page": p.Title, "written": parts})
					}
					if len(bad) > 0 {
						did.wrong = append(did.wrong, map[string]any{"page": p.Title, "path": "/" + p.Path, "what": shortened(bad)})
					}
				}
				n := len(wrote)
				mu.Unlock()
				r.siteProgress(in, n, total, title)
			}
		})
	}
	wg.Wait()
	if did.written = len(wrote); did.written == total {
		did.failed = nil
	} else if did.failed == nil {
		did.failed = r.ctx.Err()
	}
	return did
}

// wroteSite remembers a page this turn wrote, and siteWritten names those of a
// site in its order: the answer of a long call may not have reached the model,
// which calls again and finds nothing left to write.
func (r *run) wroteSite(app, path string) {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if r.siteDone[app] == nil {
		if r.siteDone == nil {
			r.siteDone = map[string]map[string]bool{}
		}
		r.siteDone[app] = map[string]bool{}
	}
	r.siteDone[app][path] = true
}

func (r *run) siteWritten(a domain.App) (titles []string) {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	for _, p := range a.Pages {
		if r.siteDone[a.ID][p.Path] {
			titles = append(titles, p.Title)
		}
	}
	return titles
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
		tasks = append(tasks, siteTask{page: p, was: q, whole: asked(p, q)})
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
	return strings.TrimSpace(domain.PlainMarkdown(line))
}

// siteAt is the app a site is written in, whatever else changes in it
// meanwhile.
type siteAt struct {
	r               *run
	id              string
	project, access string // what was asked for them, if anything
	changed         bool
}

func (s *siteAt) settings(a *domain.App) {
	if s.project != "" {
		a.ProjectID = s.project
	}
	if s.access != "" {
		a.Access = s.access
	}
}

func (s *siteAt) change(f func(a *domain.App)) error {
	s.r.a.appMu.Lock()
	defer s.r.a.appMu.Unlock()
	a, err := s.r.a.store.App(s.r.ctx, s.r.wsID, s.id)
	if err != nil {
		return err
	}
	was, _ := json.Marshal(a)
	s.settings(&a)
	f(&a)
	settle(&a)
	sortSite(&a)
	if now, _ := json.Marshal(a); bytes.Equal(was, now) {
		return nil
	}
	s.changed = true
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

// guideHeadings are those of each page of the guide, by its mark.
var guideHeadings = sync.OnceValue(func() map[string][]mdpage.Heading {
	out := map[string][]mdpage.Heading{}
	for _, p := range docs.GuidePages() {
		out[guideMark+p.Name] = mdpage.Read(p.Text).Headings
	}
	return out
})

// settle gives the links between pages of the guide their addresses in the
// site: "tables.md#add" becomes "/tabelas#adicionar". A link to a page that is
// not there yet stays as it is until that page is saved, and one to a heading
// that a page does not have yet ("/tabelas#add") is put right when it has it.
// Pages somebody changed are not touched.
func settle(a *domain.App) {
	type page struct {
		path  string
		heads map[string]string // the anchor of a heading in the guide → in the site
		has   map[string]bool   // the anchors there are
	}
	to := map[string]page{} // by the file in the guide and by the address in the site
	for _, p := range a.Pages {
		m, ok := readMark(p.Source)
		if !ok {
			continue
		}
		t := page{p.Path, map[string]string{}, map[string]bool{}}
		from, here := guideHeadings()[m.From], mdpage.Read(pageText(p)).Headings
		for i, h := range here {
			t.has[domain.SlugOf(h.Text)] = true
			if len(from) == len(here) {
				t.heads[domain.SlugOf(from[i].Text)] = domain.SlugOf(h.Text)
			}
		}
		to[strings.TrimPrefix(m.From, guideMark)+".md"], to["/"+p.Path] = t, t
	}
	for i := range a.Pages {
		p := &a.Pages[i]
		m, ok := readMark(p.Source)
		if !ok || byHand(*p, m) {
			continue
		}
		own := to[strings.TrimPrefix(m.From, guideMark)+".md"]
		eachText(*p, func(text string) string {
			return mdpage.Links(text, func(picture bool, _, l string) string {
				file, anchor, cut := strings.Cut(l, "#")
				if file == "" && own.heads[anchor] != "" { // a heading of this page
					return "#" + own.heads[anchor]
				}
				t, ok := to[file]
				if picture || !ok {
					return l
				}
				if h := t.heads[anchor]; h != "" && !(strings.HasPrefix(file, "/") && t.has[anchor]) {
					anchor = h
				}
				if l = "/" + t.path; cut {
					l += "#" + anchor
				}
				return l
			})
		})
		m.Text = pageMark(*p)
		p.Source = m.String()
	}
}

// move is a page that was written again: its address and its headings may have
// other names now.
type move struct {
	was, now string            // its address
	heads    map[string]string // the anchors it no longer has → those in their place
}

// links takes along the links a text has to the page, and to the headings of
// its own when it is the text of that page (own).
func (m move) links(text string, own bool) string {
	return mdpage.Links(text, func(picture bool, _, l string) string {
		path, anchor, cut := strings.Cut(l, "#")
		if picture || path != "/"+m.was && (path != "" || !own) {
			return l
		}
		if h := m.heads[anchor]; h != "" {
			anchor = h
		}
		if path != "" {
			path = "/" + m.now
		}
		if cut {
			path += "#" + anchor
		}
		return path
	})
}

// moved takes along the links the other pages have to one that is written
// again, and says how it moved.
func moved(a *domain.App, was, now domain.AppPage) move {
	to, has := move{was.Path, now.Path, map[string]string{}}, map[string]bool{}
	from, here := mdpage.Read(pageText(was)).Headings, mdpage.Read(pageText(now)).Headings
	for _, h := range here {
		has[domain.SlugOf(h.Text)] = true
	}
	for i, h := range from {
		if anchor := domain.SlugOf(h.Text); !has[anchor] && len(from) == len(here) {
			to.heads[anchor] = domain.SlugOf(here[i].Text)
		}
	}
	for i := range a.Pages {
		p := &a.Pages[i]
		m, ok := readMark(p.Source)
		if !ok || byHand(*p, m) || p.ID == was.ID {
			continue
		}
		eachText(*p, func(text string) string { return to.links(text, false) })
		m.Text = pageMark(*p)
		p.Source = m.String()
	}
	return to
}

// eachText changes the texts of a page.
func eachText(p domain.AppPage, f func(string) string) {
	for _, b := range p.AllBlocks() {
		for _, k := range []string{"text", "subtitle"} {
			if v, _ := b.Props[k].(string); v != "" {
				b.Props[k] = f(v)
			}
		}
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
func (r *run) owe(a domain.App, lang siteLang, did siteResult) {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if did.left == 0 {
		r.site = nil
		return
	}
	asked := 0
	if r.site != nil {
		asked = r.site.asked
	}
	r.site = &siteOwed{app: a.ID, left: did.left, asked: asked, failed: did.failed != nil,
		again: fmt.Sprintf("write_site with app: %q, language: %q", a.Slug, lang.Code)}
}

// siteLeft sends a turn that would end with a site half written back to it.
func (r *run) siteLeft() string {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if r.site == nil || r.site.failed || r.site.asked >= siteAsks {
		return ""
	}
	r.site.asked++
	return fmt.Sprintf("(From capivaraflow, not from the person.) The site is not whole: %d pages are still to be written. Call %s now, to go on from where it stopped.", r.site.left, r.site.again)
}

// halfSite says that an app is a site this turn did not finish ("" when it is
// not): its links and groups are then still to come.
func (r *run) halfSite(a domain.App) string {
	r.siteMu.Lock()
	defer r.siteMu.Unlock()
	if r.site == nil || r.site.app != a.ID {
		return ""
	}
	return fmt.Sprintf("%d of its pages are still to be written: %s goes on with them", r.site.left, r.site.again)
}

func (r *run) auditSite(action string, a domain.App) {
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: action, Target: a.ID, TargetName: a.Name, Via: "assistant", Details: map[string]any{"slug": a.Slug, "access": a.Access}})
}

// siteNamed is how many pages an answer names: after an update the person
// wants to know which they were, after a whole site they do not.
const siteNamed = 12

// siteResult is what a call of write_site did.
type siteResult struct {
	written, left int
	partly        []map[string]any // of the written, those in which some sections stayed as they were: which did not
	wrong         []map[string]any // pages that still differ from their source
	kept          []string         // pages somebody changed, left as they are
	failed        error            // why the model stopped answering
}

func (r *run) siteAnswer(a domain.App, did siteResult) (any, error) {
	if did.failed != nil && did.written == 0 {
		return nil, fmt.Errorf("no page could be written: %w", did.failed)
	}
	titles := r.siteWritten(a)
	var note string
	switch {
	case did.failed != nil:
		note = fmt.Sprintf("The model stopped answering and %d pages are still to be written: %v. What was written is saved. Tell the person so: the same request goes on from there later, also with another model.", did.left, did.failed)
	case did.left > 0:
		note = fmt.Sprintf("%d pages are still to be written: call write_site again now, with app: %q and the same settings, to go on.", did.left, a.Slug)
	case len(titles) == 0:
		note = "Every page was there and up to date: nothing had to be written."
	default:
		note = "The site is whole: every page of the guide is in it."
	}
	if did.written < len(titles) {
		note += ` "written" counts every call of this turn, also one whose answer did not arrive.`
	}
	res := map[string]any{"saved": a.Slug, "id": a.ID, "address": r.a.link("/apps/" + a.ID), "editor": r.a.link("/apps/" + a.ID + "/edit"),
		"access": a.Access, "opensFor": whoOpens(a.Access), "written": len(titles), "pages": len(a.Pages), "left": did.left}
	if len(titles) > 0 && len(titles) <= siteNamed {
		res["writtenPages"] = titles
	}
	if n := len(did.partly); n > 0 {
		note += fmt.Sprintf(" In %d of the written pages only the sections that changed in the guide were written: the others stayed word by word. Say so.", n)
		if n <= siteNamed {
			res["sections"] = did.partly
			note += ` Under "sections" are the ones written, by page: name them.`
		}
	}
	if len(did.wrong) > 0 {
		res["toCheck"] = did.wrong
		note += ` Under "toCheck" are the pages in which something still differs from the source after it was asked for again: tell the person which, or have them written once more with rewrite.`
	}
	if len(did.kept) > 0 {
		res["changedByHand"] = did.kept
		note += ` The pages under "changedByHand" were changed by somebody after they were written and were left as they are: say so; naming one in rewrite writes it again.`
	}
	res["note"] = note
	if did.left == 0 {
		if n := append(domain.AppNotes(a), r.appTrouble(a)...); len(n) > 0 {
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
