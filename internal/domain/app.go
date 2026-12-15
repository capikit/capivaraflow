package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// An App is a set of pages built from blocks (text, numbers, tables, charts,
// forms, buttons...) bound to the workspace's data tables and workflows. It
// is low-code: no HTML is written, and its pages adapt to phones by
// construction. Who may open it is the author's choice (Access).
type App struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	ProjectID   string    `json:"projectId,omitempty"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description,omitempty"`
	Access      string    `json:"access"` // internal: signed-in members | public: anyone
	Theme       AppTheme  `json:"theme"`
	Pages       []AppPage `json:"pages"`
	CreatedBy   string    `json:"createdBy,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// AppTheme is the little styling an app takes.
type AppTheme struct {
	Accent string `json:"accent,omitempty"` // a CSS colour; empty: the data layer's
	Dark   bool   `json:"dark,omitempty"`
}

// AppPage is one page: a grid of blocks, twelve columns wide.
type AppPage struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Path   string     `json:"path"` // "" is the home page
	Blocks []AppBlock `json:"blocks"`
}

// AppBlock is a piece of a page placed on the grid (X 0–11, W 1–12, rows of
// 40 px). Props depend on the type; see AppBlockTypes.
type AppBlock struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	X     int            `json:"x"`
	Y     int            `json:"y"`
	W     int            `json:"w"`
	H     int            `json:"h"`
	Props map[string]any `json:"props"`
}

// Access levels.
const (
	AppInternal = "internal"
	AppPublic   = "public"
)

// AppBlockTypes are the blocks a page can hold.
var AppBlockTypes = []string{"heading", "text", "stat", "table", "chart", "list", "form", "button", "image", "video", "divider"}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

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
	case AppInternal, AppPublic:
	default:
		return Invalid("access", "access is internal or public")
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
		if p.Blocks == nil {
			p.Blocks = []AppBlock{}
		}
		ids := map[string]bool{}
		for j := range p.Blocks {
			b := &p.Blocks[j]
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
		}
	}
	return nil
}

// Block finds a block by id on any page.
func (a *App) Block(id string) (AppBlock, bool) {
	for _, p := range a.Pages {
		for _, b := range p.Blocks {
			if b.ID == id {
				return b, true
			}
		}
	}
	return AppBlock{}, false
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

// AppGuide explains apps and their blocks to a model or a person writing
// one by hand (assistant, MCP, `llmflow ctl explain app`).
const AppGuide = `Apps are screens built from blocks; never write HTML in a Code step and never serve pages from a container for this: keep data in tables (table.* steps) and show it with an app.
An app: {name, slug (lowercase-with-dashes: its name in files and routes, unique in the workspace; the app opens at /apps/<id>, and a route gives it a public address), access ("internal": signed-in members, the default; "public": anyone — only when the user asked for it), description, pages: [{title, path ("" for the home page), blocks: [...]}]}.
Each block sits on a 12-column grid: x 0–11, w 1–12, y and h in rows of 40 px; place blocks so they do not overlap (on phones they stack in reading order). Blocks and their props:
- heading {text, subtitle}
- text {text} (simple Markdown: **bold**, *italic*, [link](https://…), lists)
- stat {label, table, op: count|sum|avg|min|max|latest, column (not for count), prefix, suffix, decimals, where}
- chart {title, table, kind: line|area|bar|pie, x (column for the horizontal axis or the slices), y (value column), op: ""|count|sum|avg|min|max (combine rows grouped by x; "" draws one point per row), limit, where}
- table {title, table, columns ("a, b, c"; empty = all), sort, desc, limit, where}
- list {title, table, titleColumn, subtitle, meta, sort, desc, limit, where}
- form {title, fields: [{label, column (lower_snake_case), type: text|long|email|number|date|boolean, required}], table (each answer becomes a row; table and columns are created when missing), workflow (id of a published workflow that starts with trigger.called; it receives the answers as the item; a "message" field in its output is shown), submit, success}
- button {label, workflow (published, starts with trigger.called), confirm, success}
- image {url, alt, fit: cover|contain}
- video {title, volume, file} plays a file a job wrote to a named volume (an MP4 or WebM); file is its path inside the volume. Or {title, volume, table, column, titleColumn, where} plays the newest row's file: column holds that path (as the job wrote it, e.g. "/out/x.mp4" when the volume is mounted at /out also works).
- divider {}
where is a list of {column, op: eq|ne|gt|gte|lt|lte|contains|notEmpty, value}.
Sizes that read well: heading w12 h2; stat w3–4 h3; chart w6–8 h7; table w12 h8; list w4–6 h8; form w5–6 h8; button w3 h2; video w4–6 h10 (a vertical video) or w8 h8.`
