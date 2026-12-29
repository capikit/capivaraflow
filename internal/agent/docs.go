package agent

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"capivaraflow/docs"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// docPart is how much of a page one call returns: a page is read in parts
// so a long one never fills the model's context at once.
const docPart = 16000

// referenceDocs are the notes of those who change capivaraflow's code, asked
// for as reference/NAME: what a person needs is in the guide.
const referenceDocs = "reference/"

// docPages are the pages product_docs reads: the guide by the name of each
// page, the names on the screen as this person sees them, and the notes for
// developers under reference/.
func (r *run) docPages() map[string]string {
	lang, err := readLang(r.user.Locale)
	if err != nil {
		lang = siteLangs[0]
	}
	out := map[string]string{}
	entries, _ := fs.ReadDir(docs.Pages, ".")
	for _, e := range entries {
		if b, err := fs.ReadFile(docs.Pages, e.Name()); err == nil {
			out[referenceDocs+strings.ToLower(strings.TrimSuffix(e.Name(), ".md"))] = string(b)
		}
	}
	for _, p := range docs.GuidePages() {
		out[p.Name] = lang.ready(p.Text, nil, nil)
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
	pages := r.docPages()
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s(in, "page")), ".md")), "guide/")
	if _, ok := pages[name]; !ok && pages[referenceDocs+name] != "" {
		name = referenceDocs + name
	}
	text, known := pages[name]
	// A page that is not there gets the list too (models ask for "index"
	// or guess a name): an error would only be asked again.
	if !known {
		return r.withSite(docList(pages, name), ""), nil
	}
	if title := strings.TrimSpace(s(in, "section")); title != "" {
		sec, ok := docSection(text, title)
		if !ok {
			return nil, fmt.Errorf("page %q has no section %q; its sections: %s", name, title, strings.Join(docSections(text), "; "))
		}
		text = sec
	} else if _, asked := in["part"]; !asked && len(docParts(text)) > 1 {
		// A long page first shows what it holds, so only what matters is read.
		return r.withSite(map[string]any{"page": name, "title": docTitle(text), "parts": len(docParts(text)), "sections": docSections(text),
			"note": "A long page: read one section with {page, section}, or all of it with {page, part} from 1."}, name), nil
	}
	parts := docParts(text)
	n := 1
	if f, ok := in["part"].(float64); ok && f >= 1 {
		n = int(f)
	}
	if n > len(parts) {
		return nil, fmt.Errorf("page %q has %d parts", name, len(parts))
	}
	return r.withSite(map[string]any{"page": name, "part": n, "parts": len(parts), "text": parts[n-1]}, name), nil
}

// withSite adds to what product_docs answers where the words of a site made
// from the guide are, when the workspace has one. "Change this word in the
// documentation" is about that site, and a model that has only read the guide
// tells the person that nothing can be changed.
func (r *run) withSite(out map[string]any, page string) map[string]any {
	list, err := r.a.store.ListApps(r.ctx, r.wsID)
	if err != nil {
		return out
	}
	var sites []string
	for _, a := range list {
		for _, p := range a.Pages {
			if m, ok := readMark(p.Source); !ok || page != "" && m.From != guideMark+page {
				continue
			}
			what, path := "made from this guide", "its path"
			if page != "" {
				what, path = fmt.Sprintf("whose page %q was written from this one", p.Title), "/"+p.Path
			}
			sites = append(sites, fmt.Sprintf("the app %q, %s: get_app {app: %q, page: %q}, then save_app_page", a.Name, what, a.Slug, path))
			break
		}
	}
	if len(sites) > 0 {
		out["site"] = "A site has words of its own, which are not in this text. When the person speaks of what their documentation site says, or wants it changed, read and change it there: " + strings.Join(sites, "; ") + "."
	}
	return out
}

// docList is the index of the documentation, the guide first.
func docList(pages map[string]string, asked string) map[string]any {
	var guide []map[string]any
	for _, g := range docs.Guide().Groups {
		list := make([]string, 0, len(g.Pages))
		for _, p := range g.Pages {
			list = append(list, fmt.Sprintf("%s: %s. %s", p.Name, p.Title, p.Summary))
		}
		guide = append(guide, map[string]any{"group": g.Title, "about": g.About, "pages": list})
	}
	var reference []string
	for n, text := range pages {
		if strings.HasPrefix(n, referenceDocs) {
			reference = append(reference, n+": "+docTitle(text))
		}
	}
	sort.Strings(reference)
	note := ""
	if asked != "" && asked != "index" && asked != "list" && asked != "pages" && asked != "readme" {
		note = fmt.Sprintf("There is no page %q. ", asked)
	}
	return map[string]any{"guide": guide, "reference": reference,
		"note": note + "Read a page with {page}: a long one lists its sections to read one at a time ({page, section}). The guide is what to answer people from; reference is how the code works, for those who change it. The names in bold are those on the screen of the person you talk to: use them as they are. A site with this documentation is made with write_site, which writes every page of the guide in the language you say; do not write it page by page."}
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
