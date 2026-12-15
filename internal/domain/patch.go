package domain

import (
	"fmt"
	"strings"
)

// PatchOp is one atomic change to a graph. Patches are produced by the UI and
// by the agent; both go through the same validation path.
type PatchOp struct {
	Op string `json:"op"` // add_node | update_node | remove_node | connect | disconnect | move_node | add_note | update_note | remove_note

	// add_node / update_node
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
	// Around sizes and places a note so it frames these nodes (ids or names).
	Around []string `json:"around,omitempty"`

	// connect / disconnect
	Source     string `json:"source,omitempty"`
	SourcePort string `json:"sourcePort,omitempty"`
	Target     string `json:"target,omitempty"`
	TargetPort string `json:"targetPort,omitempty"`
}

// PatchResult reports what an applied patch created, keyed by op index.
type PatchResult struct {
	CreatedNodeIDs map[int]string `json:"createdNodeIds,omitempty"`
}

// ApplyPatch applies ops to a copy of g and returns it. Nodes and edges may be
// referenced by id or by name. The result is validated as a whole.
func ApplyPatch(g Graph, ops []PatchOp) (Graph, PatchResult, error) {
	out := g.Clone()
	res := PatchResult{CreatedNodeIDs: map[int]string{}}
	for i, op := range ops {
		if err := applyOp(&out, op, i, &res); err != nil {
			return g, res, fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	if err := out.Validate(); err != nil {
		return g, res, err
	}
	AutoLayout(&out)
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
			return fmt.Errorf("%w: node %q", ErrNotFound, op.ID)
		}
		if op.Name != "" && op.Name != n.Name {
			if other := g.Node(op.Name); other != nil && other.ID != n.ID {
				return Invalid("name", "another node already uses this name")
			}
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
			return fmt.Errorf("%w: node %q", ErrNotFound, op.ID)
		}
		n.Position = *op.Position
	case "remove_node":
		n := g.Node(op.ID)
		if n == nil {
			return fmt.Errorf("%w: node %q", ErrNotFound, op.ID)
		}
		id := n.ID
		nodes := g.Nodes[:0]
		for _, x := range g.Nodes {
			if x.ID != id {
				nodes = append(nodes, x)
			}
		}
		g.Nodes = nodes
		edges := g.Edges[:0]
		for _, e := range g.Edges {
			if e.Source != id && e.Target != id {
				edges = append(edges, e)
			}
		}
		g.Edges = edges
	case "connect":
		src, dst := g.Node(op.Source), g.Node(op.Target)
		if src == nil || dst == nil {
			return fmt.Errorf("%w: source or target node", ErrNotFound)
		}
		sp, tp := orDefault(op.SourcePort, "main"), orDefault(op.TargetPort, "main")
		for _, e := range g.Edges {
			if e.Source == src.ID && e.Target == dst.ID && e.SourcePort == sp && e.TargetPort == tp {
				return nil // idempotent
			}
		}
		g.Edges = append(g.Edges, Edge{
			ID: src.ID + ":" + sp + "->" + dst.ID + ":" + tp, Source: src.ID, SourcePort: sp, Target: dst.ID, TargetPort: tp,
		})
	case "disconnect":
		src, dst := g.Node(op.Source), g.Node(op.Target)
		if src == nil || dst == nil {
			return fmt.Errorf("%w: source or target node", ErrNotFound)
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
		n := Note{ID: id, Width: 320, Height: 160}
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
		frameNodes(g, n, op.Around)
		return setNote(n, op)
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
	default:
		return Invalid("op", "unknown operation")
	}
	return nil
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

// Node size on the canvas, for framing notes around steps.
const nodeW, nodeH = 280.0, 104.0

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
	const padX, padY, title = 28.0, 36.0, 64.0
	n.Position = Position{X: minX - padX, Y: minY - padY - title}
	n.Width, n.Height = maxX-minX+2*padX, maxY-minY+2*padY+title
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

// AutoLayout places nodes that have no position (X<0) using a layered layout:
// column = longest path from a root, row = order inside the column.
func AutoLayout(g *Graph) {
	order, err := g.TopoOrder()
	if err != nil {
		return
	}
	depth := map[string]int{}
	for _, id := range order {
		for _, e := range g.Outgoing(id) {
			if depth[id]+1 > depth[e.Target] {
				depth[e.Target] = depth[id] + 1
			}
		}
	}
	// The flow runs left to right: depth grows rightwards, siblings stack downwards.
	occupied := map[int]int{}
	for _, n := range g.Nodes {
		if !n.Position.Auto() {
			occupied[depth[n.ID]]++
		}
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if !n.Position.Auto() {
			continue
		}
		d := depth[n.ID]
		// Prefer to sit to the right of the parent when there is one.
		if in := g.Incoming(n.ID); len(in) > 0 {
			if p := g.Node(in[0].Source); p != nil && !p.Position.Auto() {
				siblings := 0
				for _, e := range g.Outgoing(p.ID) {
					if e.Target == n.ID {
						break
					}
					siblings++
				}
				n.Position = Position{X: p.Position.X + LayoutColumn, Y: p.Position.Y + float64(siblings)*LayoutRow}
				for overlaps(g, n) {
					n.Position.Y += LayoutRow
				}
				continue
			}
		}
		n.Position = Position{X: float64(d) * LayoutColumn, Y: float64(occupied[d]) * LayoutRow}
		occupied[d]++
		for overlaps(g, n) {
			n.Position.Y += LayoutRow
		}
	}
}

// Canvas grid of the automatic layout: one column per step of depth, one row
// per sibling. Nodes are 280 px wide and about 100 px tall.
const (
	LayoutColumn = 380.0
	LayoutRow    = 150.0
)

func overlaps(g *Graph, n *Node) bool {
	for i := range g.Nodes {
		o := &g.Nodes[i]
		if o.ID == n.ID || o.Position.Auto() {
			continue
		}
		if abs(o.Position.X-n.Position.X) < 300 && abs(o.Position.Y-n.Position.Y) < 100 {
			return true
		}
	}
	return false
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// Auto reports whether the position is the "place automatically" sentinel.
func (p Position) Auto() bool { return p.X == -1 && p.Y == -1 }

// FrameNote sizes and places n around the named steps (ids or names).
func FrameNote(g *Graph, n *Note, refs []string) bool { return frameNodes(g, n, refs) }
