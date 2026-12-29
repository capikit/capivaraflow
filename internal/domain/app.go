package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// An App is a set of pages built from blocks (text, numbers, tables, charts,
// forms, buttons...) bound to the workspace's data tables and workflows. It
// is low-code: no HTML is written, and its pages adapt to phones by
// construction. Who may open it is the author's choice (Access).
type App struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId,omitempty"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	// Icon is a picture (its address) that stands for the app on the home
	// screen of a phone, in the browser's tab and beside the name of a site to
	// read; capivaraflow's own on the first two without one.
	Icon      string    `json:"icon,omitempty"`
	Access    string    `json:"access"` // internal: signed-in members | public: anyone
	Theme     AppTheme  `json:"theme"`
	Pages     []AppPage `json:"pages"`
	CreatedBy string    `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AppTheme is the look shared by every page of an app. Colours are hex
// (#rgb, #rrggbb, #rrggbbaa); an empty field keeps capivaraflow's own value.
type AppTheme struct {
	Accent      string `json:"accent,omitempty"`      // buttons, links, the first chart colour
	Mode        string `json:"mode,omitempty"`        // "" follows the visitor's device | light | dark
	Background  string `json:"background,omitempty"`  // the page
	Surface     string `json:"surface,omitempty"`     // cards
	Text        string `json:"text,omitempty"`        // text on the page
	Font        string `json:"font,omitempty"`        // body: "" | sans | serif | rounded | mono
	HeadingFont string `json:"headingFont,omitempty"` // headings: the same choices
	Radius      *int   `json:"radius,omitempty"`      // corners of cards and buttons, px (0–24)
	// Layout is how visitors go around the pages: "" (a menu at the top, or at
	// the side when they are many) | docs (a site to read: the pages in groups
	// at the side, a search over all of them, the headings of the page, the
	// previous and the next one).
	Layout string `json:"layout,omitempty"`
}

// AppStyle is the styling one section or one block takes on top of the theme.
// Every field is optional; what a field means for a section or a block is in
// AppGuide.
type AppStyle struct {
	Background string   `json:"background,omitempty"` // hex colour
	Color      string   `json:"color,omitempty"`      // text, hex colour
	Image      string   `json:"image,omitempty"`      // background picture (address)
	Overlay    int      `json:"overlay,omitempty"`    // darkens the picture, 0–90 %
	Padding    *int     `json:"padding,omitempty"`    // px: inside a block; above and below a section
	Radius     *int     `json:"radius,omitempty"`     // px
	Border     string   `json:"border,omitempty"`     // hex colour of a 1 px border
	Shadow     string   `json:"shadow,omitempty"`     // "" | sm | md | lg
	Align      string   `json:"align,omitempty"`      // horizontal: "" | left | center | right
	VAlign     string   `json:"valign,omitempty"`     // vertical, inside the block's box or the section's height: "" | top | middle | bottom
	Weight     string   `json:"weight,omitempty"`     // text weight: "" | normal | medium | bold
	MinHeight  *int     `json:"minHeight,omitempty"`  // section: px it is at least tall (0–1200)
	Size       string   `json:"size,omitempty"`       // text size: "" | sm | lg | xl
	Frame      string   `json:"frame,omitempty"`      // block: "" (its usual look) | card | plain
	Width      string   `json:"width,omitempty"`      // section: "" (page width) | narrow | wide | full
	Hide       []string `json:"hide,omitempty"`       // screens it is hidden on: phone, tablet, desktop
}

// AppPage is one page: sections one under the other, each a grid of blocks.
type AppPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"` // "" is the home page
	// Group is the heading the page is under in a menu of many pages, and
	// Summary what it is about in a line: the index of pages, the search and
	// link previews show it.
	Group    string       `json:"group,omitempty"`
	Summary  string       `json:"summary,omitempty"`
	Sections []AppSection `json:"sections"`
	// Source is what the assistant wrote the page from, with marks of that
	// text and of the page, so that a page whose source changed can be written
	// again and one that somebody changed is left alone.
	Source string `json:"source,omitempty"`
	// Filters are controls at the top of the page that narrow what its data
	// blocks show (a period, a choice, a search).
	Filters []AppFilter `json:"filters,omitempty"`
	// Refresh is how often data blocks are read again, in seconds: 0 is the
	// default (60), -1 never.
	Refresh int `json:"refresh,omitempty"`
	// Blocks is accepted when saving, for pages written without sections:
	// they become one section. It is never stored.
	Blocks []AppBlock `json:"blocks,omitempty"`
}

