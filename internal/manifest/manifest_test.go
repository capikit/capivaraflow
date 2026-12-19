package manifest

import (
	"bytes"
	"fmt"
	"reflect"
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
	out, err := ExportApp(a)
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

func TestInfraFiles(t *testing.T) {
	app := []byte("application: web\nimage: nginx:1\nreplicas: 2\nports:\n  - target: 80\n  - target: 81\n    port: 8081\nhealth: { path: /health }\nvolumes: [{ source: data, target: /data }]\n")
	if k, _ := Kind(app); k != "application" {
		t.Fatalf("kind %q", k)
	}
	s, err := ParseApplication(app)
	if err != nil {
		t.Fatal(err)
	}
	if s.Replicas != 2 || len(s.Ports) != 1 || s.Ports[0].Port != 8081 || s.Health.Readiness.Port != 80 || s.Health.Readiness.Path != "/health" {
		t.Fatalf("parsed %+v", s)
	}
	out, err := ExportApplication(s)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseApplication(out)
	if err != nil || !again.SameDesired(s) {
		t.Fatalf("round trip:\n%s\n%+v %v", out, again, err)
	}
	if _, err := ParseApplication([]byte("application: web\nimage: x\nreplica: 2\n")); err == nil {
		t.Fatal("an unknown key should fail")
	}

	r, err := ParseRoute([]byte("route: shop\nhost: Shop.Example.com\nto: { application: web, port: 80 }\n"))
	if err != nil || r.Host != "shop.example.com" || r.Service != "web" || r.Path != "/" {
		t.Fatalf("route %+v %v", r, err)
	}
	if _, err := ParseRoute([]byte("route: shop\npath: /api\nto: { app: x }\n")); err == nil {
		t.Fatal("a route on capivaraflow's own path should fail")
	}
	if r.TLS != "auto" {
		t.Fatalf("a route with a host defaults to tls auto: %q", r.TLS)
	}
	if out, _ := ExportRoute(r); bytes.Contains(out, []byte("tls:")) {
		t.Fatalf("the default tls is left out:\n%s", out)
	}
	off, err := ParseRoute([]byte("route: shop\nhost: shop.example.com\ntls: off\nto: { application: web, port: 80 }\n"))
	if err != nil || off.TLS != "off" {
		t.Fatalf("tls off: %+v %v", off, err)
	}
	if out, _ := ExportRoute(off); !bytes.Contains(out, []byte("tls: \"off\"")) && !bytes.Contains(out, []byte("tls: off")) {
		t.Fatalf("tls off must round-trip:\n%s", out)
	} else if again, err := ParseRoute(out); err != nil || again.TLS != "off" {
		t.Fatalf("round trip: %+v %v\n%s", again, err, out)
	}
	if _, err := ParseRoute([]byte("route: shop\nhost: shop.example.com\ntls: maybe\nto: { application: web, port: 80 }\n")); err == nil {
		t.Fatal("an unknown tls mode should fail")
	}

	j, err := ParseJob([]byte("job: render\nimage: alpine\nschedule: \"*/5 * * * *\"\n"))
	if err != nil || j.TimeoutSec != 3600 || j.Network != "private" {
		t.Fatalf("job %+v %v", j, err)
	}
	if out, _ := ExportJob(j); !bytes.Contains(out, []byte("job: render")) {
		t.Fatalf("export: %s", out)
	}
}

func TestImageFile(t *testing.T) {
	src := []byte(`image: video-tools
recipe:
  from: python:3.12-slim
  packages: [ffmpeg]
  pip: [soundfile]
  cmd: [python3, app.py]
context: { volume: sources, path: video }
`)
	if k, _ := Kind(src); k != "image" {
		t.Fatalf("kind %q", k)
	}
	if k, _ := Kind([]byte("job: x\nimage: alpine\n")); k != "job" {
		t.Fatalf("a job file is a %q", k)
	}
	b, err := ParseImage(src)
	if err != nil {
		t.Fatal(err)
	}
	if b.Tag() != "local/video-tools:latest" || b.Context.Volume != "sources" || !strings.Contains(b.Recipe, "ffmpeg") {
		t.Fatalf("%+v", b)
	}
	out, err := ExportImage(b)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseImage(out)
	if err != nil || again.DefinitionHash() != b.DefinitionHash() {
		t.Fatalf("round trip:\n%s\n%v", out, err)
	}
	if _, err := ParseImage([]byte("image: x\nrecipe:\n  from: alpine\n  packages: [\"curl; rm -rf /\"]\n")); err == nil {
		t.Fatal("a package name with a shell command was accepted")
	}
	if _, err := ParseImage([]byte("image: x\n")); err == nil {
		t.Fatal("an image without recipe or Dockerfile was accepted")
	}
}

// Sections, styles, the theme and filters survive a file round trip, and a
// key that does not exist is reported.
func TestAppFileSectionsRoundTrip(t *testing.T) {
	src := []byte(`app: Shop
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
	out, err := ExportApp(a)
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
		p.Refresh != 30 || len(p.Filters) != 2 || p.Filters[1].Table != "orders" {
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
