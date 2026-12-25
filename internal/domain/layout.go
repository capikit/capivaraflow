package domain

import (
	"math"
	"sort"
	"strconv"
)

// Automatic layout of a workflow on the canvas. One implementation serves
// every way in: the "arrange" patch op (the editor's Arrange button), steps
// added without a position (the assistant, YAML files) and notes framing
// steps.
//
// The flow runs left to right in layers (Sugiyama style):
//
//  1. loops are broken by a depth-first search (back edges are ignored for
//     layering), and each step's layer is its longest path from a trigger;
//  2. edges longer than one layer get placeholder slots, and the steps of
//     each layer are ordered by the barycenter of their neighbours over a few
//     sweeps, keeping the order with the fewest crossings; the steps a note
//     frames stay next to each other;
//  3. each step sits at the mean height of what feeds it, shifted by the
//     output it comes from, so the outputs of a branch stack in order;
//  4. a flow much wider than tall is wrapped into rows of layers, cut where
//     few edges cross, so it fits a screen at about 16:10;
//  5. notes are kept clear of steps they do not frame, and re-fitted to the
//     steps they frame.

// Canvas grid of the automatic layout: one column per layer, one row per
// step of a layer. Steps are 280 px wide and about 104 px tall.
const (
	LayoutColumn = 380.0
	LayoutRow    = 150.0
)

const (
	nodeW, nodeH  = 280.0, 104.0 // size of a step on the canvas
	layoutGap     = 120.0        // between wrapped rows and separate parts
	layoutMargin  = 24.0         // free space kept around a note
	layoutAspect  = 1.6          // the shape aimed at when wrapping
	layoutWrapAt  = 2.4          // wrap only when wider than this
	layoutWrapW   = 2400.0       // and wider than a screen shows at a readable zoom
	layoutMinRow  = 3            // layers in a wrapped row, at least
	notePadX      = 28.0         // note frame around its steps
	notePadY      = 36.0
	noteTitle     = 64.0 // room for the note's text above its steps
	layoutSweeps  = 12
	layoutMaxRows = 10
)

// Arrange lays the whole graph out and re-fits the notes that frame steps.
func Arrange(g *Graph) {
	if len(g.Nodes) == 0 {
		return
	}
	for i := range g.Notes {
		if len(g.Notes[i].Around) == 0 {
			// Notes saved before notes kept their steps: the steps wholly on them.
			g.Notes[i].Around = NoteSteps(g, &g.Notes[i])
		}
	}
	lg := newLayoutGraph(g)
	pos := make([]Position, len(g.Nodes))
	y, widest := 0.0, 0.0
	var loose []int
	for _, comp := range lg.components() {
		v := comp[0]
		if len(comp) == 1 && len(lg.succ[v])+len(lg.pred[v]) == 0 && lg.group[v] < 0 {
			loose = append(loose, v)
			continue
		}
		local, b := lg.layoutPart(comp)
		for _, v := range comp {
			pos[v] = Position{X: local[v].X - b.x0, Y: local[v].Y - b.y0 + y}
		}
		y += b.y1 - b.y0 + layoutGap
		widest = max(widest, b.x1-b.x0)
	}
	// Steps linked to nothing: a grid below the rest.
	if len(loose) > 0 {
		cols := min(len(loose), max(3, int((widest+LayoutColumn-nodeW)/LayoutColumn)))
		for i, v := range loose {
			pos[v] = Position{X: float64(i%cols) * LayoutColumn, Y: y + float64(i/cols)*LayoutRow}
		}
	}
	for i := range g.Nodes {
		g.Nodes[i].Position = Position{X: math.Round(pos[i].X), Y: math.Round(pos[i].Y)}
	}
	for i := range g.Notes {
		if len(g.Notes[i].Around) > 0 {
			frameNodes(g, &g.Notes[i], g.Notes[i].Around)
		}
	}
}

