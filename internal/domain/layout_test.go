package domain

import (
	"fmt"
	"math/rand"
	"testing"
)

func nodeBox(n Node) box {
	return box{n.Position.X, n.Position.Y, n.Position.X + nodeW, n.Position.Y + nodeH}
}

func noteBox(n Note) box {
	return box{n.Position.X, n.Position.Y, n.Position.X + n.Width, n.Position.Y + n.Height}
}

func assertNoOverlap(t *testing.T, g Graph) {
	t.Helper()
	for i, a := range g.Nodes {
		for _, b := range g.Nodes[i+1:] {
			if nodeBox(a).overlaps(nodeBox(b)) {
				t.Fatalf("%s %+v overlaps %s %+v", a.Name, a.Position, b.Name, b.Position)
			}
		}
	}
}

// assertNotesFrame checks that every note with steps holds all of them, no
// other step, and no other separate note.
func assertNotesFrame(t *testing.T, g Graph) {
	t.Helper()
	for i, n := range g.Notes {
		set := map[string]bool{}
		for _, id := range n.Around {
			set[id] = true
		}
		nb := noteBox(n)
		for _, nd := range g.Nodes {
			b := nodeBox(nd)
			inside := b.x0 >= nb.x0 && b.y0 >= nb.y0+noteTitle && b.x1 <= nb.x1 && b.y1 <= nb.y1
			if set[nd.ID] && !inside {
				t.Fatalf("note %q does not hold %s: note %+v step %+v", n.Text, nd.Name, nb, b)
			}
			if !set[nd.ID] && b.overlaps(nb) {
				t.Fatalf("note %q covers %s, which it does not frame", n.Text, nd.Name)
			}
		}
		for _, o := range g.Notes[i+1:] {
			if noteBox(o).overlaps(nb) {
				t.Fatalf("notes %q and %q overlap", n.Text, o.Text)
			}
		}
	}
}

func chain(n int) []PatchOp {
	ops := []PatchOp{{Op: "add_node", Type: "trigger.manual", Name: "S0"}}
	for i := 1; i < n; i++ {
		ops = append(ops,
			PatchOp{Op: "add_node", Type: "core.set", Name: fmt.Sprintf("S%d", i)},
			PatchOp{Op: "connect", Source: fmt.Sprintf("S%d", i-1), Target: fmt.Sprintf("S%d", i)})
	}
	return ops
}

func bounds(g Graph) box {
	b := nodeBox(g.Nodes[0])
	for _, n := range g.Nodes {
		b = b.union(nodeBox(n))
	}
	for _, n := range g.Notes {
		b = b.union(noteBox(n))
	}
	return b
}

func TestLayoutWrapsLongChain(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, chain(16))
	if err != nil {
		t.Fatal(err)
	}
	assertNoOverlap(t, g)
	b := bounds(g)
	aspect := (b.x1 - b.x0) / (b.y1 - b.y0)
	if aspect < 1 || aspect > 2.6 {
		t.Fatalf("aspect %.2f (%+v)", aspect, b)
	}
	rows := map[float64]bool{}
	for _, n := range g.Nodes {
		rows[n.Position.Y] = true
	}
	if len(rows) < 3 {
		t.Fatalf("a 16-step chain should wrap into rows, got %d", len(rows))
	}
	// Rows read left to right: each step is to the right of the one before,
	// or starts a lower row.
	for i := 1; i < 16; i++ {
		a, z := g.Node(fmt.Sprintf("S%d", i-1)).Position, g.Node(fmt.Sprintf("S%d", i)).Position
		if !(z.X > a.X && z.Y == a.Y) && !(z.Y > a.Y && z.X == 0) {
			t.Fatalf("S%d %+v does not follow S%d %+v", i, z, i-1, a)
		}
	}
	// A short chain stays in one row.
	g, _, _ = ApplyPatch(Graph{}, chain(4))
	for _, n := range g.Nodes {
		if n.Position.Y != g.Nodes[0].Position.Y {
			t.Fatalf("short chain wrapped: %+v", g.Nodes)
		}
	}
}

