package agent

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"capivaraflow/docs"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// docPart is how much of a page one call returns: a page is read in parts
// so a long one never fills the model's context at once.
const docPart = 16000

// userDocs are the pages for people who use capivaraflow; the others are
// for those who change its code.
var userDocs = map[string]bool{"vision": true, "agent": true, "cli": true, "infrastructure": true, "nodes": true, "modules": true, "mcp": true, "security": true}

// docPages are the documentation pages by name (without ".md").
func docPages() map[string]string {
	out := map[string]string{}
	entries, _ := fs.ReadDir(docs.Pages, ".")
	for _, e := range entries {
		if b, err := fs.ReadFile(docs.Pages, e.Name()); err == nil {
			out[strings.ToLower(strings.TrimSuffix(e.Name(), ".md"))] = string(b)
		}
	}
	return out
}

// docParts cuts a page at line ends into parts of about docPart characters,
// preferring to start a part at a heading.
func docParts(text string) []string {
	var parts []string
	var cur strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		heading := strings.HasPrefix(line, "#")
		if cur.Len() > 0 && (cur.Len()+len(line) > docPart || (heading && cur.Len() > docPart*3/4)) {
			parts = append(parts, cur.String())
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func docTitle(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if t, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

// docSections are a page's second-level headings, in order.
func docSections(text string) []string {
	var out []string
	fence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "```") {
			fence = !fence
		}
		if t, ok := strings.CutPrefix(line, "## "); ok && !fence {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return out
}

// docSection is the text under one second-level heading of a page (the
// heading included), found by its title whatever the case.
func docSection(text, title string) (string, bool) {
	var cur strings.Builder
	in, fence := false, false
	for _, line := range strings.SplitAfter(text, "\n") {
		if strings.HasPrefix(line, "```") {
			fence = !fence
		}
		if t, ok := strings.CutPrefix(line, "## "); ok && !fence {
			if in {
				break
			}
			in = strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(title))
		}
		if in {
			cur.WriteString(line)
		}
	}
	return cur.String(), in || cur.Len() > 0
}

// productDocs reads capivaraflow's own documentation: without a page, the
// list of pages; with one, a part of it.
func (r *run) productDocs(in map[string]any) (any, error) {
	pages := docPages()
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s(in, "page")), ".md"))
	// A page that is not there gets the list too (models ask for "index"
	// or guess a name): an error would only be asked again.
	_, known := pages[name]
	if !known {
		names := make([]string, 0, len(pages))
		for n := range pages {
			names = append(names, n)
		}
		sort.Strings(names)
		list := make([]map[string]any, 0, len(names))
		for _, n := range names {
			readers := "people who use capivaraflow"
			if !userDocs[n] {
				readers = "people who change its code"
			}
			list = append(list, map[string]any{"page": n, "title": docTitle(pages[n]), "parts": len(docParts(pages[n])), "for": readers})
		}
		note := ""
		if name != "" && name != "index" && name != "list" && name != "pages" {
			note = fmt.Sprintf("There is no page %q. ", name)
		}
		return map[string]any{"pages": list,
			"note": note + "Read a page with {page}: a short one comes whole, a long one lists its sections to read one at a time ({page, section}). Documentation for users covers every page marked for people who use capivaraflow."}, nil
	}
	text := pages[name]
	if title := strings.TrimSpace(s(in, "section")); title != "" {
		sec, ok := docSection(text, title)
		if !ok {
			return nil, fmt.Errorf("page %q has no section %q; its sections: %s", name, title, strings.Join(docSections(text), "; "))
		}
		text = sec
	} else if _, asked := in["part"]; !asked && len(docParts(text)) > 1 {
		// A long page first shows what it holds, so only what matters is read.
		return map[string]any{"page": name, "title": docTitle(text), "parts": len(docParts(text)), "sections": docSections(text),
			"note": "A long page: read one section with {page, section}, or all of it with {page, part} from 1."}, nil
	}
	parts := docParts(text)
	n := 1
	if f, ok := in["part"].(float64); ok && f >= 1 {
		n = int(f)
	}
	if n > len(parts) {
		return nil, fmt.Errorf("page %q has %d parts", name, len(parts))
	}
	r.noteRead(name, docSections(parts[n-1]))
	return map[string]any{"page": name, "part": n, "parts": len(parts), "text": parts[n-1]}, nil
}