// NoteSteps returns the ids of the steps lying wholly on a note.
func NoteSteps(g *Graph, n *Note) []string {
	var ids []string
	for _, nd := range g.Nodes {
		p := nd.Position
		if nd.Position.Auto() {
			continue
		}
		if p.X >= n.Position.X && p.Y >= n.Position.Y && p.X+260 <= n.Position.X+n.Width && p.Y+72 <= n.Position.Y+n.Height {
			ids = append(ids, nd.ID)
		}
	}
	return ids
}

type box struct{ x0, y0, x1, y1 float64 }

func (a box) overlaps(b box) bool { return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1 }

func (a box) union(b box) box {
	return box{min(a.x0, b.x0), min(a.y0, b.y0), max(a.x1, b.x1), max(a.y1, b.y1)}
}

// arc is an edge seen from one end: the other end, and the output it leaves
// from (its order among the source's used outputs, and how many there are).
type arc struct {
	to         int
	port, nOut int
}

type layoutGraph struct {
	g          *Graph
	succ, pred [][]arc
	// group is the smallest note framing each step (-1: none); members are
	// the steps of each note.
	group   []int
	members []map[int]bool
}

func newLayoutGraph(g *Graph) *layoutGraph {
	n := len(g.Nodes)
	lg := &layoutGraph{g: g, succ: make([][]arc, n), pred: make([][]arc, n), group: make([]int, n)}
	idx := make(map[string]int, n)
	for i, nd := range g.Nodes {
		idx[nd.ID] = i
	}
	ports := make([][]string, n)
	type link struct {
		u, v int
		port string
	}
	var links []link
	for _, e := range g.Edges {
		u, ok1 := idx[e.Source]
		v, ok2 := idx[e.Target]
		if !ok1 || !ok2 || u == v {
			continue
		}
		p := orDefault(e.SourcePort, "main")
		if !contains(ports[u], p) {
			ports[u] = append(ports[u], p)
		}
		links = append(links, link{u, v, p})
	}
	for u := range ports {
		sortPorts(ports[u])
	}
	for _, l := range links {
		k := 0
		for i, p := range ports[l.u] {
			if p == l.port {
				k = i
			}
		}
		lg.succ[l.u] = append(lg.succ[l.u], arc{to: l.v, port: k, nOut: len(ports[l.u])})
		lg.pred[l.v] = append(lg.pred[l.v], arc{to: l.u, port: k, nOut: len(ports[l.u])})
	}
	for i := range lg.group {
		lg.group[i] = -1
	}
	lg.members = make([]map[int]bool, len(g.Notes))
	for ni, note := range g.Notes {
		set := map[int]bool{}
		for _, ref := range note.Around {
			if nd := g.Node(ref); nd != nil {
				set[idx[nd.ID]] = true
			}
		}
		lg.members[ni] = set
	}
	// Smaller notes first, so a step inside nested notes belongs to the inner one.
	order := make([]int, len(g.Notes))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return len(lg.members[order[a]]) < len(lg.members[order[b]]) })
	for _, ni := range order {
		for v := range lg.members[ni] {
			if lg.group[v] < 0 {
				lg.group[v] = ni
			}
		}
	}
	return lg
}

// sortPorts orders a step's outputs the way they are usually drawn: numbered
// outputs by number, the first answer of a choice ("true", "approved") before
// the others, and the fallback or error output last.
func sortPorts(ports []string) {
	rank := func(p string) float64 {
		if n, err := strconv.Atoi(p); err == nil {
			return float64(n)
		}
		switch p {
		case "main", "true", "approved", "done":
			return -2
		case "false", "rejected", "batch":
			return -1
		case "fallback", "timeout", "invalid", "error":
			return 1e6
		}
		return 1e5
	}
	sort.SliceStable(ports, func(a, b int) bool { return rank(ports[a]) < rank(ports[b]) })
}

// components splits the graph into parts linked by edges or framed by the
// same note, in the order of their first step.
func (lg *layoutGraph) components() [][]int {
	n := len(lg.succ)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	join := func(a, b int) {
		if ra, rb := find(a), find(b); ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	for u, arcs := range lg.succ {
		for _, a := range arcs {
			join(u, a.to)
		}
	}
	for _, set := range lg.members {
		first := -1
		for v := range set {
			if first < 0 {
				first = v
			} else {
				join(first, v)
			}
		}
	}
	at := map[int]int{}
	var out [][]int
	for v := 0; v < n; v++ {
		r := find(v)
		k, ok := at[r]
		if !ok {
			k = len(out)
			at[r] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], v)
	}
	return out
}

