package engine_test

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Testing a step runs what leads to it and nothing after it.
func TestUpTo(t *testing.T) {
	eng, _ := setup(t)
	set := func(id string) domain.PatchOp {
		return domain.PatchOp{Op: "add_node", ID: id, Type: "core.set", Name: id}
	}
	link := func(from, port, to string) domain.PatchOp {
		return domain.PatchOp{Op: "connect", Source: from, SourcePort: port, Target: to}
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "start", Type: "trigger.manual", Name: "start"},
		set("first"), {Op: "add_node", ID: "loop", Type: "core.loop", Name: "loop"},
		set("inside"), set("deeper"), set("after"), set("last"), set("aside"),
		link("start", "main", "first"), link("first", "main", "loop"), link("loop", "batch", "inside"),
		link("inside", "main", "deeper"), link("loop", "done", "after"), link("after", "main", "last"), link("first", "main", "aside"),
	})
	for step, want := range map[string]string{
		"start":  "start",
		"first":  "start first",
		"inside": "start first loop inside",
		"deeper": "start first loop inside deeper",
		"after":  "start first loop inside deeper after", // the loop needs its own steps
		"aside":  "start first aside",
		"none":   "",
	} {
		part := eng.UpTo(g, step)
		var ids []string
		for _, n := range part.Nodes {
			ids = append(ids, n.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("up to %s: %s, want %s", step, got, want)
		}
		if out := part.Outgoing(step); len(out) > 0 {
			t.Errorf("up to %s: it still leads to %s", step, out[0].Target)
		}
		if len(part.Nodes) > 0 {
			if err := part.Validate(); err != nil {
				t.Errorf("up to %s: %v", step, err)
			}
		}
	}
}
