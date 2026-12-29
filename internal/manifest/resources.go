package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// Besides workflows, a file can describe an app or a table. The top-level
// key says which:
//
//	app: Quotes
//	project: Finance          # optional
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
//	project: Finance          # optional; folder: Reports/Daily inside it
//	columns:
//	  - { name: coin, type: text }
//	  - { name: price, type: number }

var errNoKind = errors.New("the file must start with workflow:, app:, table: or (infrastructure) kind:")

// Kind tells what a file describes: "workflow", "app", "table",
// or "infra" (kind: container, domain…).
func Kind(data []byte) (string, error) {
	var top map[string]any
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return "", fmt.Errorf("not valid YAML: %w", err)
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode { // a list, a text
		return "", errNoKind
	}
	if err := root.Decode(&top); err != nil {
		return "", fmt.Errorf("not valid YAML: %w", err)
	}
	if _, ok := top["kind"].(string); ok {
		return "infra", nil
	}
	for _, k := range []string{"workflow", "app", "table"} {
		if _, ok := top[k]; ok {
			return k, nil
		}
	}
	return "", errNoKind
}

// alone refuses a file with more documents after the first: only files of
// infrastructure hold several, and the others would be left out unseen.
func alone(dec *yaml.Decoder) error {
	for {
		var more any
		if err := dec.Decode(&more); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if more != nil {
			return errors.New("it holds more after ---: put each workflow, app and table in a file of its own, and infrastructure in another")
		}
	}
}

// App is an app file.
type App struct {
	App         string         `yaml:"app"`
	Project     string         `yaml:"project,omitempty"` // by name; read by FileProject
	Slug        string         `yaml:"slug,omitempty"`
	Access      string         `yaml:"access,omitempty"`
	Description string         `yaml:"description,omitempty"`
	Icon        string         `yaml:"icon,omitempty"`
	Accent      string         `yaml:"accent,omitempty"`
	Theme       map[string]any `yaml:"theme,omitempty"`
	Pages       []AppPage      `yaml:"pages"`
}

// AppPage is a page of an app file: blocks directly (one plain section), or
// sections with their own style.
type AppPage struct {
	Title    string           `yaml:"title"`
	Path     string           `yaml:"path,omitempty"`
	Group    string           `yaml:"group,omitempty"`
	Summary  string           `yaml:"summary,omitempty"`
	Source   string           `yaml:"source,omitempty"`
	Refresh  int              `yaml:"refresh,omitempty"`
	Filters  []map[string]any `yaml:"filters,omitempty"`
	Blocks   []AppBlock       `yaml:"blocks,omitempty"`
	Sections []AppSection     `yaml:"sections,omitempty"`
}

// AppSection is a band of a page in an app file.
type AppSection struct {
	Name   string         `yaml:"name,omitempty"`
	Style  map[string]any `yaml:"style,omitempty"`
	Blocks []AppBlock     `yaml:"blocks"`
}

// AppBlock is a block of an app file; With holds its settings.
type AppBlock struct {
	Type  string         `yaml:"type"`
	X     int            `yaml:"x"`
	Y     int            `yaml:"y"`
	W     int            `yaml:"w"`
	H     int            `yaml:"h"`
	With  map[string]any `yaml:"with,omitempty"`
	Style map[string]any `yaml:"style,omitempty"`
}

// loose turns a YAML map into a domain value through JSON, refusing keys the
// value does not have so a typo is reported instead of ignored.
func loose(what string, in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %s", what, strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

// tight is the reverse: a domain value as the map written to the file, nil
// when it says nothing.
func tight(in any) map[string]any {
	b, _ := json.Marshal(in)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if len(m) == 0 {
		return nil
	}
	return m
}

// ParseApp reads an app file.
func ParseApp(data []byte) (domain.App, error) {
	var f App
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return domain.App{}, fmt.Errorf("app file: %w", err)
	}
	if err := alone(dec); err != nil {
		return domain.App{}, fmt.Errorf("app file: %w", err)
	}
	a := domain.App{Name: f.App, Slug: f.Slug, Access: f.Access, Description: f.Description, Icon: f.Icon}
	if f.Theme != nil {
		if err := loose("theme", jsonSafe(f.Theme), &a.Theme); err != nil {
			return domain.App{}, err
		}
	}
	if f.Accent != "" {
		a.Theme.Accent = f.Accent
	}
	n := 0
	blocks := func(in []AppBlock) ([]domain.AppBlock, error) {
		out := []domain.AppBlock{}
		for _, b := range in {
			n++
			nb := domain.AppBlock{ID: fmt.Sprintf("b%d", n), Type: b.Type, X: b.X, Y: b.Y, W: b.W, H: b.H, Props: jsonSafe(b.With)}
			if b.Style != nil {
				if err := loose("style of a "+b.Type+" block", jsonSafe(b.Style), &nb.Style); err != nil {
					return nil, err
				}
			}
			out = append(out, nb)
		}
		return out, nil
	}
	for _, p := range f.Pages {
		page := domain.AppPage{Title: p.Title, Path: p.Path, Group: p.Group, Summary: p.Summary, Source: p.Source, Refresh: p.Refresh}
		for _, fl := range p.Filters {
			var df domain.AppFilter
			if err := loose("filter", jsonSafe(fl), &df); err != nil {
				return domain.App{}, err
			}
			page.Filters = append(page.Filters, df)
		}
		n = 0
		if len(p.Blocks) > 0 {
			bs, err := blocks(p.Blocks)
			if err != nil {
				return domain.App{}, err
			}
			page.Sections = append(page.Sections, domain.AppSection{ID: "s0", Blocks: bs})
		}
		for i, sec := range p.Sections {
			bs, err := blocks(sec.Blocks)
			if err != nil {
				return domain.App{}, err
			}
			ds := domain.AppSection{ID: fmt.Sprintf("s%d", i+1), Name: sec.Name, Blocks: bs}
			if sec.Style != nil {
				if err := loose("style of section "+sec.Name, jsonSafe(sec.Style), &ds.Style); err != nil {
					return domain.App{}, err
				}
			}
			page.Sections = append(page.Sections, ds)
		}
		a.Pages = append(a.Pages, page)
	}
	if err := a.Normalize(); err != nil {
		return domain.App{}, err
	}
	return a, nil
}