// AppSection is a band of a page with its own background and width, holding
// a grid of blocks twelve columns wide.
type AppSection struct {
	ID     string     `json:"id"`
	Name   string     `json:"name,omitempty"` // for the person editing; visitors never see it
	Style  AppStyle   `json:"style,omitzero"`
	Blocks []AppBlock `json:"blocks"`
}

// AppFilter is a control of a page. It applies to every data block whose
// table has Column, and to nothing else.
type AppFilter struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`              // period | select | search
	Column  string   `json:"column"`            // period: a date column (default created_at)
	Options []string `json:"options,omitempty"` // select: the choices; empty reads them from Table
	Table   string   `json:"table,omitempty"`   // select: where the choices come from
	Default string   `json:"default,omitempty"` // the value a visitor starts with
}

// AppPeriods are the values a period filter takes.
var AppPeriods = []string{"today", "week", "7d", "month", "30d", "90d", "year", "all"}

// AppUnits are the periods a chart groups the dates of its axis by.
var AppUnits = []string{"day", "week", "month", "year"}

// PeriodStart is where a period filter's value begins ("all" has no start).
func PeriodStart(v string, now time.Time) (time.Time, bool) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch v {
	case "today":
		return day, true
	case "week": // Monday, as in the steps and the formulas
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)), true
	case "month":
		return day.AddDate(0, 0, 1-day.Day()), true
	case "7d":
		return day.AddDate(0, 0, -6), true
	case "30d":
		return day.AddDate(0, 0, -29), true
	case "90d":
		return day.AddDate(0, 0, -89), true
	case "year":
		return time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()), true
	}
	return time.Time{}, false
}

// AppColumn is a column a table block shows and the title it gets there
// (empty: its name in plain words).
type AppColumn struct {
	Column string `json:"column"`
	Label  string `json:"label,omitempty"`
}

// ShownColumns are the columns a table block was told to show, in their
// order: "a, b", or a list whose items are a name or {column, label}. None
// means every column of the table.
func (b AppBlock) ShownColumns() []AppColumn {
	var out []AppColumn
	add := func(column, label string) {
		if column = strings.TrimSpace(column); column != "" {
			out = append(out, AppColumn{column, strings.TrimSpace(label)})
		}
	}
	switch v := b.Props["columns"].(type) {
	case string:
		for name := range strings.SplitSeq(v, ",") {
			add(name, "")
		}
	case []any:
		for _, x := range v {
			switch x := x.(type) {
			case string:
				add(x, "")
			case map[string]any:
				column, _ := x["column"].(string)
				label, _ := x["label"].(string)
				add(column, label)
			}
		}
	}
	return out
}

// AppBlock is a piece of a section placed on its grid (X 0–11, W 1–12, rows
// of 40 px). Props depend on the type; see AppBlockTypes.
type AppBlock struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	X     int            `json:"x"`
	Y     int            `json:"y"`
	W     int            `json:"w"`
	H     int            `json:"h"`
	Props map[string]any `json:"props"`
	Style AppStyle       `json:"style,omitzero"`
}

// Access levels.
const (
	AppInternal = "internal"
	AppPublic   = "public"
	// AppRestricted: members, and whoever holds one of the app's personal
	// links (AppLink).
	AppRestricted = "restricted"
)

// AppLayoutDocs is the layout of a site to read (AppTheme.Layout).
const AppLayoutDocs = "docs"

// AppBlockTypes are the blocks a page can hold.
var AppBlockTypes = []string{"heading", "text", "pages", "stat", "gauge", "table", "chart", "list", "form", "button", "card", "image", "video", "divider", "spacer"}

// AppBlockProps are the settings each block reads (AppGuide explains them).
// Any other is kept and shown to nobody.
var AppBlockProps = map[string][]string{
	"heading": {"text", "subtitle"},
	"text":    {"text"},
	"pages":   {"groups"},
	"stat":    {"label", "table", "op", "column", "prefix", "suffix", "decimals", "spark", "thresholds", "where"},
	"gauge":   {"label", "table", "op", "column", "min", "max", "prefix", "suffix", "decimals", "thresholds", "where"},
	"table":   {"title", "table", "columns", "sort", "desc", "limit", "where", "edit", "add", "remove"},
	"chart":   {"title", "table", "kind", "x", "by", "y", "op", "series", "stacked", "limit", "where"},
	"list":    {"title", "table", "titleColumn", "subtitle", "meta", "sort", "desc", "limit", "where"},
	"form":    {"title", "fields", "table", "workflow", "submit", "success"},
	"button":  {"label", "link", "workflow", "variant", "big", "confirm", "success"},
	"card":    {"eyebrow", "title", "text", "image", "link", "linkLabel"},
	"image":   {"url", "alt", "fit"},
	"video":   {"title", "volume", "file", "table", "column", "titleColumn", "where", "list", "download"},
	"divider": {},
	"spacer":  {},
}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Colours and addresses end up in the page's styles, so only shapes that
// cannot carry anything else are accepted.
var (
	hexRE   = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	imageRE = regexp.MustCompile(`^(?:https?://|/)[^\s"'()<>\\]+$`)
)