// item is a slot in a layer: a step, or a placeholder of a long edge.
type item struct {
	node, layer, group int
	pred, succ         []iarc
}

type iarc struct {
	to   int
	bias float64 // a later output sorts lower
}

// part is one connected part being laid out.
type part struct {
	lg     *layoutGraph
	nodes  []int
	layer  map[int]int
	fwd    func(u, v int) bool
	items  []item
	layers [][]int // item indexes per layer, in order
}

// layoutPart lays out one connected part; positions are relative.
func (lg *layoutGraph) layoutPart(nodes []int) (map[int]Position, box) {
	p := &part{lg: lg, nodes: nodes}
	p.assignLayers()
	p.buildItems()
	p.order()
	L := len(p.layers)
	best, bestBox := p.place([]int{0})
	if w, h := bestBox.x1-bestBox.x0, bestBox.y1-bestBox.y0; w/h > layoutWrapAt && w > layoutWrapW {
		bestScore := math.Inf(1)
		for k := 1; k <= min(L/layoutMinRow, layoutMaxRows); k++ {
			pos, b := p.place(p.cuts(k))
			aspect := (b.x1 - b.x0) / (b.y1 - b.y0)
			score := math.Abs(math.Log(aspect/layoutAspect)) + 0.04*float64(k-1)
			if score < bestScore {
				best, bestBox, bestScore = pos, b, score
			}
		}
	}
	return best, bestBox
}

// assignLayers breaks loops and gives each step its longest path from a
// step nothing leads into.
func (p *part) assignLayers() {
	lg := p.lg
	back := map[[2]int]bool{}
	state := map[int]int{} // 0 unseen, 1 on the path, 2 done
	var dfs func(v int)
	dfs = func(v int) {
		state[v] = 1
		for _, a := range lg.succ[v] {
			switch state[a.to] {
			case 0:
				dfs(a.to)
			case 1:
				back[[2]int{v, a.to}] = true
			}
		}
		state[v] = 2
	}
	for _, v := range p.nodes {
		if len(lg.pred[v]) == 0 && state[v] == 0 {
			dfs(v)
		}
	}
	for _, v := range p.nodes {
		if state[v] == 0 {
			dfs(v)
		}
	}
	p.fwd = func(u, v int) bool { return !back[[2]int{u, v}] }

	indeg := map[int]int{}
	for _, v := range p.nodes {
		for _, a := range lg.succ[v] {
			if p.fwd(v, a.to) {
				indeg[a.to]++
			}
		}
	}
	p.layer = map[int]int{}
	var queue, topo []int
	for _, v := range p.nodes {
		if indeg[v] == 0 {
			queue = append(queue, v)
		}
	}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		topo = append(topo, v)
		for _, a := range lg.succ[v] {
			if !p.fwd(v, a.to) {
				continue
			}
			p.layer[a.to] = max(p.layer[a.to], p.layer[v]+1)
			if indeg[a.to]--; indeg[a.to] == 0 {
				queue = append(queue, a.to)
			}
		}
	}
	// A step nothing leads into sits just before the first step it feeds
	// (a second trigger joining late does not hang at the far left).
	for i := len(topo) - 1; i >= 0; i-- {
		v := topo[i]
		if p.hasFwdPred(v) {
			continue
		}
		first := math.MaxInt
		for _, a := range lg.succ[v] {
			if p.fwd(v, a.to) {
				first = min(first, p.layer[a.to])
			}
		}
		if first != math.MaxInt {
			p.layer[v] = first - 1
		}
	}
	lo := math.MaxInt
	for _, v := range p.nodes {
		lo = min(lo, p.layer[v])
	}
	for _, v := range p.nodes {
		p.layer[v] -= lo
	}
}

func (p *part) hasFwdPred(v int) bool {
	for _, a := range p.lg.pred[v] {
		if p.fwd(a.to, v) {
			return true
		}
	}
	return false
}