// ExportApp writes an app as a file. workflowName gives the name of the
// workflow a form or a button runs: an id means nothing on another server.
func ExportApp(a domain.App, workflowName func(id string) string) ([]byte, error) {
	f := App{App: a.Name, Slug: a.Slug, Access: a.Access, Description: a.Description, Icon: a.Icon, Theme: tight(a.Theme)}
	blocks := func(in []domain.AppBlock) []AppBlock {
		out := []AppBlock{}
		for _, b := range in {
			with := maps.Clone(b.Props)
			if id, ok := with["workflow"].(string); ok && id != "" {
				with["workflow"] = workflowName(id)
			}
			if len(with) == 0 {
				with = nil
			}
			out = append(out, AppBlock{Type: b.Type, X: b.X, Y: b.Y, W: b.W, H: b.H, With: with, Style: tight(b.Style)})
		}
		return out
	}
	for _, p := range a.Pages {
		page := AppPage{Title: p.Title, Path: p.Path, Group: p.Group, Summary: p.Summary, Source: p.Source, Refresh: p.Refresh}
		for _, fl := range p.Filters {
			m := tight(fl)
			delete(m, "id")
			page.Filters = append(page.Filters, m)
		}
		// One plain section is written as the page's blocks.
		if len(p.Sections) == 1 && p.Sections[0].Name == "" && tight(p.Sections[0].Style) == nil {
			page.Blocks = blocks(p.Sections[0].Blocks)
		} else {
			for _, sec := range p.Sections {
				page.Sections = append(page.Sections, AppSection{Name: sec.Name, Style: tight(sec.Style), Blocks: blocks(sec.Blocks)})
			}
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

// Table is a table file: the table, where it sits and its columns. Applying
// it creates the table or adds the columns it lacks; it never removes columns
// or rows. Project (by name) and Folder (a path such as "Reports/Daily" in
// that project) move an existing table there; left out, the table stays
// where it is (a new one goes in no project).
type Table struct {
	Table   string        `yaml:"table" json:"name"`
	Project string        `yaml:"project,omitempty" json:"-"`
	Folder  string        `yaml:"folder,omitempty" json:"-"`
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
	if err := alone(dec); err != nil {
		return t, fmt.Errorf("table file: %w", err)
	}
	if userdata.ValidName(t.Table) != nil { // the server names it so, and the file is of that table
		t.Table = userdata.Slug(t.Table)
	}
	if t.Table == "" {
		return t, fmt.Errorf("table file: name the table with table:")
	}
	if t.Folder != "" && t.Project == "" {
		return t, fmt.Errorf("table file: folder: needs the project: it is in")
	}
	return t, nil
}

// ExportTable writes a table file; ParseTable reads it back.
func ExportTable(t Table) ([]byte, error) {
	if t.Columns == nil {
		t.Columns = []TableColumn{}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(t); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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
var AppReference = `App files (capi apply -f app.yaml):

  app: Quotes                  # the name
  project: Finance             # optional: the project it belongs to (by name); left
                               # out, an app stays where it is (a new one: no project)
  slug: quotes                 # its name in files and domains (it opens at /apps/<id>)
  access: internal             # internal (signed-in members), restricted (also the
                               # people with a personal link) or public (anyone)
  description: Dollar and euro today
  icon: /api/v1/media/1f0c…    # optional: a square picture, for a phone's home screen
                               # and the browser's tab (capi app media list; or https://…)
  theme: { accent: "#0a84c6", mode: dark, headingFont: serif, radius: 8 }
  pages:
    - title: Quotes
      path: ""                 # "" is the home page; others are /apps/<id>/<path>
      refresh: 30              # seconds between data reads
      filters:
        - { label: Period, kind: period }
        - { label: Coin, kind: select, column: coin, table: quotes }
      sections:                # bands one under the other; or just "blocks:" for one
        - name: Opening
          style: { background: "#0f1a30", color: "#ffffff", padding: 64, width: narrow }
          blocks:
            - { type: heading, x: 0, y: 0, w: 12, h: 3, with: { text: Quotes }, style: { align: center, size: xl } }
        - blocks:
            - type: stat
              x: 0             # column 0-11
              y: 0             # row (40 px each), counted inside the section
              w: 4             # width in columns, 1-12
              h: 3             # height in rows
              with: { label: Dollar, table: quotes, op: latest, column: price }
              style: { shadow: md }

Applying replaces the app that has the same slug. Export one with:
capi export --app quotes

` + domain.AppFormat + "\n"

// TableReference explains table files.
const TableReference = `Table files (capi apply -f table.yaml):

  table: quotes                # lower_snake_case, unique in the workspace
  project: Finance             # optional: the project it belongs to (by name)
  folder: Reports/Daily        # optional: a folder of that project (its path)
  columns:
    - { name: coin, type: text }
    - { name: price, type: number }

Types: text, number, boolean, date, json. Every row also has id, created_at and
updated_at. Applying creates the table or adds the columns it lacks; it never
removes columns or rows. With project: (and folder:) an existing table is moved
there; without them it stays where it is, and a new one is in no project.
Workflows and apps find a table by its name, wherever it is. Export one with:
capi export --kind table quotes
`