func oneOf(field, v string, allowed ...string) error {
	if v == "" {
		return nil
	}
	for _, a := range allowed {
		if v == a {
			return nil
		}
	}
	return Invalid(field, fmt.Sprintf("%q is not one of %s", v, strings.Join(allowed, ", ")))
}

func hexColour(field, v string) error {
	if v != "" && !hexRE.MatchString(v) {
		return Invalid(field, fmt.Sprintf("%q is not a colour: use hex, like #0a84c6", v))
	}
	return nil
}

func pxRange(field string, v *int, max int) error {
	if v != nil && (*v < 0 || *v > max) {
		return Invalid(field, fmt.Sprintf("use 0 to %d px", max))
	}
	return nil
}

func (t *AppTheme) normalize() error {
	for _, c := range []*string{&t.Accent, &t.Background, &t.Surface, &t.Text} {
		*c = strings.TrimSpace(*c)
		if err := hexColour("theme", *c); err != nil {
			return err
		}
	}
	if err := oneOf("theme", t.Mode, "light", "dark"); err != nil {
		return err
	}
	if err := oneOf("theme", t.Layout, AppLayoutDocs); err != nil {
		return err
	}
	for _, f := range []string{t.Font, t.HeadingFont} {
		if err := oneOf("theme", f, "sans", "serif", "rounded", "mono"); err != nil {
			return err
		}
	}
	return pxRange("theme", t.Radius, 24)
}

func (st *AppStyle) normalize() error {
	for _, c := range []*string{&st.Background, &st.Color, &st.Border} {
		*c = strings.TrimSpace(*c)
		if err := hexColour("style", *c); err != nil {
			return err
		}
	}
	st.Image = strings.TrimSpace(st.Image)
	if st.Image != "" && (len(st.Image) > 2000 || !imageRE.MatchString(st.Image)) {
		return Invalid("style", "the background picture is an address starting with https:// or /")
	}
	if st.Overlay < 0 || st.Overlay > 90 {
		return Invalid("style", "overlay goes from 0 to 90")
	}
	if err := pxRange("style", st.Padding, 160); err != nil {
		return err
	}
	if err := pxRange("style", st.Radius, 48); err != nil {
		return err
	}
	if err := pxRange("style", st.MinHeight, 1200); err != nil {
		return err
	}
	for _, e := range []error{
		oneOf("style", st.Shadow, "sm", "md", "lg"), oneOf("style", st.Align, "left", "center", "right"),
		oneOf("style", st.Size, "sm", "lg", "xl"), oneOf("style", st.Frame, "card", "plain"),
		oneOf("style", st.Width, "narrow", "wide", "full"),
		oneOf("style", st.VAlign, "top", "middle", "bottom"), oneOf("style", st.Weight, "normal", "medium", "bold"),
	} {
		if e != nil {
			return e
		}
	}
	for _, h := range st.Hide {
		if err := oneOf("style", h, "phone", "tablet", "desktop"); err != nil {
			return err
		}
	}
	return nil
}