// noteRead remembers which sections of a page this turn has read.
func (r *run) noteRead(page string, sections []string) {
	r.docsMu.Lock()
	defer r.docsMu.Unlock()
	if r.docsRead == nil {
		r.docsRead = map[string]map[string]bool{}
	}
	if r.docsRead[page] == nil {
		r.docsRead[page] = map[string]bool{}
	}
	for _, s := range sections {
		r.docsRead[page][s] = true
	}
}

// docsLeft says how much of the documentation for users this turn has read,
// when it is writing from it: models stop after a few pages and call the
// result complete. Empty when it read none, or all.
func (r *run) docsLeft() string {
	r.docsMu.Lock()
	defer r.docsMu.Unlock()
	if len(r.docsRead) == 0 {
		return ""
	}
	pages := docPages()
	names := make([]string, 0, len(userDocs))
	for n := range userDocs {
		names = append(names, n)
	}
	sort.Strings(names)
	var none, some []string
	for _, n := range names {
		all := docSections(pages[n])
		read, ok := r.docsRead[n]
		if !ok {
			none = append(none, n)
			continue
		}
		var left []string
		for _, s := range all {
			if !read[s] {
				left = append(left, s)
			}
		}
		if len(left) > 0 {
			some = append(some, fmt.Sprintf("%s (%d of %d sections read; left: %s)", n, len(all)-len(left), len(all), strings.Join(left, "; ")))
		}
	}
	if len(none)+len(some) == 0 {
		return ""
	}
	out := "If the person asked for the complete documentation, it is not finished: go on with product_docs and save_app_page, and do not say it is complete before this list is empty."
	if len(none) > 0 {
		out += " Pages not read: " + strings.Join(none, ", ") + "."
	}
	if len(some) > 0 {
		out += " Read in part: " + strings.Join(some, ", ") + "."
	}
	return out
}

// listProjects lists the workspace's projects and what each holds.
func (r *run) listProjects(map[string]any) (any, error) {
	list, err := r.a.store.ListProjects(r.ctx, r.wsID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		out = append(out, map[string]any{"name": p.Name, "description": p.Description, "workflows": p.Workflows,
			"tables": p.Tables, "apps": p.Apps, "infra": p.InfraTotal})
	}
	return map[string]any{"projects": out}, nil
}

// createProject makes a project, or says it is already there.
func (r *run) createProject(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	name, err := domain.ValidName("name", s(in, "name"))
	if err != nil {
		return nil, err
	}
	if p, ok := r.findProject(name); ok {
		r.putIn(p.ID)
		return map[string]any{"project": p.Name, "existed": true}, nil
	}
	p := &domain.Project{WorkspaceID: r.wsID, Name: name, Description: strings.TrimSpace(s(in, "description"))}
	if err := r.a.store.CreateProject(r.ctx, p); err != nil {
		return nil, err
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "project.create", Target: p.ID, TargetName: p.Name, ProjectID: p.ID, Via: "assistant"})
	r.putIn(p.ID)
	return map[string]any{"project": p.Name, "created": true}, nil
}

func (r *run) findProject(ref string) (store.ProjectSummary, bool) {
	list, err := r.a.store.ListProjects(r.ctx, r.wsID)
	if err != nil {
		return store.ProjectSummary{}, false
	}
	for _, p := range list {
		if p.ID == ref || strings.EqualFold(p.Name, strings.TrimSpace(ref)) {
			return p, true
		}
	}
	return store.ProjectSummary{}, false
}

// projectID resolves the project a tool call names (by name or id): "" when
// it names none, an error that lists the projects when it names an unknown one.
func (r *run) projectID(in map[string]any) (string, error) {
	ref := strings.TrimSpace(s(in, "project"))
	if ref == "" {
		return "", nil
	}
	if p, ok := r.findProject(ref); ok {
		r.putIn(p.ID)
		return p.ID, nil
	}
	return "", fmt.Errorf("no project %q in this workspace: see list_projects, or make it with create_project", ref)
}

// flowProject is the project of the workflow being built: what is made for it
// goes there too. With no workflow open it is the project this turn made or put
// something in last: "all of it in a project called Shop" is said once, and the
// address of the site goes there with the site. "" when there is neither.
func (r *run) flowProject() string {
	if wf, err := r.a.store.Workflow(r.ctx, r.wsID, r.flow()); err == nil {
		return wf.ProjectID
	}
	r.openMu.Lock()
	defer r.openMu.Unlock()
	return r.place
}

