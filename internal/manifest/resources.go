package manifest

import (
	"bytes"
	"fmt"

	"go.yaml.in/yaml/v3"

	"llmflow/internal/domain"
)

// Besides workflows, a file can describe an app or a table. The top-level
// key says which:
//
//	app: Quotes
//	slug: quotes
//	access: internal          # or public
//	pages:
//	  - title: Quotes
//	    blocks:
//	      - type: stat
//	        x: 0
//	        y: 0
//	        w: 4
//	        h: 3
//	        with: { label: Dollar, table: quotes, op: latest, column: price }
//
//	table: quotes
//	columns:
//	  - { name: coin, type: text }
//	  - { name: price, type: number }

// Kind tells what a file describes: "workflow", "app", "table",
// "application", "route", "job" or "image". Image comes last: application
// and job files have an image: key too.
func Kind(data []byte) (string, error) {
	var top map[string]any
	if err := yaml.Unmarshal(data, &top); err != nil {
		return "", fmt.Errorf("not valid YAML: %w", err)
	}
	for _, k := range []string{"workflow", "app", "table", "application", "route", "job", "image"} {
		if _, ok := top[k]; ok {
			return k, nil
		}
	}
	return "", fmt.Errorf("the file must start with workflow:, app:, table:, application:, route:, job: or image:")
}

// App is an app file.
type App struct {
	App         string    `yaml:"app"`
	Slug        string    `yaml:"slug,omitempty"`
	Access      string    `yaml:"access,omitempty"`
	Description string    `yaml:"description,omitempty"`
	Accent      string    `yaml:"accent,omitempty"`
	Pages       []AppPage `yaml:"pages"`
}

// AppPage is a page of an app file.
type AppPage struct {
	Title  string     `yaml:"title"`
	Path   string     `yaml:"path,omitempty"`
	Blocks []AppBlock `yaml:"blocks"`
}

// AppBlock is a block of an app file; With holds its settings.
type AppBlock struct {
	Type string         `yaml:"type"`
	X    int            `yaml:"x"`
	Y    int            `yaml:"y"`
	W    int            `yaml:"w"`
	H    int            `yaml:"h"`
	With map[string]any `yaml:"with,omitempty"`
}

// ParseApp reads an app file.
func ParseApp(data []byte) (domain.App, error) {
	var f App
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return domain.App{}, fmt.Errorf("app file: %w", err)
	}
	a := domain.App{Name: f.App, Slug: f.Slug, Access: f.Access, Description: f.Description, Theme: domain.AppTheme{Accent: f.Accent}}
	for _, p := range f.Pages {
		page := domain.AppPage{Title: p.Title, Path: p.Path, Blocks: []domain.AppBlock{}}
		for i, b := range p.Blocks {
			page.Blocks = append(page.Blocks, domain.AppBlock{ID: fmt.Sprintf("b%d", i+1), Type: b.Type, X: b.X, Y: b.Y, W: b.W, H: b.H, Props: jsonSafe(b.With)})
		}
		a.Pages = append(a.Pages, page)
	}
	if err := a.Normalize(); err != nil {
		return domain.App{}, err
	}
	return a, nil
}

// ExportApp writes an app as a file.
func ExportApp(a domain.App) ([]byte, error) {
	f := App{App: a.Name, Slug: a.Slug, Access: a.Access, Description: a.Description, Accent: a.Theme.Accent}
	for _, p := range a.Pages {
		page := AppPage{Title: p.Title, Path: p.Path, Blocks: []AppBlock{}}
		for _, b := range p.Blocks {
			with := b.Props
			if len(with) == 0 {
				with = nil
			}
			page.Blocks = append(page.Blocks, AppBlock{Type: b.Type, X: b.X, Y: b.Y, W: b.W, H: b.H, With: with})
		}
		f.Pages = append(f.Pages, page)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Table is a table file: the table and its columns. Applying it creates the
// table or adds the columns it lacks; it never removes columns or rows.
type Table struct {
	Table   string        `yaml:"table" json:"name"`
	Columns []TableColumn `yaml:"columns" json:"columns"`
}

// TableColumn is a column of a table file.
type TableColumn struct {
	Name string `yaml:"name" json:"name"`
	Type string `yaml:"type" json:"type"`
}

// ParseTable reads a table file.
func ParseTable(data []byte) (Table, error) {
	var t Table
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&t); err != nil {
		return t, fmt.Errorf("table file: %w", err)
	}
	if t.Table == "" {
		return t, fmt.Errorf("table file: name the table with table:")
	}
	return t, nil
}

// jsonSafe turns YAML maps (map[string]any already in yaml.v3, but nested
// lists may hold map[any]any in hand-written files) into JSON-friendly values.
func jsonSafe(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = jsonValue(v)
	}
	return out
}

func jsonValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return jsonSafe(x)
	case map[any]any:
		m := map[string]any{}
		for k, vv := range x {
			m[fmt.Sprint(k)] = jsonValue(vv)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = jsonValue(vv)
		}
		return out
	}
	return v
}

// AppReference explains app files.
var AppReference = `App files (llmflow ctl apply -f app.yaml):

  app: Quotes                  # the name
  slug: quotes                 # its name in files and routes (it opens at /apps/<id>)
  access: internal             # internal (signed-in members) or public (anyone)
  description: Dollar and euro today
  pages:
    - title: Quotes
      path: ""                 # "" is the home page; others are /apps/<id>/<path>
      blocks:
        - type: stat
          x: 0                 # column 0-11
          y: 0                 # row (40 px each)
          w: 4                 # width in columns, 1-12
          h: 3                 # height in rows
          with: { label: Dollar, table: quotes, op: latest, column: price }

Applying replaces the app that has the same slug. Export one with:
llmflow ctl export --app quotes

` + domain.AppGuide + "\n"

// TableReference explains table files.
const TableReference = `Table files (llmflow ctl apply -f table.yaml):

  table: quotes                # lower_snake_case
  columns:
    - { name: coin, type: text }
    - { name: price, type: number }

Types: text, number, boolean, date, json. Every row also has id, created_at and
updated_at. Applying creates the table or adds the columns it lacks; it never
removes columns or rows.
`
