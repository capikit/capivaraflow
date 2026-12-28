package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
)

// AppGuide teaches a model how to describe an app and how to write a site
// with it; the MCP endpoint uses it too.
const AppGuide = domain.AppGuide + `

Writing a site (documentation, a guide, a help centre, a landing page):
- Write every page, title and menu entry in the language the user writes in, unless they ask for another; the language of the source does not matter.
- A site with a lot to say has several pages, one per subject, never one page of summaries. Decide the list of pages first. Save the app with its home page: what it is, and a link to every page. Then take one subject at a time: read its source, section by section, and add its page written in full, with the explanations, steps, tables, commands and examples of the source (code goes in fenced blocks). Read only what the next page needs.
- Write for who reads it: someone who uses the product wants to know what it does and how to do it, not source files, function names or how the code works.
- "Complete" means that every subject of the source has its page, written from all of its sections. Finish only when every page of the list is saved; then fix what "look" in the last answer points at.`

func (r *run) listApps(map[string]any) (any, error) {
	list, err := r.a.store.ListApps(r.ctx, r.wsID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		blocks := 0
		for _, p := range a.Pages {
			blocks += len(p.AllBlocks())
		}
		out = append(out, map[string]any{"id": a.ID, "name": a.Name, "slug": a.Slug, "address": r.a.link("/apps/" + a.ID),
			"access": a.Access, "pages": len(a.Pages), "blocks": blocks})
	}
	return map[string]any{"apps": out}, nil
}

func (r *run) getApp(in map[string]any) (any, error) {
	a, err := r.a.store.App(r.ctx, r.wsID, s(in, "app"))
	if err != nil {
		return nil, fmt.Errorf("app %q not found", s(in, "app"))
	}
	if v := s(in, "page"); v != "" {
		path := strings.Trim(strings.ToLower(v), "/ ")
		for _, p := range a.Pages {
			if p.Path == path || strings.EqualFold(p.Title, v) {
				return map[string]any{"app": a.Slug, "page": p}, nil
			}
		}
		if path != "" && path != "home" {
			return nil, fmt.Errorf("the app %q has no page %q; its pages: %s", a.Name, v, strings.Join(pageNames(a), "; "))
		}
		if home := siteHome(a); home != nil {
			return map[string]any{"app": a.Slug, "page": *home}, nil
		}
	}
	if b, _ := json.Marshal(a); len(b) > wholeApp {
		// Cut at the end it would be taken for the whole of it.
		pages := pageNames(a)
		a.Pages = nil
		return map[string]any{"app": a, "pages": pages,
			"note": "A large app, so its pages come only by name: read one with {app, page: its path}, and change it with save_app_page. Do not call save_app with pages: those given replace all of them."}, nil
	}
	return a, nil
}

// wholeApp is how large an app may be, in characters, to be read at once.
const wholeApp = 28000

// pageNames lists the pages of an app: the path and the title of each.
func pageNames(a domain.App) []string {
	out := make([]string, 0, len(a.Pages))
	for _, p := range a.Pages {
		out = append(out, "/"+p.Path+" "+p.Title)
	}
	return out
}

// saveApp creates an app, or changes one: what is left out of an app that
// exists stays as it is.
func (r *run) saveApp(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	var a domain.App
	eachPage(in["app"], shapePage)
	b, _ := json.Marshal(in["app"])
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("app: %w (app_guide says how an app is written)", err)
	}
	// The app with this id or slug, if there is one.
	key := a.ID
	if key == "" {
		key = a.Slug
	}
	if key == "" {
		key = domain.SlugOf(a.Name)
	}
	project, err := r.projectID(in)
	if err != nil {
		return nil, err
	}
	r.a.appMu.Lock()
	defer r.a.appMu.Unlock()
	action, was := "app.create", ""
	var filled []string
	var before []domain.AppPage
	if cur, err := r.a.store.App(r.ctx, r.wsID, key); err == nil {
		action, was, filled, before = "app.update", cur.Access, tablesOfForms(cur), cur.Pages
		id := cur.ID
		if given, _ := in["app"].(map[string]any); given["pages"] != nil {
			cur.Pages = nil // a page written now is not mixed with the one there was
		}
		if err := json.Unmarshal(b, &cur); err != nil {
			return nil, fmt.Errorf("app: %w (app_guide says how an app is written)", err)
		}
		a = cur
		a.ID = id
	} else {
		// A new app is written by the guide, not from a guess: whoever did
		// not read it gets it now, once.
		if !r.guideRead.Swap(true) {
			return nil, errors.New("nothing was saved yet: this is how apps are written. Read it, then call save_app again with the app written this way.\n\n" + AppGuide)
		}
		a.ID, a.CreatedBy = "", r.user.ID
		if project == "" { // next to the workflow that fills it
			project = r.flowProject()
		}
	}
	a.WorkspaceID = r.wsID
	if project != "" {
		a.ProjectID = project
	}
	closed := false
	if a.Access == domain.AppPublic && was != domain.AppPublic && !askedPublic(s(in, "publicBecause"), r.personSaid()) {
		if a.Access, closed = was, true; was == "" {
			a.Access = domain.AppInternal
		}
	}
	if err := wordless(a.Pages); err != nil {
		return nil, err
	}
	if err := r.othersForms(a, filled); err != nil {
		return nil, err
	}
	tidyApp(&a, before)
	out, err := r.storeApp(a, action)
	if res, ok := out.(map[string]any); ok && closed {
		res["note"] = "Saved, but it opens for " + whoOpens(a.Access) + `: opening it to everybody takes the user's own words. If they did ask for that, call save_app again with only {"app": {"slug": "` + s(res, "saved") +
			`", "access": "public"}, "publicBecause": "their words, copied from their message"}; if not, leave it and tell them who can open it.`
	}
	return out, err
}
