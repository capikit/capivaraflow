package domain

import "testing"

func ptr[T any](v T) *T { return &v }

func TestNotes(t *testing.T) {
	g := Graph{}
	g, res, err := ApplyPatch(g, []PatchOp{
		{Op: "add_node", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", Type: "core.set", Name: "Set"},
		{Op: "connect", Source: "Start", Target: "Set"},
		{Op: "add_note", Text: ptr("## Intake"), Around: []string{"Start", "Set"}, Color: ptr("blue")},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := res.CreatedNodeIDs[3]
	n := g.Note(id)
	if n == nil || n.Text != "## Intake" || n.Color != "blue" {
		t.Fatalf("note not added: %+v", n)
	}
	// It frames both steps (Start at 0,0, Set one column to the right).
	if n.Position.X >= 0 || n.Position.Y >= 0 || n.Position.X+n.Width < LayoutColumn+nodeW || n.Height < nodeH {
		t.Fatalf("note does not frame the steps: %+v", n)
	}
	g, _, err = ApplyPatch(g, []PatchOp{{Op: "update_note", ID: id, Text: ptr("changed"), Width: ptr(10.0), Color: ptr("yellow")}})
	if err != nil {
		t.Fatal(err)
	}
	if n = g.Note(id); n.Text != "changed" || n.Width != 160 || n.Color != "" {
		t.Fatalf("update: %+v", n)
	}
	if _, _, err = ApplyPatch(g, []PatchOp{{Op: "update_note", ID: id, Color: ptr("orange")}}); err == nil {
		t.Fatal("unknown color accepted")
	}
	g, _, err = ApplyPatch(g, []PatchOp{{Op: "remove_note", ID: id}})
	if err != nil || len(g.Notes) != 0 || len(g.Nodes) != 2 {
		t.Fatalf("remove: %v %+v", err, g.Notes)
	}
}