// buildItems makes the slots: one per step, plus placeholders along edges
// that span several layers.
func (p *part) buildItems() {
	lg := p.lg
	itemOf := map[int]int{}
	L := 0
	for _, v := range p.nodes {
		itemOf[v] = len(p.items)
		p.items = append(p.items, item{node: v, layer: p.layer[v], group: lg.group[v]})
		L = max(L, p.layer[v]+1)
	}
	link := func(a, b int, bias float64) {
		p.items[a].succ = append(p.items[a].succ, iarc{to: b, bias: bias})
		p.items[b].pred = append(p.items[b].pred, iarc{to: a, bias: bias})
	}
	for _, v := range p.nodes {
		for _, a := range lg.succ[v] {
			if !p.fwd(v, a.to) {
				continue
			}
			from, bias := itemOf[v], 0.9*float64(a.port)/float64(max(a.nOut, 1))
			for l := p.layer[v] + 1; l < p.layer[a.to]; l++ {
				d := len(p.items)
				p.items = append(p.items, item{node: -1, layer: l, group: -1})
				link(from, d, bias)
				from, bias = d, 0
			}
			link(from, itemOf[a.to], bias)
		}
	}
	p.layers = make([][]int, L)
	// First order: depth-first from the triggers, outputs in order.
	seen := make([]bool, len(p.items))
	var visit func(i int)
	visit = func(i int) {
		if seen[i] {
			return
		}
		seen[i] = true
		it := &p.items[i]
		p.layers[it.layer] = append(p.layers[it.layer], i)
		next := append([]iarc(nil), it.succ...)
		sort.SliceStable(next, func(a, b int) bool { return next[a].bias < next[b].bias })
		for _, a := range next {
			visit(a.to)
		}
	}
	for i := range p.items {
		if len(p.items[i].pred) == 0 {
			visit(i)
		}
	}
	for i := range p.items {
		visit(i)
	}
}

// order reduces crossings with barycenter sweeps down and up the layers.
func (p *part) order() {
	pos := make([]float64, len(p.items))
	setPos := func() {
		for _, layer := range p.layers {
			for k, i := range layer {
				pos[i] = float64(k)
			}
		}
	}
	setPos()
	for l := range p.layers {
		p.sortLayer(l, pos, false, true)
	}
	setPos()
	copyLayers := func() [][]int {
		out := make([][]int, len(p.layers))
		for l := range p.layers {
			out[l] = append([]int(nil), p.layers[l]...)
		}
		return out
	}
	best, bestC := copyLayers(), p.crossings(pos)
	for it := 0; it < layoutSweeps && bestC > 0; it++ {
		if it%2 == 0 {
			for l := 1; l < len(p.layers); l++ {
				p.sortLayer(l, pos, true, false)
				setPos()
			}
		} else {
			for l := len(p.layers) - 2; l >= 0; l-- {
				p.sortLayer(l, pos, false, false)
				setPos()
			}
		}
		if c := p.crossings(pos); c < bestC {
			best, bestC = copyLayers(), c
		}
	}
	p.layers = best
}

// sortLayer orders layer l by the barycenter of the items before it (down)
// or after it (up), keeping the steps of a note together. With keep the
// current order is the barycenter (only notes' steps are gathered).
func (p *part) sortLayer(l int, pos []float64, down, keep bool) {
	layer := p.layers[l]
	bary := map[int]float64{}
	for _, i := range layer {
		it := p.items[i]
		arcs := it.succ
		if down {
			arcs = it.pred
		}
		if keep || len(arcs) == 0 {
			bary[i] = pos[i]
			continue
		}
		s := 0.0
		for _, a := range arcs {
			if down {
				s += pos[a.to] + a.bias
			} else {
				s += pos[a.to] - a.bias
			}
		}
		bary[i] = s / float64(len(arcs))
	}
	// A note's steps sort as one unit, at the mean of their barycenters.
	sum, cnt := map[int]float64{}, map[int]int{}
	for _, i := range layer {
		if g := p.items[i].group; g >= 0 {
			sum[g] += bary[i]
			cnt[g]++
		}
	}
	key := func(i int) (float64, int) {
		if g := p.items[i].group; g >= 0 {
			return sum[g] / float64(cnt[g]), len(p.items) + g
		}
		return bary[i], i
	}
	sort.SliceStable(layer, func(a, b int) bool {
		ka, ua := key(layer[a])
		kb, ub := key(layer[b])
		if ka != kb {
			return ka < kb
		}
		if ua != ub {
			return ua < ub
		}
		return bary[layer[a]] < bary[layer[b]]
	})
}

