package nodes_test

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

func hookGraph(secret any) domain.Graph {
	p := map[string]any{"path": "a"}
	if secret != nil {
		p["secret"] = secret
	}
	return domain.Graph{Nodes: []domain.Node{{ID: "n1", Name: "In", Type: "trigger.webhook", Params: p}}}
}

func TestRedactGraph(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	g := hookGraph("hunter2-test")
	out := reg.RedactGraph(g)
	if out.Nodes[0].Params["secret"] != nodes.SecretPlaceholder {
		t.Fatalf("not redacted: %v", out.Nodes[0].Params)
	}
	if g.Nodes[0].Params["secret"] != "hunter2-test" {
		t.Fatal("RedactGraph changed its input")
	}
	if out.Nodes[0].Params["path"] != "a" {
		t.Fatal("other params changed")
	}
	// An unset secret stays unset.
	if _, ok := reg.RedactGraph(hookGraph(nil)).Nodes[0].Params["secret"]; ok {
		t.Fatal("unset secret shown as set")
	}
}

func TestKeepSecrets(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	old := hookGraph("hunter2-test")

	next := hookGraph(nodes.SecretPlaceholder)
	if err := reg.KeepSecrets(&next, &old); err != nil || next.Nodes[0].Params["secret"] != "hunter2-test" {
		t.Fatalf("placeholder not resolved: %v %v", err, next.Nodes[0].Params)
	}
	next = hookGraph("new-one")
	if err := reg.KeepSecrets(&next, &old); err != nil || next.Nodes[0].Params["secret"] != "new-one" {
		t.Fatalf("new value not kept: %v %v", err, next.Nodes[0].Params)
	}
	next = hookGraph("")
	if err := reg.KeepSecrets(&next, &old); err != nil || next.Nodes[0].Params["secret"] != "" {
		t.Fatalf("empty value did not clear: %v %v", err, next.Nodes[0].Params)
	}
	// A copied step (another id) has nothing to keep.
	next = hookGraph(nodes.SecretPlaceholder)
	next.Nodes[0].ID = "n2"
	if err := reg.KeepSecrets(&next, &old); err == nil || !strings.Contains(err.Error(), "hidden mark") {
		t.Fatalf("placeholder on a new step accepted: %v", err)
	}
	if err := reg.KeepSecrets(&next, nil); err == nil {
		t.Fatal("placeholder without an old graph accepted")
	}
}

// Secret is honoured on top-level parameters only: a secret field inside a
// collection would be shown in clear.
func TestSecretParamsAreTopLevel(t *testing.T) {
	var check func(typ string, ps []nodes.ParamSpec)
	check = func(typ string, ps []nodes.ParamSpec) {
		for _, p := range ps {
			for _, f := range p.Fields {
				if f.Secret {
					t.Errorf("%s: %s.%s is secret inside a collection; only top-level secrets are hidden", typ, p.Name, f.Name)
				}
			}
			check(typ, p.Fields)
		}
	}
	for _, n := range append(core.All(), native.All()...) {
		d := n.Descriptor()
		check(d.Type, d.Params)
	}
}
