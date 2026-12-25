package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// testPorts are the ports of a few made-up steps: a switch has one output
// for each of its rules.
func testPorts(n Node) (in, out []string, known bool) {
	main := []string{"main"}
	switch n.Type {
	case "start":
		return nil, main, true
	case "work":
		return main, main, true
	case "if":
		return main, []string{"true", "false"}, true
	case "check":
		return main, []string{"main", "invalid"}, true
	case "join":
		return []string{"input1", "input2"}, main, true
	case "stop":
		return main, nil, true
	case "switch":
		rules, _ := n.Params["rules"].([]any)
		for i := range rules {
			out = append(out, string(rune('0'+i)))
		}
		return main, append(out, "fallback"), true
	}
	return nil, nil, false // a step of a module that was taken out
}

func portSteps() []PatchOp {
	var ops []PatchOp
	for _, n := range [][2]string{{"Start", "start"}, {"Fetch", "work"}, {"Plan B", "work"}, {"Big?", "if"}, {"Check", "check"},
		{"Join", "join"}, {"Stop", "stop"}, {"Pick", "switch"}, {"Gone", "module.gone"}} {
		ops = append(ops, PatchOp{Op: "add_node", ID: strings.ToLower(n[0]), Type: n[1], Name: n[0]})
	}
	return ops
}

func edgesOf(g Graph) string {
	var out []string
	for _, e := range g.Edges {
		out = append(out, g.Node(e.Source).Name+"."+e.SourcePort+">"+g.Node(e.Target).Name+"."+e.TargetPort)
	}
	return strings.Join(out, " ")
}

func TestConnectTakesPortsTheStepsHave(t *testing.T) {
	base, _, err := ApplyPatch(Graph{}, portSteps(), testPorts)
	if err != nil {
		t.Fatal(err)
	}
	link := func(source, sp, target, tp string) PatchOp {
		return PatchOp{Op: "connect", Source: source, SourcePort: sp, Target: target, TargetPort: tp}
	}
	for _, c := range []struct {
		name string
		ops  []PatchOp
		want string // the connections, or the error
	}{
		{"the usual", []PatchOp{link("Start", "", "Fetch", "")}, "Start.main>Fetch.main"},
		{"ports by name", []PatchOp{link("Big?", "false", "Join", "input2")}, "Big?.false>Join.input2"},
		{"the first free input", []PatchOp{link("Fetch", "main", "Join", ""), link("Plan B", "", "Join", ""), link("Start", "", "Join", "")},
			"Fetch.main>Join.input1 Plan B.main>Join.input2 Start.main>Join.input1"},
		{"both ways of a condition", []PatchOp{link("Big?", "true", "Join", ""), link("Big?", "false", "Join", "")}, "Big?.true>Join.input1 Big?.false>Join.input2"},
		{"the only output", []PatchOp{link("Pick", "", "Fetch", "")}, "Pick.fallback>Fetch.main"},
		{"the main output of several", []PatchOp{link("Check", "", "Fetch", "")}, "Check.main>Fetch.main"},
		{"a module that is not here", []PatchOp{link("Fetch", "", "Gone", ""), link("Gone", "extra", "Plan B", "")}, "Fetch.main>Gone.main Gone.extra>Plan B.main"},
		{"asked twice", []PatchOp{link("Fetch", "", "Join", ""), link("Fetch", "", "Join", ""), link("Fetch", "main", "Join", "input1")}, "Fetch.main>Join.input1"},
		{"taken out again", []PatchOp{link("Fetch", "none", "Join", ""), {Op: "disconnect", Source: "Fetch", Target: "Join"}}, ""},
		{"an output the same patch makes", []PatchOp{link("Pick", "1", "Fetch", ""),
			{Op: "update_node", ID: "Pick", Params: map[string]any{"rules": []any{"a", "b"}}}}, "Pick.1>Fetch.main"},

		{"no such output", []PatchOp{link("Start", "", "Fetch", ""), link("Fetch", "fallback", "Plan B", "")},
			`op 1 (connect): sourcePort: "Fetch" has no output "fallback", only "main". To do something else when the step fails, set continueOnFail`},
		{"no such output of several", []PatchOp{link("Big?", "main", "Fetch", "")}, `"Big?" has no output "main" (it has: true, false)`},
		{"which output", []PatchOp{link("Big?", "", "Fetch", "")}, `"Big?" has several outputs: say which one (true, false)`},
		{"nothing after it", []PatchOp{link("Stop", "", "Fetch", "")}, `"Stop" has no output: nothing runs after it`},
		{"no such input", []PatchOp{link("Fetch", "", "Join", "main")}, `targetPort: "Join" has no input "main" (it has: input1, input2)`},
		{"nothing before it", []PatchOp{link("Fetch", "", "Start", "")}, `"Start" starts the workflow: no step comes before it`},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, _, err := ApplyPatch(base, c.ops, testPorts)
			if err != nil {
				if !strings.Contains(err.Error(), c.want) || c.want == "" || !errors.Is(err, ErrInvalid) {
					t.Fatalf("got %v, want %s", err, c.want)
				}
				return
			}
			if got := edgesOf(g); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
			for _, e := range g.Edges {
				if e.ID != edgeID(e) {
					t.Errorf("the id %s does not name the connection %s", e.ID, edgeID(e))
				}
			}
		})
	}
}