// Normalize checks an app and fills defaults.
func (a *App) Normalize() error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return Invalid("name", "give the app a name")
	}
	a.Slug = strings.TrimSpace(strings.ToLower(a.Slug))
	if a.Slug == "" {
		a.Slug = SlugOf(a.Name)
	}
	if !slugRE.MatchString(a.Slug) {
		return Invalid("slug", "use lowercase letters, digits and dashes (like sales-dashboard)")
	}
	switch a.Access {
	case "":
		a.Access = AppInternal
	case AppInternal, AppPublic, AppRestricted:
	default:
		return Invalid("access", "access is internal, restricted or public")
	}
	a.Icon = strings.TrimSpace(a.Icon)
	if a.Icon != "" && (len(a.Icon) > 2000 || !imageRE.MatchString(a.Icon)) {
		return Invalid("icon", "the icon is the address of a picture, starting with https:// or /")
	}
	if err := a.Theme.normalize(); err != nil {
		return err
	}
	if len(a.Pages) == 0 {
		a.Pages = []AppPage{{ID: NewID(), Title: a.Name}}
	}
	known := map[string]bool{}
	for _, t := range AppBlockTypes {
		known[t] = true
	}
	paths := map[string]bool{}
	for i := range a.Pages {
		p := &a.Pages[i]
		if p.ID == "" {
			p.ID = NewID()
		}
		p.Path = strings.Trim(strings.ToLower(strings.TrimSpace(p.Path)), "/")
		if p.Path != "" && !slugRE.MatchString(p.Path) {
			return Invalid("pages", fmt.Sprintf("page %q: the path uses lowercase letters, digits and dashes", p.Title))
		}
		if p.Path == "edit" {
			return Invalid("pages", "the page path edit is reserved")
		}
		if paths[p.Path] {
			return Invalid("pages", fmt.Sprintf("two pages have the path %q", "/"+p.Path))
		}
		paths[p.Path] = true
		p.Group, p.Summary = strings.TrimSpace(p.Group), strings.Join(strings.Fields(p.Summary), " ")
		if p.Source = strings.TrimSpace(p.Source); len(p.Source) > 400 {
			return Invalid("pages", fmt.Sprintf("page %q: source has at most 400 characters", p.Title))
		}
		if len([]rune(p.Group)) > 60 || len([]rune(p.Summary)) > 300 {
			return Invalid("pages", fmt.Sprintf("page %q: a group has at most 60 characters and a summary 300", p.Title))
		}
		// A page written without sections is one section.
		if len(p.Blocks) > 0 {
			p.Sections = append(p.Sections, AppSection{Blocks: p.Blocks})
		}
		p.Blocks = nil
		if len(p.Sections) == 0 {
			p.Sections = []AppSection{{}}
		}
		switch p.Refresh {
		case -1, 0, 10, 30, 60, 300, 900:
		default:
			return Invalid("pages", fmt.Sprintf("page %q: refresh is 10, 30, 60, 300 or 900 seconds, 0 for the default or -1 for never", p.Title))
		}
		fids := map[string]bool{}
		for j := range p.Filters {
			f := &p.Filters[j]
			f.Label, f.Column, f.Table = strings.TrimSpace(f.Label), strings.TrimSpace(f.Column), strings.TrimSpace(f.Table)
			switch f.Kind {
			case "period":
				if f.Column == "" {
					f.Column = "created_at"
				}
				if f.Default == "" {
					f.Default = "30d"
				}
				if err := oneOf("pages", f.Default, AppPeriods...); err != nil {
					return err
				}
			case "select", "search":
				if f.Column == "" {
					return Invalid("pages", fmt.Sprintf("page %q: the filter %q needs a column", p.Title, f.Label))
				}
			default:
				return Invalid("pages", fmt.Sprintf("page %q: a filter is period, select or search", p.Title))
			}
			for f.ID == "" || fids[f.ID] {
				id := NewID()
				f.ID = "f" + id[len(id)-6:]
			}
			fids[f.ID] = true
			if len(f.Options) > 200 {
				return Invalid("pages", "a filter takes at most 200 choices")
			}
		}
		if len(p.Filters) > 8 {
			return Invalid("pages", "a page takes at most 8 filters")
		}
		ids := map[string]bool{}
		sids := map[string]bool{}
		for k := range p.Sections {
			sec := &p.Sections[k]
			for sec.ID == "" || sids[sec.ID] {
				id := NewID()
				sec.ID = "s" + id[len(id)-7:]
			}
			sids[sec.ID] = true
			sec.Name = strings.TrimSpace(sec.Name)
			if err := sec.Style.normalize(); err != nil {
				return err
			}
			if sec.Blocks == nil {
				sec.Blocks = []AppBlock{}
			}
			for j := range sec.Blocks {
				b := &sec.Blocks[j]
				if !known[b.Type] {
					return Invalid("pages", fmt.Sprintf("unknown block type %q (use %s)", b.Type, strings.Join(AppBlockTypes, ", ")))
				}
				for b.ID == "" || ids[b.ID] {
					id := NewID() // the start is a timestamp; the end is random
					b.ID = id[len(id)-8:]
				}
				ids[b.ID] = true
				if b.W < 1 {
					b.W = 12
				}
				if b.W > 12 {
					b.W = 12
				}
				if b.X < 0 {
					b.X = 0
				}
				if b.X+b.W > 12 {
					b.X = 12 - b.W
				}
				if b.Y < 0 {
					b.Y = 0
				}
				if b.H < 1 {
					b.H = 2
				}
				if b.Props == nil {
					b.Props = map[string]any{}
				}
				if err := b.Style.normalize(); err != nil {
					return err
				}
				if err := safeLinks(b.Props); err != nil {
					return err
				}
				if err := chartBy(*b); err != nil {
					return err
				}
				a.ownLinks(b.Props)
			}
		}
	}
	return nil
}

