package api

import (
	"net/http"
	"slices"

	"capivaraflow/internal/domain"
)

// What the people who open an app get of it. Whoever may edit the app gets it
// as it was saved. For everybody else the page is drawn from what it shows:
// where a block's rows come from, which of them it shows and which workflow
// answers a button stay on the server, which uses them when the page asks.

// opener is who opened an app: a member of its workspace, with their role
// there, or a visitor, who has none (signed in to something else or not).
type opener struct {
	domain.User
	role domain.Role
}

func (o opener) member() bool { return o.role.Can(domain.ActView) }
func (o opener) edits() bool  { return o.role.Can(domain.ActEdit) }

// everyScreen are the screens a section or a block can be hidden on.
var everyScreen = []string{"phone", "tablet", "desktop"}

// putAway tells what its author hid on every screen: it is there for them
// alone.
func putAway(st domain.AppStyle) bool {
	for _, screen := range everyScreen {
		if !slices.Contains(st.Hide, screen) {
			return false
		}
	}
	return true
}

// forVisitors is the app without what its author put away.
func forVisitors(a domain.App) domain.App {
	pages := make([]domain.AppPage, 0, len(a.Pages))
	for _, p := range a.Pages {
		sections := make([]domain.AppSection, 0, len(p.Sections))
		for _, sec := range p.Sections {
			blocks := make([]domain.AppBlock, 0, len(sec.Blocks))
			for _, b := range sec.Blocks {
				if !putAway(b.Style) {
					blocks = append(blocks, b)
				}
			}
			if sec.Blocks = blocks; len(blocks) > 0 && !putAway(sec.Style) {
				sections = append(sections, sec)
			}
		}
		p.Sections = sections
		pages = append(pages, p)
	}
	a.Pages = pages
	return a
}

// drawnFrom are the settings of each block its picture is made of. A new
// setting stays on the server until it is named here.
var drawnFrom = map[string][]string{
	"heading": {"text", "subtitle"},
	"text":    {"text"},
	"pages":   {"groups"},
	"stat":    {"label", "prefix", "suffix", "decimals", "thresholds"},
	"gauge":   {"label", "min", "max", "prefix", "suffix", "decimals", "thresholds"},
	"table":   {"title"},
	"chart":   {"title", "kind", "stacked"},
	"list":    {"title", "titleColumn", "subtitle", "meta"},
	"form":    {"title", "submit"}, // and its fields
	"button":  {"label", "link", "variant", "big", "confirm"},
	"card":    {"eyebrow", "title", "text", "image", "link", "linkLabel"},
	"image":   {"url", "alt", "fit"},
	"video":   {"title"},
	"divider": {},
	"spacer":  {},
}

type (
	visitorPage struct {
		ID       string           `json:"id"`
		Title    string           `json:"title"`
		Path     string           `json:"path"`
		Group    string           `json:"group,omitempty"`
		Summary  string           `json:"summary,omitempty"`
		Sections []visitorSection `json:"sections"`
		Filters  []visitorFilter  `json:"filters,omitempty"`
		Refresh  int              `json:"refresh,omitempty"`
	}
	visitorSection struct {
		ID     string          `json:"id"`
		Style  domain.AppStyle `json:"style,omitzero"`
		Blocks []visitorBlock  `json:"blocks"`
	}
	visitorBlock struct {
		ID    string          `json:"id"`
		Type  string          `json:"type"`
		X     int             `json:"x"`
		Y     int             `json:"y"`
		W     int             `json:"w"`
		H     int             `json:"h"`
		Props map[string]any  `json:"props"`
		Style domain.AppStyle `json:"style,omitzero"`
		// Ready: its author told it all it needs. The editor says what is
		// missing; a visitor reads that this part is still being made.
		Ready bool `json:"ready"`
	}
	visitorFilter struct {
		ID      string   `json:"id"`
		Label   string   `json:"label"`
		Kind    string   `json:"kind"`
		Options []string `json:"options,omitempty"`
		Default string   `json:"default,omitempty"`
	}
)

// visitorPages are the pages of an app (see forVisitors) as they are sent.
func visitorPages(a domain.App) []visitorPage {
	pages := make([]visitorPage, 0, len(a.Pages))
	for _, p := range a.Pages {
		out := visitorPage{ID: p.ID, Title: p.Title, Path: p.Path, Group: p.Group, Summary: p.Summary, Refresh: p.Refresh, Sections: []visitorSection{}}
		for _, f := range p.Filters {
			label := f.Label
			if label == "" && f.Kind != "period" { // the page calls that one Period
				label = domain.PlainName(f.Column)
			}
			out.Filters = append(out.Filters, visitorFilter{ID: f.ID, Label: label, Kind: f.Kind, Options: f.Options, Default: f.Default})
		}
		for _, sec := range p.Sections {
			s := visitorSection{ID: sec.ID, Style: sec.Style, Blocks: []visitorBlock{}}
			for _, b := range sec.Blocks {
				s.Blocks = append(s.Blocks, visitorBlock{ID: b.ID, Type: b.Type, X: b.X, Y: b.Y, W: b.W, H: b.H,
					Props: visitorProps(b), Style: b.Style, Ready: finished(b)})
			}
			out.Sections = append(out.Sections, s)
		}
		pages = append(pages, out)
	}
	return pages
}

func visitorProps(b domain.AppBlock) map[string]any {
	out := map[string]any{}
	for _, k := range drawnFrom[b.Type] {
		if v, ok := b.Props[k]; ok {
			out[k] = v
		}
	}
	switch b.Type {
	case "stat", "gauge":
		// A number without a title is called after its table.
		if propStr(out, "label") == "" {
			out["label"] = domain.PlainName(propStr(b.Props, "table"))
		}
	case "chart":
		// So is a line, after its column.
		if propStr(out, "title") == "" {
			out["y"] = domain.PlainName(propStr(b.Props, "y"))
		}
	case "form":
		fields := []map[string]any{}
		for _, f := range formFields(b.Props) {
			fields = append(fields, map[string]any{"column": f.Column, "label": f.Label, "type": f.Type, "required": f.Required, "options": f.Options})
		}
		out["fields"] = fields
	}
	return out
}

// finished tells whether a block has all it needs to show something, or to
// do what it is there for. needs.ts says the same to who edits it, in words.
func finished(b domain.AppBlock) bool {
	has := func(k string) bool { return propStr(b.Props, k) != "" }
	op := propStr(b.Props, "op")
	combines := slices.Contains([]string{"sum", "avg", "min", "max"}, op)
	switch b.Type {
	case "stat", "gauge":
		return has("table") && (has("column") || (!combines && op != "latest"))
	case "chart":
		return has("table") && has("x") && (has("y") || op == "count" || ((has("by") || has("series") && propStr(b.Props, "kind") != "pie") && !combines))
	case "table":
		return has("table")
	case "list":
		return has("table") && (has("titleColumn") || has("subtitle") || has("meta"))
	case "form":
		return has("table") || has("workflow")
	case "button":
		return has("link") || has("workflow")
	case "image":
		return has("url")
	case "video":
		return has("volume") && (has("file") || (has("table") && has("column")))
	}
	return true
}

// blockFailed answers when what a block shows could not be read. A member
// reads why; a visitor only that it could not, since the reason names tables
// and columns of the workspace (the log keeps it).
func (s *Server) blockFailed(w http.ResponseWriter, r *http.Request, a domain.App, who opener, err error) {
	if who.member() {
		s.tableFail(w, r, err)
		return
	}
	s.Log.Warn("a block of an app could not be shown to a visitor", "app", a.ID, "error", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "this could not be shown now; try again later")
}