func (r *run) putIn(project string) {
	r.openMu.Lock()
	defer r.openMu.Unlock()
	r.place = project
}

// How much of what was read a page should hold: a sixth (the documentation
// says a lot that a reader of a site does not need), and never asked for
// more than fullPage characters.
const (
	thinShare = 6
	fullPage  = 6000
)

// docsThin names the pages of an app that hold a summary of the
// documentation page they are about, counting only what this turn read of it.
func (r *run) docsThin(a domain.App) string {
	r.docsMu.Lock()
	defer r.docsMu.Unlock()
	pages := docPages()
	var thin []string
	for _, p := range a.Pages {
		doc := p.Path
		for n := range r.docsRead {
			if aboutDoc(p.Path, n) {
				doc = n
			}
		}
		sections, ok := r.docsRead[doc]
		if !ok || !userDocs[doc] {
			continue
		}
		read := 0
		for title := range sections {
			text, _ := docSection(pages[doc], title)
			read += len(text)
		}
		written := wordsOn(p)
		if want := min(read/thinShare, fullPage); written < want {
			thin = append(thin, fmt.Sprintf("/%s (%d characters, from %d read: at least %d)", p.Path, written, read, want))
		}
	}
	if len(thin) == 0 {
		return ""
	}
	return "Written as a summary, not in full: " + strings.Join(thin, ", ") + ". Save each again with save_app_page: every section the reader needs, with its steps, tables, commands and examples."
}

// wordsOn counts the characters of a page's text blocks.
func wordsOn(p domain.AppPage) int {
	n := 0
	for _, b := range p.AllBlocks() {
		if words(b) {
			t, _ := b.Props["text"].(string)
			n += len(t)
		}
	}
	return n
}

// siteDocs is how many documentation pages a turn reads before the app it
// saves is taken for a site of the documentation, not a page about one subject.
const siteDocs = 4

// docsNext sends a turn that wrote a site of the documentation back to the
// next page it left out or only summarised, one page at a time and once for
// each, instead of letting it end on a site called complete. "" when nothing
// is left, or the turn was about something else.
func (r *run) docsNext() string {
	r.docsMu.Lock()
	defer r.docsMu.Unlock()
	if r.sub != nil || r.docsSite == nil || len(r.docsRead) < siteDocs {
		return ""
	}
	pages := docPages()
	names := make([]string, 0, len(userDocs))
	for n := range userDocs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		want := min(len(pages[n])/thinShare, fullPage)
		at, written := "", 0
		for _, p := range r.docsSite.Pages {
			if aboutDoc(p.Path, n) {
				at, written = p.Path, wordsOn(p)
				break
			}
		}
		if written >= want || r.docsAsked[n] {
			continue
		}
		if r.docsAsked == nil {
			r.docsAsked = map[string]bool{}
		}
		r.docsAsked[n] = true
		state := fmt.Sprintf("no page of the site has the path of the documentation page %q", n)
		where := fmt.Sprintf("the page of the site about it (a new one at /%s if there is none)", n)
		if at != "" {
			state = fmt.Sprintf("/%s holds %d characters of the documentation page %q, which has %d", at, written, n, len(pages[n]))
			where = "/" + at + " (same path)"
		}
		return fmt.Sprintf("(From capivaraflow, not from the person.) The site is not finished: %s. Do only this one now: read %q with product_docs, all its parts or sections, then write %s in full with save_app_page, at least %d characters in the site's language: every section a reader needs, with its steps, tables, commands and examples. Then tell the person in one line what you added, and the site's address. If the person asked for a short text, change nothing and say so in one line.", state, n, where, want)
	}
	return ""
}

var docsWord = regexp.MustCompile(`^(docs?|documentation|guide)[-/]`)

// aboutDoc says whether a page's path names a documentation page: the same
// word, or its beginning (/infra for infrastructure), also after a word that
// only says it is documentation (/docs-agent, /docs/agent).
func aboutDoc(path, doc string) bool {
	path = docsWord.ReplaceAllString(path, "")
	return path == doc || len(path) >= 3 && strings.HasPrefix(doc, path) || strings.HasPrefix(path, doc+"-")
}
