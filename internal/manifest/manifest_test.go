package manifest

import (
	"strings"
	"testing"

	"llmflow/internal/domain"
	"llmflow/internal/nodes"
	"llmflow/internal/nodes/core"
	"llmflow/internal/nodes/native"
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
