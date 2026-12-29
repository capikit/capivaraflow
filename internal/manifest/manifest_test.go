package manifest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

func catalog(t *testing.T) Catalog {
	t.Helper()
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	c := NewCatalog(reg.List())
	c.ConnectionID = func(name string) (string, bool) {
		if name == "Team API" {
			return "cred-1", true
		}
		return "", false
	}
	c.ConnectionName = func(id string) string {
		if id == "cred-1" {
			return "Team API"
		}
		return id
	}
	return c
}

const sample = `workflow: Customers
project: General
description: Keeps customers in sync
steps:
  - name: Start
    type: trigger.manual
  - name: Fetch
    type: http.request
    connection: Team API
    with:
      url: https://example.com/customers
  - name: Found?
    type: core.if
    next:
      true: Update
      false: Create
  - name: Update
    type: core.set
    next: end
  - name: Create
    type: core.set
    retry: 2
notes:
  - text: Sync
    around: [Fetch, "Found?"]
`

func TestBuildFollowsTheOrderAndBranches(t *testing.T) {
	m, probs := Parse([]byte(sample))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	g, probs := Build(m, catalog(t), nil)
	if len(Errors(probs)) > 0 {
		t.Fatal(probs)
	}
	links := map[string]bool{}
	for _, e := range g.Edges {
		links[g.Node(e.Source).Name+"."+e.SourcePort+">"+g.Node(e.Target).Name] = true
	}
	for _, want := range []string{"Start.main>Fetch", "Fetch.main>Found?", "Found?.true>Update", "Found?.false>Create"} {
		if !links[want] {
			t.Errorf("missing link %s in %v", want, links)
		}
	}
	if len(g.Edges) != 4 {
		t.Errorf("edges: %v", links)
	}
	if g.Node("Fetch").Credential != "cred-1" || g.Node("Create").RetryOnFail != 2 {
		t.Error("connection or retry not set")
	}
	if g.Node("Fetch").Params["method"] == nil {
		t.Error("defaults not filled in")
	}
	for _, n := range g.Nodes {
		if n.Position.Auto() {
			t.Errorf("%s was not laid out", n.Name)
		}
	}
	if len(g.Notes) != 1 || g.Notes[0].Width < 300 {
		t.Errorf("note not framed: %+v", g.Notes)
	}
}

// A connection no run follows cannot be written in a file: it is left out,
// the file says so, and what is left can be applied.
func TestExportLeavesOutWhatNoRunFollows(t *testing.T) {
	cat := catalog(t)
	g := domain.Graph{
		Nodes: []domain.Node{
			{ID: "t", Name: "Start", Type: "trigger.manual"},
			{ID: "f", Name: "Fetch", Type: "http.request", Params: map[string]any{"url": "https://example.com"}},
			{ID: "p", Name: "Plan B", Type: "core.set"},
			{ID: "m", Name: "Join", Type: "core.merge"},
			{ID: "x", Name: "Other", Type: "module.gone"},
		},
		Edges: []domain.Edge{
			{ID: "1", Source: "t", SourcePort: "main", Target: "f", TargetPort: "main"},
			{ID: "2", Source: "f", SourcePort: "fallback", Target: "p", TargetPort: "main"},
			{ID: "3", Source: "f", SourcePort: "main", Target: "m", TargetPort: "main"},
			{ID: "4", Source: "f", SourcePort: "main", Target: "m", TargetPort: "input2"},
			{ID: "5", Source: "m", SourcePort: "main", Target: "x", TargetPort: "main"},
		},
	}
	out, err := Export(domain.Workflow{Name: "Rates", Graph: g}, "General", cat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		`# Left out, because no run follows it: the connection from "Fetch" to "Plan B" ("Fetch" has no output "fallback").`,
		`# Left out, because no run follows it: the connection from "Fetch" to "Join" ("Join" has no input "main").`,
		"\nworkflow: Rates\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Count(s, "# Left out") != 2 || len(g.Edges) != 5 || g.Edges[1].ID != "2" {
		t.Errorf("a connection that works was left out, or the workflow was changed:\n%s", s)
	}
	m, probs := Parse(out)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	m.Steps = slices.DeleteFunc(m.Steps, func(s Step) bool { return s.Name == "Other" }) // its module is not here
	for i := range m.Steps {
		if m.Steps[i].Name == "Join" {
			m.Steps[i].Next = &Next{End: true}
		}
	}
	back, probs := Build(m, cat, nil)
	if len(Errors(probs)) > 0 {
		t.Fatalf("%v\n%s", probs, s)
	}
	var links []string
	for _, e := range back.Edges {
		links = append(links, back.Node(e.Source).Name+"."+e.SourcePort+">"+back.Node(e.Target).Name+"."+e.TargetPort)
	}
	slices.Sort(links)
	if got := strings.Join(links, " "); got != "Fetch.main>Join.input2 Start.main>Fetch.main" {
		t.Errorf("read back: %s\n%s", got, s)
	}
}

