package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// This file follows the items of a run from step to step, so that
// $("Step").item in an expression is the item of that step the current one
// came from, also when the steps between them left items out, changed their
// order or made several of one.
//
// Items are plain maps. A step says what it made an item from (nodes.From,
// which nodes.PerItem calls), or the engine tells by itself: the same map is
// the same item, and a step that gives one item for each it got keeps their
// order. What nobody can tell came from all of them, and asking for "the" item
// then fails instead of answering with somebody else's data.

// origin is an item as a step gave it, and the items that step made it from.
type origin struct {
	step string // the step's name; none for what a run starts with
	item domain.Item
	from []*origin
}

// lot is a list of items with where each came from (none in a run whose items
// nobody asks to follow).
type lot struct {
	items []domain.Item
	from  []*origin
}

func (l lot) and(more lot) lot {
	return lot{slices.Concat(l.items, more.items), slices.Concat(l.from, more.from)}
}

// itemsIn are the items that came in through each input of a step.
func itemsIn(in map[string]lot) map[string][]domain.Item {
	out := make(map[string][]domain.Item, len(in))
	for port, l := range in {
		out[port] = l.items
	}
	return out
}

// follows reports whether anything in a workflow asks for the item of another
// step: only then the items of its runs are followed.
func follows(g domain.Graph) bool {
	var asks func(v any) bool
	asks = func(v any) bool {
		switch x := v.(type) {
		case string:
			return strings.Contains(x, "item") && (strings.Contains(x, "$(") || strings.Contains(x, "$node"))
		case []any:
			return slices.ContainsFunc(x, asks)
		case map[string]any:
			for _, e := range x {
				if asks(e) {
					return true
				}
			}
		}
		return false
	}
	return slices.ContainsFunc(g.Nodes, func(n domain.Node) bool { return asks(n.Params) })
}

// beginning are the items a run starts with.
func beginning(items []domain.Item, followed bool) lot {
	l := lot{items: items}
	if followed {
		for _, it := range items {
			l.from = append(l.from, &origin{item: it})
		}
	}
	return l
}

// trail follows the items of one step, from what it got to what it gave. A
// run whose items are not followed has none (nil).
type trail struct {
	got   lot               // through every input, one after the other
	first int               // where the items expressions go by begin among them
	at    map[uintptr][]int // where each item is among them

	mu     sync.Mutex
	made   map[uintptr]made
	looked map[string]map[*origin]found
}

// made is an item the step made (held, so that its address stays its own) and
// which of what it got it was made from; none: all of it together.
type made struct {
	item domain.Item
	from []int
}

func address(it domain.Item) uintptr { return reflect.ValueOf(it).Pointer() }

func newTrail(in map[string]lot) *trail {
	t := &trail{at: map[uintptr][]int{}, made: map[uintptr]made{}, looked: map[string]map[*origin]found{}}
	for _, port := range sortedPorts(in) {
		if port == "main" {
			t.first = len(t.got.items)
		}
		l := in[port]
		l.from = append(slices.Clip(l.from), make([]*origin, len(l.items)-len(l.from))...)
		t.got = t.got.and(l)
	}
	for i, it := range t.got.items {
		t.at[address(it)] = append(t.at[address(it)], i)
	}
	return t
}

func sortedPorts[T any](m map[string]T) []string {
	ports := make([]string, 0, len(m))
	for p := range m {
		ports = append(ports, p)
	}
	slices.Sort(ports)
	return ports
}

// From records what the step says it made an item from (see nodes.From).
func (c *nodeContext) From(out domain.Item, in ...domain.Item) {
	if c.trail == nil || out == nil {
		return
	}
	var from []int
	for _, it := range in {
		from = append(from, c.trail.at[address(it)]...)
	}
	if len(in) == 0 || len(from) > 0 { // else: made from nothing the step got
		c.trail.mark(out, from)
	}
}

// mark records which of what the step got an item was made from.
func (t *trail) mark(out domain.Item, from []int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := address(out)
	if before, ok := t.made[p]; ok && from != nil { // it gave the same one twice
		if before.from == nil {
			return
		}
		from = slices.Concat(before.from, from)
		slices.Sort(from)
		from = slices.Compact(from)
	}
	t.made[p] = made{out, from}
}

// heard records what the worker process says a step made its items from.
func (t *trail) heard(out nodes.Result, sources map[string][][]int) {
	if t == nil {
		return
	}
	for port, items := range out {
		for i, it := range items {
			if i < len(sources[port]) && it != nil {
				t.mark(it, sources[port][i])
			}
		}
	}
}

// sameAs finds, among what a program in a container gave, the items it got: it
// had copies of them, so one that says the same is the same.
func (c *nodeContext) sameAs(v any, in []domain.Item) {
	list, _ := v.([]any)
	if c.trail == nil || len(list) == 0 {
		return
	}
	said := make([]string, len(in))
	at := map[string][]domain.Item{}
	for i, it := range in {
		if b, err := json.Marshal(it); err == nil {
			said[i] = string(b)
			at[said[i]] = append(at[said[i]], it)
		}
	}
	for i, e := range list {
		m, _ := e.(map[string]any)
		if j, ok := m["json"].(map[string]any); ok && len(m) <= 2 { // see nodes.ToItems
			m = j
		}
		b, err := json.Marshal(m)
		if err != nil || m == nil {
			continue
		}
		if i < len(in) && said[i] == string(b) {
			c.From(m, in[i])
		} else if same := at[string(b)]; len(same) > 0 {
			c.From(m, same...)
		}
	}
}