func TestConnectionsFromBefore(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, portSteps(), testPorts)
	if err != nil {
		t.Fatal(err)
	}
	// Saved before connections were checked: one by the editor (a step added
	// after another arrived at "main"), one from an output that is not there.
	g.Edges = []Edge{
		{ID: "e1", Source: "fetch", SourcePort: "main", Target: "join", TargetPort: "main"},
		{ID: "e2", Source: "fetch", SourcePort: "fallback", Target: "plan b", TargetPort: "main"},
		{ID: "e3", Source: "start", SourcePort: "main", Target: "fetch", TargetPort: "main"},
		{ID: "e4", Source: "plan b", SourcePort: "main", Target: "gone", TargetPort: "any"},
	}
	var why []string
	for _, l := range g.Loose(testPorts) {
		why = append(why, l.ID+" "+l.Why)
	}
	if want := []string{`e1 "Join" has no input "main"`, `e2 "Fetch" has no output "fallback"`}; !slices.Equal(why, want) {
		t.Errorf("loose: %v", why)
	}

	// They do not stop other changes, and a connection that is fine keeps its id.
	next, _, err := ApplyPatch(g, []PatchOp{{Op: "connect", Source: "Start", Target: "Fetch"}}, testPorts)
	if err != nil || edgesOf(next) != edgesOf(g) || next.Edges[2].ID != "e3" {
		t.Fatalf("%v: %s", err, edgesOf(next))
	}
	// Asked for again, it is put right, or refused when there is no telling.
	next, _, err = ApplyPatch(g, []PatchOp{{Op: "connect", Source: "Fetch", Target: "Join"}}, testPorts)
	if err != nil || !strings.HasPrefix(edgesOf(next), "Fetch.main>Join.input1 ") || len(next.Edges) != 4 {
		t.Fatalf("%v: %s", err, edgesOf(next))
	}
	if _, _, err = ApplyPatch(g, []PatchOp{{Op: "connect", Source: "Fetch", SourcePort: "fallback", Target: "Plan B"}}, testPorts); err == nil {
		t.Error("a connection nothing follows was accepted because it was there before")
	}
	// What was asked for is there already, whatever input it arrives at.
	g.Edges = []Edge{{ID: "e0", Source: "fetch", SourcePort: "main", Target: "join", TargetPort: "input2"}}
	next, _, err = ApplyPatch(g, []PatchOp{{Op: "connect", Source: "Fetch", Target: "Join"}}, testPorts)
	if err != nil || edgesOf(next) != "Fetch.main>Join.input2" || next.Edges[0].ID != "e0" {
		t.Fatalf("%v: %s", err, edgesOf(next))
	}
	// A run that gets to a trigger goes through it, so that one is not loose.
	g.Edges = []Edge{{ID: "e6", Source: "fetch", SourcePort: "main", Target: "start", TargetPort: "main"}, {ID: "e7", Source: "nobody", Target: "fetch"}}
	if l := g.Loose(testPorts); len(l) != 0 {
		t.Errorf("loose: %v", l)
	}
}
