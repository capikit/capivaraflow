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
var AppBlockTypes = []string{"heading", "text", "stat", "table", "chart", "list", "form", "button", "image", "divider"}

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
			if b.ID == "" || ids[b.ID] {
				b.ID = NewID()[:8]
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