func (p *part) crossings(pos []float64) int {
	total := 0
	for l := 0; l+1 < len(p.layers); l++ {
		var pairs [][2]float64
		for _, i := range p.layers[l] {
			for _, a := range p.items[i].succ {
				pairs = append(pairs, [2]float64{pos[i], pos[a.to]})
			}
		}
		for a := 0; a < len(pairs); a++ {
			for b := a + 1; b < len(pairs); b++ {
				if (pairs[a][0]-pairs[b][0])*(pairs[a][1]-pairs[b][1]) < 0 {
					total++
				}
			}
		}
	}
	return total
}

// cuts splits the layers into k rows: the first layer of each row, cut near
// equal lengths where few edges cross and no note is split.
func (p *part) cuts(k int) []int {
	L := len(p.layers)
	starts := []int{0}
	for b := 1; b < k; b++ {
		ideal := int(math.Round(float64(b*L) / float64(k)))
		lo := max(starts[len(starts)-1]+layoutMinRow, ideal-2)
		hi := min(L-layoutMinRow*(k-b), ideal+2)
		if lo > hi {
			starts = append(starts, max(starts[len(starts)-1]+1, min(ideal, L-1)))
			continue
		}
		best, bestCost := lo, math.Inf(1)
		for c := lo; c <= hi; c++ {
			cost := float64(p.crossingAt(c)) + 3*float64(p.notesSplitAt(c)) + 0.75*math.Abs(float64(c-ideal))
			if cost < bestCost {
				best, bestCost = c, cost
			}
		}
		starts = append(starts, best)
	}
	return starts
}

func (p *part) crossingAt(c int) int {
	n := 0
	for _, i := range p.layers[c-1] {
		n += len(p.items[i].succ)
	}
	return n
}

func (p *part) notesSplitAt(c int) int {
	n := 0
	for _, set := range p.lg.members {
		before, after := false, false
		for v := range set {
			if l, ok := p.layer[v]; ok {
				before = before || l < c
				after = after || l >= c
			}
		}
		if before && after {
			n++
		}
	}
	return n
}

// place gives the steps their positions with rows starting at the given
// layers, and returns the box around steps and notes.
func (p *part) place(starts []int) (map[int]Position, box) {
	out := map[int]Position{}
	var all box
	top := 0.0
	for r, a := range starts {
		b := len(p.layers)
		if r+1 < len(starts) {
			b = starts[r+1]
		}
		ys, bb := p.placeRow(a, b)
		dy := top - bb.y0
		for v, y := range ys {
			out[v] = Position{X: float64(p.layer[v]-a) * LayoutColumn, Y: y + dy}
		}
		bb.y0, bb.y1 = bb.y0+dy, bb.y1+dy
		if r == 0 {
			all = bb
		} else {
			all = all.union(bb)
		}
		top = bb.y1 + layoutGap
	}
	return out, all
}

// header is the room a note takes above the steps of group g; footer below.
func header(g int) float64 {
	if g < 0 {
		return 0
	}
	return notePadY + noteTitle
}

func footer(g int) float64 {
	if g < 0 {
		return 0
	}
	return notePadY
}

