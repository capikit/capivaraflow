package domain

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

// An app keeps versions as the people who change it would count them: what a
// person, or the assistant for them, does in one go is one version, however
// many times it was saved meanwhile (the editor saves while one types, the
// assistant page by page).
const (
	// AppVersionsKept is how many versions an app keeps, what it is now
	// included, and AppVersionsBytes the room they may take together: an app
	// of many long pages keeps fewer, and always the one before.
	AppVersionsKept  = 30
	AppVersionsBytes = 8 << 20
	// AppVersionPause: a save of the same person, the same way, this soon
	// after the last goes on with the same version, for AppVersionSpan at
	// most, so that a day of work leaves places to go back to.
	AppVersionPause = 10 * time.Minute
	AppVersionSpan  = time.Hour
)

// AppVersion is an app as it was after a change.
type AppVersion struct {
	Number int `json:"number"`
	// Source is the way the change came in: form (the editor), assistant,
	// cli, api or mcp; empty for what an app was before versions were kept.
	Source string `json:"source"`
	// Actor is the person who made it, or for whom the assistant did.
	Actor     string `json:"actor,omitempty"`
	ActorName string `json:"actorName,omitempty"`
	// RestoredFrom is the version somebody went back to.
	RestoredFrom int `json:"restoredFrom,omitempty"`
	// Changes says what it changed; everything is new in the first.
	Changes AppChanges `json:"changes"`
	// Current marks what the app is now.
	Current   bool      `json:"current,omitempty"`
	CreatedAt time.Time `json:"createdAt"` // its first save
	UpdatedAt time.Time `json:"updatedAt"` // and the last
	// App is the whole app, left out of lists.
	App *App `json:"app,omitempty"`
}

// AppChanges says where an app differs from the version before.
type AppChanges struct {
	Added   []string `json:"added,omitempty"` // the titles of pages
	Changed []string `json:"changed,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Order   bool     `json:"order,omitempty"`   // of the pages
	Look    bool     `json:"look,omitempty"`    // the theme
	Details bool     `json:"details,omitempty"` // the name, the description, the icon
}

// As is the app as it was in a version. Which app it is, who can open it and
// what files and domains call it stay as they are now: going back to a
// version changes none of that.
func (a App) As(version App) App {
	version.ID, version.WorkspaceID, version.ProjectID, version.Slug, version.Access = a.ID, a.WorkspaceID, a.ProjectID, a.Slug, a.Access
	version.CreatedBy, version.CreatedAt, version.UpdatedAt = a.CreatedBy, a.CreatedAt, a.UpdatedAt
	return version
}

// Shape is what a version keeps of an app.
func (a App) Shape() App { return App{}.As(a) }

// SameShape tells whether two apps show the same.
func (a App) SameShape(b App) bool { return bytes.Equal(a.shapeText(), b.shapeText()) }

func (a App) shapeText() []byte {
	a = a.Shape()
	a.Pages = slices.Clone(a.Pages)
	for i := range a.Pages {
		a.Pages[i] = a.Pages[i].withoutIDs()
	}
	text, _ := json.Marshal(a)
	return text
}

// withoutIDs is what a page shows: a file gives new ids to the same page each
// time it is applied.
func (p AppPage) withoutIDs() AppPage {
	p.ID, p.Filters, p.Sections = "", slices.Clone(p.Filters), slices.Clone(p.Sections)
	for i := range p.Filters {
		p.Filters[i].ID = ""
	}
	for i := range p.Sections {
		sec := &p.Sections[i]
		sec.ID, sec.Blocks = "", slices.Clone(sec.Blocks)
		for j := range sec.Blocks {
			sec.Blocks[j].ID = ""
		}
	}
	return p
}

// ChangedFrom says where the app differs from what it was.
func (a App) ChangedFrom(was App) AppChanges {
	same := func(x, y any) bool {
		one, _ := json.Marshal(x)
		other, _ := json.Marshal(y)
		return bytes.Equal(one, other)
	}
	title := func(p AppPage) string {
		if p.Title == "" {
			return "/" + p.Path
		}
		return p.Title
	}
	byID, byPath := map[string]int{}, map[string]int{}
	for i, p := range was.Pages {
		byID[p.ID], byPath[p.Path] = i, i
	}
	var c AppChanges
	kept := make([]bool, len(was.Pages))
	var order []int
	for _, p := range a.Pages {
		i, ok := byID[p.ID]
		if !ok {
			i, ok = byPath[p.Path]
		}
		if !ok || kept[i] {
			c.Added = append(c.Added, title(p))
			continue
		}
		kept[i] = true
		order = append(order, i)
		if !same(p.withoutIDs(), was.Pages[i].withoutIDs()) {
			c.Changed = append(c.Changed, title(p))
		}
	}
	for i, p := range was.Pages {
		if !kept[i] {
			c.Removed = append(c.Removed, title(p))
		}
	}
	c.Order = !slices.IsSorted(order)
	c.Look = !same(a.Theme, was.Theme)
	a, was = a.Shape(), was.Shape()
	a.Pages, a.Theme, was.Pages, was.Theme = nil, AppTheme{}, nil, AppTheme{}
	c.Details = !same(a, was)
	return c
}