func TestLayoutStacksBranches(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, []PatchOp{
		{Op: "add_node", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", Type: "core.if", Name: "Check"},
		{Op: "add_node", Type: "core.set", Name: "No"},
		{Op: "add_node", Type: "core.set", Name: "Yes"},
		{Op: "add_node", Type: "core.set", Name: "Join"},
		{Op: "connect", Source: "Start", Target: "Check"},
		{Op: "connect", Source: "Check", SourcePort: "false", Target: "No"},
		{Op: "connect", Source: "Check", SourcePort: "true", Target: "Yes"},
		{Op: "connect", Source: "Yes", Target: "Join"},
		{Op: "connect", Source: "No", Target: "Join"},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNoOverlap(t, g)
	check, yes, no, join := g.Node("Check").Position, g.Node("Yes").Position, g.Node("No").Position, g.Node("Join").Position
	if yes.X != no.X || yes.X <= check.X || join.X <= yes.X {
		t.Fatalf("layers: check %+v yes %+v no %+v join %+v", check, yes, no, join)
	}
	if !(yes.Y < no.Y) || no.Y-yes.Y > 2*LayoutRow {
		t.Fatalf("branches should stack, true above false: yes %+v no %+v", yes, no)
	}
	if !(check.Y > yes.Y && check.Y < no.Y) || !(join.Y > yes.Y && join.Y < no.Y) {
		t.Fatalf("the choice and the join sit between the branches: %+v %+v %+v %+v", check, yes, no, join)
	}
}

func TestLayoutCyclesAndLooseSteps(t *testing.T) {
	// Graphs with loops cannot be saved, but layout must still cope.
	g := Graph{}
	for _, id := range []string{"a", "b", "c", "d", "x", "y"} {
		g.Nodes = append(g.Nodes, Node{ID: id, Name: id, Type: "core.set", Position: Position{X: -1, Y: -1}})
	}
	for _, e := range [][2]string{{"a", "b"}, {"b", "c"}, {"c", "a"}, {"c", "d"}} {
		g.Edges = append(g.Edges, Edge{ID: e[0] + e[1], Source: e[0], Target: e[1], SourcePort: "main", TargetPort: "main"})
	}
	Arrange(&g)
	assertNoOverlap(t, g)
	if a, b, c := g.Node("a").Position, g.Node("b").Position, g.Node("c").Position; !(a.X < b.X && b.X < c.X) {
		t.Fatalf("loop not laid out in order: %+v %+v %+v", a, b, c)
	}
	// Only a loop, nothing starting it.
	g.Edges = append(g.Edges[:3:3], Edge{ID: "xy", Source: "x", Target: "y"}, Edge{ID: "yx", Source: "y", Target: "x"})
	Arrange(&g)
	assertNoOverlap(t, g)
}

func notedFlow() []PatchOp {
	ops := chain(10)
	ops = append(ops,
		PatchOp{Op: "add_node", Type: "core.set", Name: "Side"},
		PatchOp{Op: "connect", Source: "S2", Target: "Side"},
		PatchOp{Op: "connect", Source: "Side", Target: "S5"},
		PatchOp{Op: "add_note", Text: ptr("## Fetch and prepare"), Around: []string{"S1", "S2", "S3"}},
		PatchOp{Op: "add_note", Text: ptr("## Generate"), Around: []string{"S4", "S5", "S6"}},
		PatchOp{Op: "add_note", Text: ptr("## Publish"), Around: []string{"S7", "S8", "S9"}},
	)
	return ops
}

func TestLayoutNotesFrameTheirSteps(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, notedFlow())
	if err != nil {
		t.Fatal(err)
	}
	assertNoOverlap(t, g)
	assertNotesFrame(t, g)

	// Moving everything around and arranging again re-fits the notes.
	var ops []PatchOp
	for i, n := range g.Nodes {
		ops = append(ops, PatchOp{Op: "move_node", ID: n.ID, Position: &Position{X: float64(i * 37 % 500), Y: float64(i * 91 % 700)}})
	}
	g, _, err = ApplyPatch(g, append(ops, PatchOp{Op: "arrange"}))
	if err != nil {
		t.Fatal(err)
	}
	assertNoOverlap(t, g)
	assertNotesFrame(t, g)

	// A note around steps of different branches does not cover the step
	// between them.
	g, _, err = ApplyPatch(Graph{}, []PatchOp{
		{Op: "add_node", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", Type: "core.if", Name: "Check"},
		{Op: "add_node", Type: "core.set", Name: "A"},
		{Op: "add_node", Type: "core.set", Name: "B"},
		{Op: "add_node", Type: "core.set", Name: "C"},
		{Op: "connect", Source: "Start", Target: "Check"},
		{Op: "connect", Source: "Check", SourcePort: "true", Target: "A"},
		{Op: "connect", Source: "Check", SourcePort: "false", Target: "B"},
		{Op: "connect", Source: "Check", SourcePort: "false", Target: "C"},
		{Op: "add_note", Text: ptr("odd"), Around: []string{"A", "C"}},
		{Op: "add_note", Text: ptr("start"), Around: []string{"Start"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNoOverlap(t, g)
	assertNotesFrame(t, g)
}

func TestLayoutKeepsNotesAcrossEdits(t *testing.T) {
	g, res, err := ApplyPatch(Graph{}, notedFlow())
	if err != nil {
		t.Fatal(err)
	}
	id := res.CreatedNodeIDs[len(notedFlow())-3]
	g, _, err = ApplyPatch(g, []PatchOp{{Op: "remove_node", ID: "S2"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Note(id); len(n.Around) != 2 {
		t.Fatalf("removed step still framed: %+v", n.Around)
	}
	// A step added later without a position: the rest stays, and the note
	// it joins is fitted again.
	before := g.Node("S9").Position
	g, _, err = ApplyPatch(g, []PatchOp{
		{Op: "add_node", Type: "core.set", Name: "Extra"},
		{Op: "connect", Source: "S3", Target: "Extra"},
		{Op: "update_note", ID: id, Around: []string{"S1", "S3", "Extra"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if g.Node("S9").Position != before {
		t.Fatal("adding a step moved the others")
	}
	if n := g.Note(id); len(NoteSteps(&g, n)) < 3 {
		t.Fatalf("note not fitted around the new step: %+v", n)
	}
}

// A step put between two others makes room for itself, wherever the canvas
// starts, unless somebody placed steps or notes by hand.
func TestLayoutMakesRoomForAStepBetweenTwo(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, append(chain(4), PatchOp{Op: "add_note", Text: ptr("## Work"), Around: []string{"S2", "S3"}}))
	if err != nil {
		t.Fatal(err)
	}
	moveAll(&g, 500, 90)
	g.Notes = append(g.Notes, Note{ID: "free", Text: "free", Position: Position{X: 3000, Y: 3000}, Width: 200, Height: 100})
	between := []PatchOp{
		{Op: "disconnect", Source: "S1", Target: "S2"},
		{Op: "add_node", Type: "core.set", Name: "New"},
		{Op: "connect", Source: "S1", Target: "New"},
		{Op: "connect", Source: "New", Target: "S2"},
	}
	out, _, err := ApplyPatch(g, between)
	if err != nil {
		t.Fatal(err)
	}
	at := g.Node("S0").Position
	for i, name := range []string{"S0", "S1", "New", "S2", "S3"} {
		if p := out.Node(name).Position; p != (Position{X: at.X + float64(i)*LayoutColumn, Y: at.Y}) {
			t.Errorf("%s is at %+v, the line starts at %+v", name, p, at)
		}
	}
	assertNotesFrame(t, Graph{Nodes: out.Nodes, Edges: out.Edges, Notes: out.Notes[:1]})
	if out.Notes[1].Position != (Position{X: 3000, Y: 3000}) {
		t.Errorf("a note that frames nothing moved: %+v", out.Notes[1])
	}

	for name, byHand := range map[string]PatchOp{
		"a step": {Op: "move_node", ID: "S3", Position: &Position{X: 1900, Y: 400}},
		"a note": {Op: "update_note", ID: g.Notes[0].ID, Position: &Position{X: 0, Y: -400}},
	} {
		moved, _, err := ApplyPatch(g, []PatchOp{byHand})
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := ApplyPatch(moved, between)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range moved.Nodes {
			if p := out.Node(n.ID).Position; p != n.Position {
				t.Errorf("%s was placed by hand, and %s went from %+v to %+v", name, n.Name, n.Position, p)
			}
		}
	}
}

func TestLayoutOlderNotes(t *testing.T) {
	g, _, err := ApplyPatch(Graph{}, chain(3))
	if err != nil {
		t.Fatal(err)
	}
	// A note saved before notes remembered their steps, over S1 only, and a
	// free note away from everything.
	s1 := g.Node("S1").Position
	g.Notes = []Note{
		{ID: "old", Text: "old", Position: Position{X: s1.X - 20, Y: s1.Y - 80}, Width: 330, Height: 210},
		{ID: "free", Text: "free", Position: Position{X: 3000, Y: 3000}, Width: 200, Height: 100},
	}
	g, _, err = ApplyPatch(g, []PatchOp{{Op: "arrange"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Note("old"); len(n.Around) != 1 || n.Around[0] != g.Node("S1").ID {
		t.Fatalf("older note: %+v", n)
	}
	if n := g.Note("free"); n.Position != (Position{X: 3000, Y: 3000}) || n.Around != nil {
		t.Fatalf("free note moved: %+v", n)
	}
	assertNotesFrame(t, Graph{Nodes: g.Nodes, Notes: g.Notes[:1]})
}

func TestLayoutRandomGraphs(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for round := 0; round < 200; round++ {
		n := 2 + r.Intn(30)
		g := Graph{}
		for i := 0; i < n; i++ {
			g.Nodes = append(g.Nodes, Node{ID: fmt.Sprint(i), Name: fmt.Sprint(i), Type: "core.set", Position: Position{X: -1, Y: -1}})
		}
		for i := 1; i < n; i++ {
			if r.Intn(6) == 0 {
				continue // a loose part
			}
			from := r.Intn(i)
			port := []string{"main", "true", "false", "0", "1"}[r.Intn(5)]
			g.Edges = append(g.Edges, Edge{ID: fmt.Sprint("e", i), Source: fmt.Sprint(from), SourcePort: port, Target: fmt.Sprint(i)})
			if r.Intn(4) == 0 && i > 2 {
				g.Edges = append(g.Edges, Edge{ID: fmt.Sprint("f", i), Source: fmt.Sprint(r.Intn(i)), Target: fmt.Sprint(i)})
			}
		}
		// Notes around consecutive steps.
		for s := 0; s+3 < n; s += 4 + r.Intn(4) {
			g.Notes = append(g.Notes, Note{ID: fmt.Sprint("n", s), Around: []string{fmt.Sprint(s + 1), fmt.Sprint(s + 2)}})
		}
		Arrange(&g)
		assertNoOverlap(t, g)
	}
}