// placeRow places the layers [a, b) as one row and returns each step's y and
// the row's box (steps and the frames of their notes).
func (p *part) placeRow(a, b int) (map[int]float64, box) {
	lg := p.lg
	y := map[int]float64{}
	byLayer := make([][]int, b-a)
	for l := a; l < b; l++ {
		for _, i := range p.layers[l] {
			if v := p.items[i].node; v >= 0 {
				byLayer[l-a] = append(byLayer[l-a], v)
			}
		}
	}
	for _, steps := range byLayer {
		last, lastGroup := 0.0, 0
		for k, v := range steps {
			want, n := 0.0, 0
			for _, e := range lg.pred[v] {
				py, ok := y[e.to]
				if !ok || !p.fwd(e.to, v) {
					continue
				}
				want += py + (float64(e.port)-float64(e.nOut-1)/2)*LayoutRow
				n++
			}
			g := lg.group[v]
			yy := 0.0
			if n > 0 {
				yy = want / float64(n)
			}
			if k > 0 {
				pitch := LayoutRow
				if g != lastGroup {
					pitch = nodeH + (LayoutRow - nodeH) + footer(lastGroup) + header(g)
				}
				if n > 0 {
					yy = max(yy, last+pitch)
				} else {
					yy = last + pitch
				}
			}
			y[v] = yy
			last, lastGroup = yy, g
		}
	}
	p.clearNotes(y, byLayer)
	var bb box
	first := true
	add := func(x box) {
		if first {
			bb, first = x, false
		} else {
			bb = bb.union(x)
		}
	}
	for v, yy := range y {
		x := float64(p.layer[v]-a) * LayoutColumn
		add(box{x, yy, x + nodeW, yy + nodeH})
	}
	for _, r := range p.noteRects(y, a) {
		add(r.box)
	}
	return y, bb
}

type noteRect struct {
	note int
	box  box
}

// noteRects are the frames the notes will get around their steps in a row.
func (p *part) noteRects(y map[int]float64, a int) []noteRect {
	var out []noteRect
	for ni, set := range p.lg.members {
		var r box
		found := false
		for v := range set {
			yy, ok := y[v]
			if !ok {
				continue
			}
			x := float64(p.layer[v]-a) * LayoutColumn
			nb := box{x - notePadX, yy - notePadY - noteTitle, x + nodeW + notePadX, yy + nodeH + notePadY}
			if !found {
				r, found = nb, true
			} else {
				r = r.union(nb)
			}
		}
		if found {
			out = append(out, noteRect{ni, r})
		}
	}
	return out
}

// clearNotes pushes steps and notes down until no note covers a step it does
// not frame and no two separate notes overlap. Whatever lies lower moves.
func (p *part) clearNotes(y map[int]float64, byLayer [][]int) {
	lg := p.lg
	if len(lg.members) == 0 {
		return
	}
	a := math.MaxInt
	for v := range y {
		a = min(a, p.layer[v])
	}
	// push moves the steps of set down by d, with everything below them in
	// their layers, so the order inside a layer stays.
	push := func(set map[int]bool, d float64) {
		for _, steps := range byLayer {
			from := math.Inf(1)
			for _, v := range steps {
				if set[v] {
					from = min(from, y[v])
				}
			}
			if math.IsInf(from, 1) {
				continue
			}
			for _, v := range steps {
				if y[v] >= from {
					y[v] += d
				}
			}
		}
	}
	separate := func(x, z map[int]bool) bool {
		for v := range x {
			if z[v] {
				return false
			}
		}
		return true
	}
	for iter := 0; iter < 200; iter++ {
		rects := p.noteRects(y, a)
		fixed := false
	scan:
		for _, r := range rects {
			set := lg.members[r.note]
			for v, yy := range y {
				if set[v] {
					continue
				}
				x := float64(p.layer[v]-a) * LayoutColumn
				g := lg.group[v]
				nb := box{x, yy - header(g), x + nodeW, yy + nodeH + footer(g)}
				if !nb.overlaps(r.box) {
					continue
				}
				if g >= 0 && !separate(lg.members[g], set) {
					continue // the step is in a note nested with this one
				}
				if nb.y0 >= r.box.y0 {
					push(map[int]bool{v: true}, r.box.y1+layoutMargin-nb.y0)
				} else {
					push(set, nb.y1+layoutMargin-r.box.y0)
				}
				fixed = true
				break scan
			}
			for _, o := range rects {
				if o.note == r.note || !separate(set, lg.members[o.note]) || !o.box.overlaps(r.box) {
					continue
				}
				if o.box.y0 >= r.box.y0 {
					push(lg.members[o.note], r.box.y1+layoutMargin-o.box.y0)
				} else {
					push(set, o.box.y1+layoutMargin-r.box.y0)
				}
				fixed = true
				break scan
			}
		}
		if !fixed {
			return
		}
	}
}