// chartBy checks the period a chart groups its dates by.
func chartBy(b AppBlock) error {
	by, given := b.Props["by"]
	if b.Type != "chart" || !given || by == nil || by == "" {
		return nil
	}
	if unit, _ := by.(string); slices.Contains(AppUnits, unit) {
		return nil
	}
	return Invalid("pages", fmt.Sprintf("a chart groups its dates by %s, not by %v; without by, what suits the dates is chosen", strings.Join(AppUnits, ", "), by))
}

// ownLinks writes the links of a block to a page of its own app as the app
// reads them wherever it is served: "/apps/<this app>/setup" would lead
// nowhere at an address of its own, "/setup" works everywhere.
func (a *App) ownLinks(props map[string]any) {
	for _, own := range []string{a.Slug, a.ID} {
		if own == "" {
			continue
		}
		prefix := "/apps/" + own
		for k, v := range props {
			s, ok := v.(string)
			switch {
			case !ok || !strings.Contains(s, prefix):
			case slices.Contains(linkProps, k):
				if rest, is := strings.CutPrefix(s, prefix); is && rest != "/edit" && (rest == "" || rest[0] == '/' || rest[0] == '#') {
					props[k] = "/" + strings.TrimPrefix(rest, "/")
				}
			default:
				props[k] = regexp.MustCompile(`\]\(`+regexp.QuoteMeta(prefix)+`(?:/([^)\s]*)|(#[^)\s]*))?\)`).ReplaceAllStringFunc(s, func(m string) string {
					rest := strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(m, "]("+prefix), ")"), "/")
					if rest == "edit" {
						return m
					}
					return "](/" + rest + ")"
				})
			}
		}
	}
}

// linkRE is what a block may link to or load: a web address, a path or an
// anchor on this server, or a mail or phone link. Anything else (above all
// javascript: and data:) would run as script in the visitor's session.
var linkRE = regexp.MustCompile(`^(?:https?://|/|#|mailto:|tel:)[^\s"'<>\\]*$`)

// linkProps are the block properties that hold an address.
var linkProps = []string{"link", "url", "image"}

func safeLinks(props map[string]any) error {
	for _, k := range linkProps {
		v, ok := props[k].(string)
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		props[k] = v
		if v != "" && (len(v) > 2000 || !linkRE.MatchString(v)) {
			return Invalid(k, "an address starts with https://, / or #, or is a mailto: or tel: link")
		}
	}
	return nil
}

// Block finds a block by id on any page, with the page it is on.
func (a *App) Block(id string) (AppBlock, AppPage, bool) {
	for _, p := range a.Pages {
		for _, sec := range p.Sections {
			for _, b := range sec.Blocks {
				if b.ID == id {
					return b, p, true
				}
			}
		}
	}
	return AppBlock{}, AppPage{}, false
}

