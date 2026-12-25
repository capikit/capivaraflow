package domain

import (
	"fmt"
	"strings"
)

// PatchOp is one atomic change to a graph. Patches are produced by the UI and
// by the agent; both go through the same validation path.
type PatchOp struct {
	Op string `json:"op"` // add_node | update_node | remove_node | connect | disconnect | move_node | add_note | update_note | remove_note | arrange

	// add_node / update_node (another Type makes the step one of that kind,
	// with the connections it has)
	ID       string         `json:"id,omitempty"`
	Type     string         `json:"type,omitempty"`
	Name     string         `json:"name,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
	Position *Position      `json:"position,omitempty"`
	Disabled *bool          `json:"disabled,omitempty"`
	// What the step does when it fails: try again (0 to 4 more times), and
	// go on with the error as its output instead of stopping the run.
	RetryOnFail    *int             `json:"retryOnFail,omitempty"`
	ContinueOnFail *bool            `json:"continueOnFail,omitempty"`
	Notes          *string          `json:"notes,omitempty"`
	Credential     *string          `json:"credential,omitempty"`
	PinnedData     []map[string]any `json:"pinnedData,omitempty"`
	ReplaceParams  bool             `json:"replaceParams,omitempty"`

	// add_note / update_note (ID, Position also apply)
	Text   *string  `json:"text,omitempty"`
	Width  *float64 `json:"width,omitempty"`
	Height *float64 `json:"height,omitempty"`
	Color  *string  `json:"color,omitempty"`
	// Around sizes and places a note so it frames these nodes (ids or names);
	// the note remembers them, and the automatic layout keeps them together.
	Around []string `json:"around,omitempty"`

	// connect / disconnect. With no port, connect leaves from the main output
	// (or the only one the step has) and arrives at the first input with
	// nothing connected.
	Source     string `json:"source,omitempty"`
	SourcePort string `json:"sourcePort,omitempty"`
	Target     string `json:"target,omitempty"`
	TargetPort string `json:"targetPort,omitempty"`
}

// PatchResult reports what an applied patch created, keyed by op index.
type PatchResult struct {
	CreatedNodeIDs map[int]string `json:"createdNodeIds,omitempty"`

	links []link // the connections it asked for
}

// ApplyPatch applies ops to a copy of g and returns it. Nodes and edges may be
// referenced by id or by name. The result is validated as a whole. With ports
// (nodes.Registry.Ports) a connection is refused when no run would follow it.
func ApplyPatch(g Graph, ops []PatchOp, ports ...Ports) (Graph, PatchResult, error) {
	out := g.Clone()
	res := PatchResult{CreatedNodeIDs: map[int]string{}}
	for i, op := range ops {
		if err := applyOp(&out, op, i, &res); err != nil {
			return g, res, fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	for _, p := range ports {
		if err := out.settle(res.links, p); err != nil {
			return g, res, err
		}
	}
	if err := out.Validate(); err != nil {
		return g, res, err
	}
	out.nameRefs()
	arrange := false
	for _, op := range ops {
		arrange = arrange || op.Op == "arrange"
	}
	if arrange {
		Arrange(&out)
	} else {
		AutoLayout(&out, &g)
	}
	// Notes framing steps added in the same patch: frame them now that the
	// steps have a place.
	for i, op := range ops {
		if (op.Op == "add_note" || op.Op == "update_note") && len(op.Around) > 0 {
			id := op.ID
			if op.Op == "add_note" {
				id = res.CreatedNodeIDs[i]
			}
			if n := out.Note(id); n != nil {
				frameNodes(&out, n, op.Around)
			}
		}
	}
	return out, res, nil
}

func applyOp(g *Graph, op PatchOp, idx int, res *PatchResult) error {
	switch op.Op {
	case "add_node":
		if op.Type == "" {
			return Invalid("type", "required")
		}
		id := op.ID
		if id == "" || g.Node(id) != nil {
			id = NewID()[24:] // short, readable suffix of a UUIDv7
		}
		name := strings.TrimSpace(op.Name)
		if name == "" {
			name = op.Type
		}
		name = uniqueName(g, name)
		n := Node{ID: id, Type: op.Type, Name: name, Params: op.Params, Credential: deref(op.Credential), PinnedData: op.PinnedData}
		if n.Params == nil {
			n.Params = map[string]any{}
		}
		if op.Position != nil {
			n.Position = *op.Position
		} else {
			n.Position = Position{X: -1, Y: -1} // AutoLayout places it
		}
		if op.Notes != nil {
			n.Notes = *op.Notes
		}
		if op.Disabled != nil {
			n.Disabled = *op.Disabled
		}
		if op.RetryOnFail != nil {
			n.RetryOnFail = min(max(*op.RetryOnFail, 0), 4)
		}
		if op.ContinueOnFail != nil {
			n.ContinueOnFail = *op.ContinueOnFail
		}
		g.Nodes = append(g.Nodes, n)
		res.CreatedNodeIDs[idx] = id
	case "update_node":
		if op.ID == "" {
			if op.Source != "" || op.Target != "" {
				return Invalid("id", "update_node changes one node and needs its id; to link two nodes use op \"connect\" with source and target")
			}
			return Invalid("id", "update_node needs id: the id or name of the node to change")
		}
		n := g.Node(op.ID)
		if n == nil {
			return g.NoStep(op.ID)
		}
		if op.Type != "" && op.Type != n.Type {
			// Another kind of step in the same place: its settings and its
			// connection to a service were for the kind it was.
			n.Type, n.Params, n.Credential, n.PinnedData = op.Type, map[string]any{}, "", nil
		}
		if op.Name != "" && op.Name != n.Name {
			if other := g.Node(op.Name); other != nil && other.ID != n.ID {
				return Invalid("name", "another node already uses this name")
			}
			g.renameRefs(n.Name, op.Name)
			n.Name = op.Name
		}
		if op.Params != nil {
			if op.ReplaceParams || n.Params == nil {
				n.Params = map[string]any{}
			}
			for k, v := range op.Params {
				if v == nil {
					delete(n.Params, k)
				} else {
					n.Params[k] = v
				}
			}
		}
		if op.Position != nil {
			n.Position = *op.Position
		}
		if op.Disabled != nil {
			n.Disabled = *op.Disabled
		}
		if op.RetryOnFail != nil {
			n.RetryOnFail = min(max(*op.RetryOnFail, 0), 4)
		}
		if op.ContinueOnFail != nil {
			n.ContinueOnFail = *op.ContinueOnFail
		}
		if op.Notes != nil {
			n.Notes = *op.Notes
		}
		if op.Credential != nil {
			n.Credential = *op.Credential
		}
		if op.PinnedData != nil {
			if len(op.PinnedData) == 0 {
				n.PinnedData = nil
			} else {
				n.PinnedData = op.PinnedData
			}
		}
	case "move_node":
		n := g.Node(op.ID)
		if n == nil || op.Position == nil {
			return g.NoStep(op.ID)
		}
		n.Position = *op.Position
	case "remove_node":
		n := g.Node(op.ID)
		if n == nil {
			return g.NoStep(op.ID)
		}
		id := n.ID
		nodes := g.Nodes[:0]
		for _, x := range g.Nodes {
			if x.ID != id {
				nodes = append(nodes, x)
			}
		}
		g.Nodes = nodes
		for i := range g.Notes {
			g.Notes[i].Around = without(g.Notes[i].Around, id)
		}
		edges := g.Edges[:0]
		for _, e := range g.Edges {
			if e.Source != id && e.Target != id {
				edges = append(edges, e)
			}
		}
		g.Edges = edges
	case "connect":
		src, dst := g.Node(op.Source), g.Node(op.Target)
		if src == nil {
			return g.NoStep(op.Source)
		}
		if dst == nil {
			return g.NoStep(op.Target)
		}
		e := Edge{Source: src.ID, SourcePort: orDefault(op.SourcePort, "main"), Target: dst.ID, TargetPort: orDefault(op.TargetPort, "main")}
		e.ID = edgeID(e)
		made := link{op: idx, edge: e.ID, anyOut: op.SourcePort == "", anyInp: op.TargetPort == ""}
		for _, x := range g.Edges {
			if edgeID(x) == e.ID { // idempotent
				made.edge = x.ID
				res.links = append(res.links, made)
				return nil
			}
		}
		g.Edges = append(g.Edges, e)
		res.links = append(res.links, made)
	case "disconnect":
		src, dst := g.Node(op.Source), g.Node(op.Target)
		if src == nil {
			return g.NoStep(op.Source)
		}
		if dst == nil {
			return g.NoStep(op.Target)
		}
		edges := g.Edges[:0]
		for _, e := range g.Edges {
			match := e.Source == src.ID && e.Target == dst.ID &&
				(op.SourcePort == "" || e.SourcePort == op.SourcePort) &&
				(op.TargetPort == "" || e.TargetPort == op.TargetPort)
			if !match {
				edges = append(edges, e)
			}
		}
		g.Edges = edges
	case "add_note":
		id := op.ID
		if id == "" || g.Note(id) != nil {
			id = "note-" + NewID()[28:]
		}
		n := Note{ID: id, Width: 320, Height: 160, Around: stepIDs(g, op.Around)}
		if !frameNodes(g, &n, op.Around) {
			if op.Position != nil {
				n.Position = *op.Position
			} else {
				n.Position = notePlace(g)
			}
		}
		if err := setNote(&n, op); err != nil {
			return err
		}
		g.Notes = append(g.Notes, n)
		res.CreatedNodeIDs[idx] = id
	case "update_note":
		n := g.Note(op.ID)
		if n == nil {
			return fmt.Errorf("%w: note %q", ErrNotFound, op.ID)
		}
		if op.Position != nil {
			n.Position = *op.Position
		}
		if len(op.Around) > 0 {
			n.Around = stepIDs(g, op.Around)
		}
		frameNodes(g, n, op.Around)
		if err := setNote(n, op); err != nil {
			return err
		}
		// Resized by hand: it now frames the steps lying wholly on it.
		if len(op.Around) == 0 && len(n.Around) > 0 && (op.Width != nil || op.Height != nil) {
			n.Around = NoteSteps(g, n)
		}
	case "remove_note":
		if g.Note(op.ID) == nil {
			return fmt.Errorf("%w: note %q", ErrNotFound, op.ID)
		}
		notes := g.Notes[:0]
		for _, n := range g.Notes {
			if n.ID != op.ID {
				notes = append(notes, n)
			}
		}
		g.Notes = notes
	case "arrange":
		// Lays the whole graph out; positioned after validation, in ApplyPatch.
	default:
		return Invalid("op", "unknown operation")
	}
	return nil
}

// NoStep says that there is no step with a name or id, and which there are.
func (g *Graph) NoStep(ref string) error {
	if len(g.Nodes) == 0 {
		return fmt.Errorf("%w: step %q (the workflow has no steps yet)", ErrNotFound, ref)
	}
	list := make([]string, 0, len(g.Nodes))
	for i, n := range g.Nodes {
		if i == 30 {
			list = append(list, "…")
			break
		}
		if n.ID == n.Name {
			list = append(list, n.ID)
		} else {
			list = append(list, fmt.Sprintf("%s %q", n.ID, n.Name))
		}
	}
	return fmt.Errorf("%w: step %q (the steps are: %s)", ErrNotFound, ref, strings.Join(list, ", "))
}

func setNote(n *Note, op PatchOp) error {
	if op.Text != nil {
		if len(*op.Text) > 20000 {
			return Invalid("text", "a note holds at most 20000 characters")
		}
		n.Text = *op.Text
	}
	if op.Width != nil {
		n.Width = *op.Width
	}
	if op.Height != nil {
		n.Height = *op.Height
	}
	n.Width, n.Height = clamp(n.Width, 160, 6000), clamp(n.Height, 80, 6000)
	if op.Color != nil {
		c := *op.Color
		if c == "yellow" {
			c = ""
		}
		if c != "" && !contains(NoteColors, c) {
			return Invalid("color", "use one of "+strings.Join(NoteColors, ", "))
		}
		n.Color = c
	}
	return nil
}

// frameNodes sizes and places n so it frames the named nodes, with room for
// a title above them. It reports whether any of them was found.
func frameNodes(g *Graph, n *Note, refs []string) bool {
	found := false
	var minX, minY, maxX, maxY float64
	for _, ref := range refs {
		nd := g.Node(ref)
		if nd == nil || nd.Position.Auto() {
			continue
		}
		p := nd.Position
		if !found {
			minX, minY, maxX, maxY = p.X, p.Y, p.X+nodeW, p.Y+nodeH
			found = true
			continue
		}
		minX, minY = min(minX, p.X), min(minY, p.Y)
		maxX, maxY = max(maxX, p.X+nodeW), max(maxY, p.Y+nodeH)
	}
	if !found {
		return false
	}
	n.Position = Position{X: minX - notePadX, Y: minY - notePadY - noteTitle}
	n.Width, n.Height = maxX-minX+2*notePadX, maxY-minY+2*notePadY+noteTitle
	return true
}

// notePlace puts a new note above the top-left corner of the workflow.
func notePlace(g *Graph) Position {
	if len(g.Nodes) == 0 {
		return Position{X: 0, Y: -220}
	}
	minX, minY := g.Nodes[0].Position.X, g.Nodes[0].Position.Y
	for _, nd := range g.Nodes {
		if nd.Position.Auto() {
			continue
		}
		minX, minY = min(minX, nd.Position.X), min(minY, nd.Position.Y)
	}
	return Position{X: minX, Y: minY - 220}
}

// stepIDs resolves step references (ids or names) to ids, dropping unknown ones.
func stepIDs(g *Graph, refs []string) []string {
	var ids []string
	for _, ref := range refs {
		if nd := g.Node(ref); nd != nil && !contains(ids, nd.ID) {
			ids = append(ids, nd.ID)
		}
	}
	return ids
}

func without(list []string, s string) []string {
	out := list[:0]
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func clamp(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func uniqueName(g *Graph, base string) string {
	name := base
	for i := 2; g.Node(name) != nil; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Auto reports whether the position is the "place automatically" sentinel.
func (p Position) Auto() bool { return p.X == -1 && p.Y == -1 }

// FrameNote sizes and places n around the named steps (ids or names).
func FrameNote(g *Graph, n *Note, refs []string) bool { return frameNodes(g, n, refs) }