// placeNew places only the steps without a position (X<0, Y<0), next to
// what feeds them, leaving the rest of the canvas as it is. It returns the
// ids it placed.
func placeNew(g *Graph) map[string]bool {
	depth := map[string]int{}
	for pass := 0; pass <= len(g.Nodes); pass++ {
		changed := false
		for _, e := range g.Edges {
			if d := depth[e.Source] + 1; d > depth[e.Target] && d <= len(g.Nodes) {
				depth[e.Target] = d
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	occupied := map[int]int{}
	for _, n := range g.Nodes {
		if !n.Position.Auto() {
			occupied[depth[n.ID]]++
		}
	}
	placed := map[string]bool{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if !n.Position.Auto() {
			continue
		}
		placed[n.ID] = true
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
	return placed
}

// AutoLayout places the steps of g that have no position. When none has one
// (a new workflow from the assistant or a YAML file) the whole graph is
// arranged, and so it is when nobody had placed anything by hand on the
// canvas before the change: a step put between two others makes room for
// itself. Otherwise the new steps go next to what feeds them and the rest of
// the canvas stays. Notes framing a placed step are re-fitted.
func AutoLayout(g, before *Graph) {
	auto := 0
	for _, n := range g.Nodes {
		if n.Position.Auto() {
			auto++
		}
	}
	if auto == 0 {
		return
	}
	if auto == len(g.Nodes) {
		Arrange(g)
		return
	}
	if arranged(before) {
		from := corner(g)
		Arrange(g)
		to := corner(g)
		moveAll(g, from.X-to.X, from.Y-to.Y)
		return
	}
	placed := placeNew(g)
	for i := range g.Notes {
		for _, id := range g.Notes[i].Around {
			if placed[id] {
				frameNodes(g, &g.Notes[i], g.Notes[i].Around)
				break
			}
		}
	}
}

// arranged reports whether a canvas is as Arrange leaves it, wherever it
// starts: nobody moved a step, nor a note that frames steps.
func arranged(g *Graph) bool {
	if g == nil || len(g.Nodes) == 0 {
		return false
	}
	c := g.Clone()
	Arrange(&c)
	at, want := corner(g), corner(&c)
	moveAll(&c, at.X-want.X, at.Y-want.Y)
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1 }
	for i, n := range g.Nodes {
		if p := c.Nodes[i].Position; !near(n.Position.X, p.X) || !near(n.Position.Y, p.Y) {
			return false
		}
	}
	for i, n := range g.Notes {
		m := c.Notes[i]
		if !near(n.Position.X, m.Position.X) || !near(n.Position.Y, m.Position.Y) || !near(n.Width, m.Width) || !near(n.Height, m.Height) {
			return false
		}
	}
	return true
}

// corner is the top left of the steps that have a place.
func corner(g *Graph) Position {
	c := Position{X: math.Inf(1), Y: math.Inf(1)}
	for _, n := range g.Nodes {
		if !n.Position.Auto() {
			c.X, c.Y = min(c.X, n.Position.X), min(c.Y, n.Position.Y)
		}
	}
	return c
}

// moveAll moves the steps and the notes that frame them.
func moveAll(g *Graph, dx, dy float64) {
	for i := range g.Nodes {
		g.Nodes[i].Position.X += dx
		g.Nodes[i].Position.Y += dy
	}
	for i := range g.Notes {
		if len(g.Notes[i].Around) > 0 {
			g.Notes[i].Position.X += dx
			g.Notes[i].Position.Y += dy
		}
	}
}

func overlaps(g *Graph, n *Node) bool {
	for i := range g.Nodes {
		o := &g.Nodes[i]
		if o.ID == n.ID || o.Position.Auto() {
			continue
		}
		if math.Abs(o.Position.X-n.Position.X) < 300 && math.Abs(o.Position.Y-n.Position.Y) < 100 {
			return true
		}
	}
	return false
}