// handed records that the step got items back for some it had handed over: a
// turn of a loop, a called workflow. from says which of those each came from.
func (t *trail) handed(items, back []domain.Item, from [][]int) {
	if t == nil {
		return
	}
	for i, it := range back {
		var own []int
		if i < len(from) {
			for _, k := range from[i] {
				if k < len(items) {
					own = append(own, t.at[address(items[k])]...)
				}
			}
		}
		if own == nil {
			for _, given := range items {
				own = append(own, t.at[address(given)]...)
			}
		}
		if it != nil {
			t.mark(it, own)
		}
	}
}

// sources says, for each item of each output, which of what the step got it
// was made from; nil: nobody can tell, so all of it.
func (t *trail) sources(out nodes.Result) map[string][][]int {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	res := make(map[string][][]int, len(out))
	for port, items := range out {
		list := make([][]int, len(items))
		// One item for each it got: they are in the same order, unless one
		// that is known is not.
		inOrder := len(items) == len(t.got.items)
		for i, it := range items {
			m, ok := t.made[address(it)]
			if !ok {
				m.from = t.at[address(it)]
			}
			list[i] = m.from
			inOrder = inOrder && (m.from == nil && !ok || slices.Contains(m.from, i))
		}
		for i := range list {
			if inOrder && list[i] == nil {
				list[i] = []int{i}
			}
		}
		res[port] = list
	}
	return res
}

// lots are what the step gave, for the steps after it.
func (t *trail) lots(step string, out nodes.Result, sources map[string][][]int) map[string]lot {
	res := make(map[string]lot, len(out))
	if t == nil {
		for port, items := range out {
			res[port] = lot{items: items}
		}
		return res
	}
	all := []*origin{{from: t.got.from}} // one for whatever came from all of it
	for port, items := range out {
		l := lot{items: items}
		for i, it := range items {
			o := &origin{step: step, item: it, from: all}
			if i < len(sources[port]) && sources[port][i] != nil {
				o.from = t.pick(sources[port][i])
			}
			l.from = append(l.from, o)
		}
		res[port] = l
	}
	return res
}

func (t *trail) pick(at []int) []*origin {
	if len(at) == 1 && at[0] < len(t.got.from) {
		return t.got.from[at[0] : at[0]+1]
	}
	var out []*origin
	for _, i := range at {
		if i < len(t.got.from) {
			out = append(out, t.got.from[i])
		}
	}
	return out
}

// lot are some of the items the step got, for the steps it runs itself.
func (t *trail) lot(items []domain.Item) lot {
	l := lot{items: items}
	if t == nil {
		return l
	}
	for _, it := range items {
		o := &origin{item: it, from: t.pick(t.at[address(it)])}
		if len(o.from) == 1 && o.from[0] != nil {
			o = o.from[0]
		}
		l.from = append(l.from, o)
	}
	return l
}

// within says which of the items somebody handed over each one that came back
// was made from.
func within(given, back []*origin) [][]int {
	seen := map[*origin][]int{}
	for i, o := range given {
		seen[o] = append(seen[o], i)
	}
	var walk func(o *origin) []int
	walk = func(o *origin) []int {
		if o == nil {
			return nil
		}
		if from, ok := seen[o]; ok {
			return from
		}
		var from []int
		for _, p := range o.from {
			from = append(from, walk(p)...)
		}
		slices.Sort(from)
		from = slices.Compact(from)
		seen[o] = from
		return from
	}
	out := make([][]int, len(back))
	for i, o := range back {
		out[i] = walk(o)
	}
	return out
}

// found is the item of a step that another came from; many: it came from
// several that are not the same.
type found struct {
	item domain.Item
	many bool
}

// find looks for the item of a step that o came from: the nearest one on each
// way back.
func find(o *origin, step string, looked map[*origin]found) found {
	if o == nil {
		return found{}
	}
	if o.step == step {
		return found{item: o.item}
	}
	if f, ok := looked[o]; ok {
		return f
	}
	var f found
	for _, p := range o.from {
		g := find(p, step, looked)
		if g.item == nil {
			continue
		}
		differs := f.item != nil && address(f.item) != address(g.item) && !reflect.DeepEqual(f.item, g.item)
		if f = g; differs {
			f.many = true
		}
		if f.many {
			break
		}
	}
	looked[o] = f
	return f
}

// itemOf is $("step").item for item i of what the step got; given is all that
// step gave.
func (t *trail) itemOf(i int, step string, given []domain.Item) (domain.Item, error) {
	if t != nil && i >= 0 && t.first+i < len(t.got.from) {
		t.mu.Lock()
		if t.looked[step] == nil {
			t.looked[step] = map[*origin]found{}
		}
		f := find(t.got.from[t.first+i], step, t.looked[step])
		t.mu.Unlock()
		if f.many {
			return nil, fmt.Errorf("this item was made from several items of %q, so there is no single one: use .all() for all of them or .first() for the first", step)
		}
		if f.item != nil {
			return f.item, nil
		}
	}
	switch len(given) {
	case 0:
		return domain.Item{}, nil
	case 1:
		return given[0], nil
	}
	return nil, fmt.Errorf("nothing tells which of the %d items of %q this one came from: use .all() for all of them or .first() for the first", len(given), step)
}

// itemOf is the item of another step that item i of the input came from.
func (c *nodeContext) itemOf(step string, i int) (map[string]any, error) {
	if c.remote != nil {
		return c.remote.item(step, i)
	}
	return c.trail.itemOf(i, step, c.outputs[step])
}