// A step written between two others in the file goes between them on the
// canvas too.
func TestApplyPlacesAStepBetweenTwo(t *testing.T) {
	cat := catalog(t)
	build := func(text string, old *domain.Graph) domain.Graph {
		t.Helper()
		m, probs := Parse([]byte(text))
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		g, probs := Build(m, cat, old)
		if len(Errors(probs)) > 0 {
			t.Fatal(probs)
		}
		return g
	}
	const before = "workflow: Line\nsteps:\n  - { name: Start, type: trigger.manual }\n  - { name: One, type: core.set }\n  - { name: Two, type: core.set }\n"
	g := build(before, nil)
	g = build(strings.Replace(before, "  - { name: Two", "  - { name: New, type: core.set }\n  - { name: Two", 1), &g)
	for i, name := range []string{"Start", "One", "New", "Two"} {
		if p := g.Node(name).Position; p != (domain.Position{X: float64(i) * domain.LayoutColumn}) {
			t.Errorf("%s is at %+v", name, p)
		}
	}
}

// The input a step's result goes to is written the same way with one output,
// in a list and for each output.
func TestNextNamesAnInput(t *testing.T) {
	file := func(next string) string {
		return `workflow: Join
steps:
  - name: Start
    type: trigger.manual
    next: ` + next + `
  - name: Big?
    type: core.if
    with: { condition: "{{ $json.n > 1 }}" }
    next:
      true: { step: Join, input: input2 }
      false: [{ step: Join }, Other]
  - name: Join
    type: core.merge
    next: end
  - name: Other
    type: core.set
`
	}
	for next, want := range map[string]string{
		"{ step: Join, input: input2 }":             "Start.main>Join.input2",
		"{ step: Join }":                            "Start.main>Join.input1",
		"[\"Big?\", { step: Join, input: input2 }]": "Start.main>Big?.main Start.main>Join.input2",
		"{ main: { step: Join, input: input2 }}":    "Start.main>Join.input2",
	} {
		m, probs := Parse([]byte(file(next)))
		if len(probs) > 0 {
			t.Fatalf("%s: %v", next, probs)
		}
		g, probs := Build(m, catalog(t), nil)
		if len(Errors(probs)) > 0 {
			t.Fatalf("%s: %v", next, probs)
		}
		var links []string
		for _, e := range g.Edges {
			links = append(links, g.Node(e.Source).Name+"."+e.SourcePort+">"+g.Node(e.Target).Name+"."+e.TargetPort)
		}
		slices.Sort(links)
		if got := strings.Join(links, " "); got != "Big?.false>Join.input1 Big?.false>Other.main Big?.true>Join.input2 "+want {
			t.Errorf("%s: %s", next, got)
		}
	}
	for next, want := range map[string]string{
		"{ step: Join, port: input2 }":             `line 5: "port" is not part of a next`,
		"{ main: { input: input2 } }":              "line 5: this next has an input and no step",
		"[{ step: Join, input: input2, to: end }]": `line 5: "to" is not part of a next`,
	} {
		if _, probs := Parse([]byte(file(next))); len(probs) != 1 || !strings.Contains(probs[0].Message, want) {
			t.Errorf("%s: %v, want %s", next, probs, want)
		}
	}
}