// AllBlocks lists a page's blocks, section after section.
func (p AppPage) AllBlocks() []AppBlock {
	var out []AppBlock
	for _, sec := range p.Sections {
		out = append(out, sec.Blocks...)
	}
	return out
}

// PlainName is the name of a table or a column as a title people read:
// "due_date" is "Due date".
func PlainName(name string) string {
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), " ")
	first, size := utf8.DecodeRuneInString(name)
	if size == 0 {
		return ""
	}
	return string(unicode.ToUpper(first)) + name[size:]
}

// SlugOf turns a name into a slug ("Painel de Vendas" → "painel-de-vendas").
func SlugOf(name string) string {
	repl := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c", "ñ", "n")
	s := repl.Replace(strings.ToLower(name))
	var b strings.Builder
	dash := true
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-")
	}
	if out == "" {
		out = "app"
	}
	return out
}

// AppGuide explains apps to a model (the assistant, MCP): the rules it keeps
// to, then the format.
const AppGuide = AppRules + AppFormat

// AppRules are for a model that writes an app on somebody's behalf.
const AppRules = `Never write HTML in a Code step and never serve pages from a container when an app can show it. Make an app "public" only when the user asked for it. list_media has the addresses of the pictures already uploaded.
`

// AppFormat explains apps and their blocks to whoever writes one: a person
// by hand (`capi explain app`) or a model.
const AppFormat = `Apps are screens built from blocks. What they show is kept in tables, which steps (table.*) or the app's own forms fill.
An app: {name, slug (lowercase-with-dashes: its name in files and domains, unique in the workspace; the app opens at /apps/<id>, and a domain gives it a public address), access ("internal": signed-in members, the default; "restricted": members and the people with a personal link, made in the app's settings (Who can open it), for an app only some people outside the workspace may see; "public": anyone), description, icon (optional: the address of a square picture that stands for the app on a phone's home screen, in the browser's tab and, with layout docs, beside its name), pages: [{title, path ("" for the home page), blocks: [...]}]}.
A page: {title, path, group, summary, sections: [{name, style, blocks}], filters, refresh}. group is the heading the page is listed under when the menu is long, summary one line about what the page is for (shown in the index of pages, in the search and when the address is shared): give both to every page of a site of many pages. Sections are bands one under the other, each with its own background and width and its own grid of blocks; "blocks" straight on the page is accepted and becomes one section. Use sections to build real pages: an opening band with a dark background and a large centred heading, a band of numbers, a band of charts.
theme (whole app): {accent, background, surface (cards), text: hex colours; mode: light|dark ("" follows the visitor); font and headingFont: sans|serif|rounded|mono; radius: 0–24; layout: "" (the menu is a line at the top, or at the side when the pages are more than six) or docs (a site to read, such as documentation or a manual: the menu at the side with the pages under their groups, a search over everything the pages say, the headings of the open page, the previous and the next page, a switch between light and dark)}.
style (on a section or a block, all optional): {background, color, border: hex; image (https://… or /path) with overlay 0–90 (darkens it); padding (px: above and below a section, inside a block); radius; shadow: sm|md|lg; align: left|center|right (horizontal); valign: top|middle|bottom (vertical: where the content sits inside the block's box, or inside a section with minHeight); weight: normal|medium|bold (text); hide: [phone|tablet|desktop]}, plus on sections width: narrow|wide|full and minHeight (px, up to 1200), and on blocks size: sm|lg|xl (text) and frame: card|plain. To centre a title both ways: style {align: center, valign: middle}.
filters (controls at the top of a page; each narrows every data block whose table has the column): [{label, kind: period (column defaults to created_at; default: today|week|7d|month|30d|90d|year|all; week and month are the ones that run now, from Monday and from the 1st), select (column; options: [..] or table to take the values from), search (column)}]. refresh: seconds between data reads (10, 30, 60, 300, 900; -1 never; 0 = every minute).
Each block sits on a 12-column grid: x 0–11, w 1–12, y and h in rows of 40 px; place blocks so they do not overlap (on phones they stack in reading order). A text, a heading or a card without a picture grows taller than its h when its content needs more room (what is below moves down), so a long text is never cut, and a box taller than its words is a hole in the page: give a text h 1 and let it grow. Blocks and their props:
- heading {text, subtitle}
- text {text} (Markdown: ## headings, **bold**, *italic*, [link](https://…), lists, numbered steps, tables, ![what it shows](/picture.webp) pictures, > quotes, notes set apart (a quote whose first line is [!NOTE], [!TIP] or [!WARNING]) and fenced code blocks, coloured when they name their language, with a copy button; good for long content such as a guide or documentation: several pages for a large site). Links inside the app: [Title](/path) to a page, [Title](#the-heading) to a heading of the same page, [Title](/path#the-heading)
- pages {groups} the index of the app's own pages, by group, each a link with its summary; it follows the pages, so never write that list by hand. groups (optional) says which ones, in which order and with what words: [{name, text}]; without it, all of them
- stat {label, table, op: count|sum|avg|min|max|latest, column (not for count), prefix, suffix, decimals, spark (true: a small line with the latest values of column), thresholds: [{from, color: good|warn|bad|accent}] (the number takes the colour of the highest "from" it reached), where}
- gauge {label, table, op, column, min, max, prefix, suffix, decimals, thresholds, where} a half circle filled from min to max
- chart {title, table, kind: line|area|bar|pie, x (column for the horizontal axis or the slices), y (value column), op: ""|count|sum|avg|min|max (combine rows grouped by x; "" draws one point per row; rows with an empty x show as "—" on a text axis and are left out on a date or number axis), by: day|week|month|year (when x is a date and rows are combined: one point per day, week (from Monday), month or year, those without rows included; leave it out and what suits the dates is chosen: days up to two months, months up to five years, then years), series (a column: one line or bar colour per value, up to 8; needs op), stacked (bar and area), limit, where}
- table {title, table, columns ("a, b, c", or a list whose items may be {column, label} to give a title; empty = all; without a title a column shows its name in plain words, due_date as "Due date"), sort, desc, limit, where, edit (true: workspace members change a value by clicking its cell; a true/false column is a switch there, the way to mark a row as done: have the step that adds the row store false in it, such as done: false), add (true: they add rows), remove (true: they delete rows); signed-out visitors of a public app always get it read-only}
- list {title, table, titleColumn, subtitle, meta, sort, desc, limit, where}
- form {title, fields: [{label, column (lower_snake_case), type: text|long|email|number|date|boolean|select, options: ["…", "…"] (the answers of a select: use one whenever the answers are known), required}], table (each answer becomes a row; table and columns are created when missing), workflow (a published workflow, by name, that starts with trigger.called; it receives the answers as the item; a "message" field in its output is shown), submit, success}
- button {label, link (an address: the button is then a link) or workflow (by name; published, starts with trigger.called), variant: default|outline|secondary|ghost, big, confirm, success}
- card {eyebrow, title, text (Markdown), image, link, linkLabel}
- spacer {} empty room
- image {url (https://… or the address of an uploaded picture), alt, fit: cover|contain}
- video {title, volume, file} plays a file a job wrote to a named volume (an MP4 or WebM); file is its path inside the volume. Or {title, volume, table, column, titleColumn, where, list} plays the newest row's file: column holds that path (as the job wrote it, e.g. "/out/x.mp4" when the volume is mounted at /out also works); list (1–50, 0 = off) also shows the newest N rows (titleColumn as their names) so visitors pick which one plays (only rows that match where). download (true) adds a Download button.
- divider {}
where is a list of {column, op: eq|ne|gt|gte|lt|lte|contains|notEmpty, value}.
A site to read (documentation, a manual, a handbook): theme {layout: docs}, every page with its group and summary, and a home page with a heading (the name of the site, and as subtitle what it is about) and a pages block.
A page to read (documentation, an article): one section with style {width: narrow} and blocks one under the other, all x0 w12: a heading with the page's title, then a text block per part with its own ## headings. Heights do not matter there: write h 1.
Sizes that read well: heading w12 h1 at the top of a page and h2 further down (its words sit at the bottom of its box); stat w3–4 h3 (h4 with spark); gauge w3–4 h5; card w4 h3, or h5–6 with a picture; chart w6–8 h7; table w12 h8; list w4–6 h8; form w5–6 h8; button w3 h2; video w4–6 h10 (a vertical video) or w8 h8.`