func TestExportRoundTrip(t *testing.T) {
	cat := catalog(t)
	m, _ := Parse([]byte(sample))
	g, _ := Build(m, cat, nil)
	out, err := Export(domain.Workflow{Name: "Customers", Description: "Keeps customers in sync", Graph: g}, "General", cat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	// Links that follow the order need no next:; the branch and the end do.
	if strings.Count(s, "next:") != 2 || !strings.Contains(s, "next: end") || !strings.Contains(s, "true: Update") {
		t.Fatalf("export:\n%s", s)
	}
	if strings.Contains(s, "method:") {
		t.Errorf("defaults were exported:\n%s", s)
	}
	m2, probs := Parse(out)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	g2, probs := Build(m2, cat, &g)
	if len(Errors(probs)) > 0 {
		t.Fatal(probs)
	}
	if len(g2.Edges) != len(g.Edges) || g2.Node("Fetch").ID != g.Node("Fetch").ID || g2.Node("Fetch").Position != g.Node("Fetch").Position {
		t.Fatalf("round trip changed the workflow:\n%s", s)
	}
	out2, _ := Export(domain.Workflow{Name: "Customers", Description: "Keeps customers in sync", Graph: g2}, "General", cat)
	if string(out2) != s {
		t.Fatalf("export is not stable:\n%s\n---\n%s", s, out2)
	}
}

// Key/value parameters written as a map in the file are stored as the
// list of {name, value} pairs the steps read.
func TestKeyValueMapIsStoredAsPairs(t *testing.T) {
	m, probs := Parse([]byte(`workflow: Orders
steps:
  - name: Hook
    type: trigger.webhook
  - name: Save in Orders
    type: table.insert
    with: { table: orders, values: { day: "Dec 15", customer: "{{ $json.body.customer }}" } }
  - name: Label
    type: core.set
    with:
      fields:
        - name: label
          value: VIP
`))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	cat := catalog(t)
	g, probs := Build(m, cat, nil)
	if len(Errors(probs)) > 0 {
		t.Fatal(probs)
	}
	want := []any{
		map[string]any{"name": "customer", "value": "{{ $json.body.customer }}"},
		map[string]any{"name": "day", "value": "Dec 15"},
	}
	if got := g.Node("Save in Orders").Params["values"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("values: %#v", got)
	}
	if got := g.Node("Label").Params["fields"]; !reflect.DeepEqual(got, []any{map[string]any{"name": "label", "value": "VIP"}}) {
		t.Fatalf("a list must stay as written: %#v", got)
	}
}

func TestProblemsPointAtTheLine(t *testing.T) {
	cat := catalog(t)
	src := `workflow: Broken
steps:
  - name: Start
    type: trigger.manual
  - name: Fetch
    type: http.requst
`
	m, _ := Parse([]byte(src))
	_, probs := Build(m, cat, nil)
	if len(probs) != 1 || probs[0].Line != 5 || !strings.Contains(probs[0].Message, `did you mean "http.request"`) {
		t.Fatalf("problems: %v", probs)
	}

	// A step type taken out of capivaraflow says so instead of guessing a near name.
	m, _ = Parse([]byte("workflow: Old\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Video\n    type: media.video\n"))
	if _, probs = Build(m, cat, nil); len(probs) != 1 || !strings.Contains(probs[0].Message, "step type media.video is no longer part of capivaraflow") {
		t.Fatalf("retired type: %v", probs)
	}
	m, _ = Parse([]byte("workflow: Old\nsteps:\n  - name: Start\n"))
	if _, probs = Build(m, cat, nil); len(probs) != 1 || !strings.Contains(probs[0].Message, "missing type") {
		t.Fatalf("missing type: %v", probs)
	}

	_, probs = Parse([]byte("workflow: X\nsteps:\n  - name: A\n    typ: core.set\n"))
	if len(probs) != 1 || !strings.Contains(probs[0].Message, "line 4") {
		t.Fatalf("unknown field: %v", probs)
	}

	m, _ = Parse([]byte("workflow: X\nsteps:\n  - name: A\n    type: core.if\n    next: B\n  - name: B\n    type: core.set\n"))
	_, probs = Build(m, cat, nil)
	if len(probs) != 1 || !strings.Contains(probs[0].Message, "several outputs") {
		t.Fatalf("branch without ports: %v", probs)
	}

	m, _ = Parse([]byte("workflow: X\nsteps:\n  - name: A\n    type: core.set\n    next: Nope\n  - name: B\n    type: core.set\n    connection: Missing\n"))
	_, probs = Build(m, cat, nil)
	if len(Errors(probs)) == 0 {
		t.Fatal("missing connection accepted")
	}
}

func TestSecretsStayOnTheServer(t *testing.T) {
	cat := catalog(t)
	var typ, secret string
	for _, d := range cat.Types {
		for _, p := range d.Params {
			if p.Secret && len(d.Inputs) > 0 {
				typ, secret = d.Type, p.Name
			}
		}
	}
	if typ == "" {
		t.Skip("no step type has a secret setting")
	}
	old := domain.Graph{Nodes: []domain.Node{{ID: "n1", Name: "S", Type: typ, Params: map[string]any{secret: "hunter2"}}}}
	out, _ := Export(domain.Workflow{Name: "W", Graph: old}, "", cat)
	if strings.Contains(string(out), "hunter2") {
		t.Fatalf("secret exported:\n%s", out)
	}
	m, _ := Parse(out)
	g, probs := Build(m, cat, &old)
	if len(Errors(probs)) > 0 {
		t.Fatal(probs)
	}
	if g.Node("S").Params[secret] != "hunter2" || g.Node("S").ID != "n1" {
		t.Fatal("saved secret lost on apply")
	}
}

func TestExplain(t *testing.T) {
	cat := catalog(t)
	s := ExplainType(cat.Types["http.request"])
	if !strings.Contains(s, "SETTINGS") || !strings.Contains(s, "url") || !strings.Contains(s, "type: http.request") {
		t.Fatal(s)
	}
	if !strings.Contains(ExplainTypes(cat.list()), "core.if") {
		t.Fatal("types list")
	}
}

func (c Catalog) list() []nodes.Descriptor {
	var out []nodes.Descriptor
	for _, d := range c.Types {
		out = append(out, d)
	}
	return out
}

func TestAppFileRoundTrip(t *testing.T) {
	src := []byte(`app: Quotes
access: public
pages:
  - title: Home
    blocks:
      - type: stat
        x: 0
        y: 0
        w: 4
        h: 3
        with:
          table: quotes
          op: latest
          column: price
          where: [{column: coin, op: eq, value: USD}]
`)
	if k, err := Kind(src); err != nil || k != "app" {
		t.Fatalf("kind = %q, %v", k, err)
	}
	a, err := ParseApp(src)
	if err != nil {
		t.Fatal(err)
	}
	if a.Slug != "quotes" || a.Access != "public" || a.Pages[0].AllBlocks()[0].Props["column"] != "price" {
		t.Fatalf("parsed %+v", a)
	}
	out, err := ExportApp(a, asIs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseApp(out)
	if err != nil {
		t.Fatalf("re-parse: %v\n%s", err, out)
	}
	if len(b.Pages[0].AllBlocks()) != 1 || b.Pages[0].AllBlocks()[0].W != 4 {
		t.Fatalf("round trip lost data:\n%s", out)
	}
	if _, err := ParseApp([]byte("app: X\npages: [{title: A, blocks: [{type: html}]}]")); err == nil {
		t.Fatal("unknown block type accepted")
	}
}

// A site to read keeps its layout, and each page its group, what it is about
// and what it was written from.
func TestAppFileOfASiteToRead(t *testing.T) {
	src := `app: Handbook
theme:
  layout: docs
pages:
  - title: Home
    blocks:
      - type: pages
        x: 0
        y: 0
        w: 12
        h: 1
        with:
          groups:
            - name: Every day
              text: What happens each morning.
  - title: Opening
    path: opening
    group: Every day
    summary: From the door to the first coffee.
    source: guide/opening
    blocks:
      - {type: text, x: 0, y: 0, w: 12, h: 1, with: {text: Hello}}
`
	a, err := ParseApp([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExportApp(a, asIs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseApp(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if p := b.Pages[1]; b.Theme.Layout != "docs" || p.Group != "Every day" || p.Summary != "From the door to the first coffee." || p.Source != "guide/opening" || b.Pages[0].AllBlocks()[0].Props["groups"] == nil {
		t.Errorf("lost on the way:\n%s", out)
	}
}

func asIs(id string) string { return id }

// A file names the workflow a step or a button runs: ids are of one server.
func TestFilesNameWorkflows(t *testing.T) {
	cat := catalog(t)
	cat.WorkflowID = func(name string) (string, error) {
		if name == "Bill the client" || name == "w9" {
			return "w9", nil
		}
		return "", fmt.Errorf("there is no workflow named %q", name)
	}
	cat.WorkflowName = func(id string) string { return map[string]string{"w9": "Bill the client"}[id] }
	src := "workflow: Orders\nsteps:\n  - {name: Start, type: trigger.manual}\n  - name: Bill\n    type: flow.call\n    with: {workflowId: Bill the client}\n"
	build := func(src string) (domain.Graph, []Problem) {
		m, probs := Parse([]byte(src))
		if m == nil {
			t.Fatal(probs)
		}
		return Build(m, cat, nil)
	}
	g, probs := build(src)
	if len(probs) > 0 || g.Nodes[1].Params["workflowId"] != "w9" {
		t.Fatalf("%v %v", g.Nodes, probs)
	}
	out, err := Export(domain.Workflow{Name: "Orders", Graph: g}, "", cat)
	if err != nil || !strings.Contains(string(out), "workflowId: Bill the client") || g.Nodes[1].Params["workflowId"] != "w9" {
		t.Errorf("%v %v\n%s", err, g.Nodes[1].Params, out)
	}
	// One that is not there yet may be in the next file: a warning.
	if g, probs = build(strings.Replace(src, "Bill the client", "Bill nobody", 1)); len(probs) != 1 || !probs[0].Warning ||
		!strings.Contains(probs[0].Message, `there is no workflow named "Bill nobody"`) || g.Nodes[1].Params["workflowId"] != "Bill nobody" {
		t.Errorf("%v %v", g.Nodes, probs)
	}

	a := domain.App{Name: "Desk", Pages: []domain.AppPage{{Title: "Home", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{
		{Type: "button", W: 2, H: 1, Props: map[string]any{"label": "Bill", "workflow": "w9"}}}}}}}}
	if out, err = ExportApp(a, cat.WorkflowName); err != nil || !strings.Contains(string(out), "workflow: Bill the client") {
		t.Errorf("%v\n%s", err, out)
	}
	if a.Pages[0].Sections[0].Blocks[0].Props["workflow"] != "w9" {
		t.Error("writing the file changed the app")
	}
}

func TestTableFile(t *testing.T) {
	src := []byte("table: quotes\ncolumns:\n  - {name: coin, type: text}\n")
	if k, _ := Kind(src); k != "table" {
		t.Fatal("not a table file")
	}
	tb, err := ParseTable(src)
	if err != nil || tb.Table != "quotes" || len(tb.Columns) != 1 {
		t.Fatalf("%+v %v", tb, err)
	}
}

// Sections, styles, the theme and filters survive a file round trip, and a
// key that does not exist is reported.
func TestAppFileSectionsRoundTrip(t *testing.T) {
	src := []byte(`app: Shop
icon: /api/v1/media/1f0c2d3e4a5b6c7d8e9f1f0c2d3e4a5b
theme: { accent: "#0a84c6", mode: dark, headingFont: serif, radius: 4 }
pages:
  - title: Home
    refresh: 30
    filters:
      - { label: Period, kind: period }
      - { label: City, kind: select, column: city, table: orders }
    sections:
      - name: Hero
        style: { background: "#111827", color: "#ffffff", padding: 64, width: full, minHeight: 420, valign: middle }
        blocks:
          - { type: heading, x: 0, y: 0, w: 12, h: 3, with: { text: Hello }, style: { align: center, valign: middle, weight: bold, size: xl } }
      - blocks:
          - { type: gauge, x: 0, y: 0, w: 4, h: 5, with: { table: orders, op: count, max: 100 } }
`)
	a, err := ParseApp(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExportApp(a, asIs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseApp(out)
	if err != nil {
		t.Fatalf("re-parse: %v\n%s", err, out)
	}
	p := b.Pages[0]
	if len(p.Sections) != 2 || p.Sections[0].Style.Width != "full" || *p.Sections[0].Style.Padding != 64 ||
		p.Sections[0].Blocks[0].Style.Size != "xl" || p.Sections[0].Blocks[0].Style.VAlign != "middle" || *p.Sections[0].Style.MinHeight != 420 || b.Theme.HeadingFont != "serif" || *b.Theme.Radius != 4 ||
		p.Refresh != 30 || len(p.Filters) != 2 || p.Filters[1].Table != "orders" || b.Icon != "/api/v1/media/1f0c2d3e4a5b6c7d8e9f1f0c2d3e4a5b" {
		t.Fatalf("round trip lost data:\n%s", out)
	}
	if _, err := ParseApp([]byte("app: X\npages: [{title: A, sections: [{style: {colour: red}, blocks: []}]}]")); err == nil {
		t.Fatal("an unknown style key was accepted")
	}
}

// A step that would ignore its settings and still "succeed" is refused when
// the file is applied: pairs in a shape the step cannot read, and JavaScript
// that does not parse. Pairs written with "key" are read as "name".
func TestSettingsAStepCannotReadAreErrors(t *testing.T) {
	cat := catalog(t)
	build := func(with string) []Problem {
		t.Helper()
		m, probs := Parse([]byte("workflow: X\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Step\n" + with))
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		_, probs = Build(m, cat, nil)
		return Errors(probs)
	}
	for _, ok := range []string{
		"    type: core.set\n    with:\n      fields:\n        amount: 21\n",
		"    type: core.set\n    with:\n      fields:\n        - name: amount\n          value: 21\n",
		"    type: core.set\n    with:\n      fields:\n        - key: amount\n          value: 21\n",
		"    type: core.code\n    with:\n      code: \"return items\"\n",
		"    type: core.code\n    with:\n      language: python\n      code: \"return !!!\"\n",
	} {
		if errs := build(ok); len(errs) > 0 {
			t.Errorf("refused:\n%s%v", ok, errs)
		}
	}
	for _, bad := range []string{
		"    type: core.set\n    with:\n      fields: amount\n",
		"    type: core.set\n    with:\n      fields:\n        - 21\n",
		"    type: core.set\n    with:\n      fields:\n        - value: 21\n",
		"    type: core.code\n    with:\n      code: \"return !!!\"\n",
	} {
		if errs := build(bad); len(errs) == 0 {
			t.Errorf("accepted:\n%s", bad)
		}
	}

	m, _ := Parse([]byte("workflow: X\nsteps:\n  - name: S\n    type: core.set\n    with:\n      fields:\n        - key: amount\n          value: 21\n"))
	g, _ := Build(m, cat, nil)
	if got := g.Node("S").Params["fields"]; fmt.Sprint(got) != "[map[name:amount value:21]]" {
		t.Fatalf("key is read as name: %#v", got)
	}
}

func TestStrictTurnsWarningsIntoErrors(t *testing.T) {
	m, _ := Parse([]byte("workflow: X\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: S\n    type: core.set\n    with:\n      typo: true\n"))
	_, probs := Build(m, catalog(t), nil)
	if len(probs) != 1 || !probs[0].Warning || len(Errors(probs)) != 0 {
		t.Fatalf("an unknown setting is a warning: %v", probs)
	}
	if len(Errors(Strict(probs))) != 1 {
		t.Fatal("strict must make it an error")
	}
}

// The reference of app files is for whoever writes one: every way of opening
// an app is in it, and nothing of what only a model is told.
func TestAppReferenceIsForPeople(t *testing.T) {
	for _, want := range []string{"internal (signed-in members), restricted (also the", "public (anyone)", "- heading {"} {
		if !strings.Contains(AppReference, want) {
			t.Errorf("no %q in the reference", want)
		}
	}
	for _, order := range []string{"ever write HTML", "the user asked", "the user gives", "list_media"} {
		if strings.Contains(AppReference, order) {
			t.Errorf("the reference tells a person %q", order)
		}
	}
	if !strings.HasPrefix(domain.AppGuide, domain.AppRules) || !strings.HasSuffix(domain.AppGuide, domain.AppFormat) {
		t.Error("a model reads the rules and the same format")
	}
}

// A workflow of one step is built the way it is stored, so applying its file
// again changes nothing.
func TestOneStepIsBuiltAsItIsStored(t *testing.T) {
	m, probs := Parse([]byte("workflow: Alone\nsteps:\n  - name: Start\n    type: trigger.manual\n"))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	g, probs := Build(m, catalog(t), nil)
	if len(probs) > 0 || g.Edges == nil || len(g.Edges) != 0 {
		t.Fatalf("problems %v, edges %#v", probs, g.Edges)
	}
}
