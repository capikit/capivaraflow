// Package puppet draws flat 2D characters and props from drawing files and
// animates them on a timeline: parts in a tree (each moved, turned and
// scaled by numbers or formulas over channels), poses and expressions as
// named channel values that blend smoothly, mouth shapes from speech, and
// a pure-Go renderer that writes the frames of a video.
//
// The drawing format is documented in docs/animation.md.
package puppet

import (
	"fmt"
	"image/color"
	"sort"
	"strconv"
	"strings"
)

// Signals are values the timeline computes for every frame and that any
// formula of a drawing may read. They cannot be declared as channels.
var Signals = []string{"time", "talk", "nod", "breath", "sway", "blink", "squash"}

const (
	sigTime = iota
	sigTalk
	sigNod
	sigBreath
	sigSway
	sigBlink
	sigSquash
	numSignals
)

// VisemeShapes are the mouth shapes a drawing's visemes part may have:
// X rest, A closed (m b p), B teeth (most consonants), C open (e),
// D wide (a), E round (o), F pucker (u), G lip on teeth (f v).
var VisemeShapes = []string{"X", "A", "B", "C", "D", "E", "F", "G"}

// visemeFallback is used when a drawing lacks a mouth shape.
var visemeFallback = map[string][]string{
	"A": {"X"}, "B": {"C", "X"}, "C": {"D", "B", "X"}, "D": {"C", "B", "X"},
	"E": {"F", "C", "D", "X"}, "F": {"E", "A", "X"}, "G": {"B", "A", "X"},
}

// Drawing is a compiled character, prop or background.
type Drawing struct {
	Size [2]float64

	palette   map[string]color.NRGBA
	lineWidth float64
	outline   color.NRGBA

	names    []string // slot names: signals, channels, derived
	slots    map[string]int
	channels []string
	defaults []float64 // per slot (signals 0)
	derived  []derivedVal

	parts   []*part
	partIdx map[string]int
	order   []int // parents before children

	poses, expressions         map[string]*preset
	poseNames, expressionNames []string
	visemePart                 int
}

type derivedVal struct {
	slot int
	n    Num
}

type part struct {
	id       string
	parent   int
	pivot    [2]Num
	offset   [2]Num
	angle    Num
	scale    [2]Num
	opacity  Num
	clip     int
	shapes   []*shape
	variants map[string][]*shape
	varNames []string
	def      string
}

type preset struct {
	vals  []presetVal
	picks map[int]string
}

type presetVal struct {
	slot int
	n    Num
}

// Info is what a drawing offers to a timeline, for planning beats.
type Info struct {
	Size        [2]float64          `json:"size"`
	Poses       []string            `json:"poses"`
	Expressions []string            `json:"expressions"`
	Channels    map[string]float64  `json:"channels"`
	Variants    map[string][]string `json:"variants,omitempty"`
	Visemes     string              `json:"visemes,omitempty"`
	Signals     []string            `json:"signals"`
}

// Info describes the drawing's vocabulary.
func (d *Drawing) Info() Info {
	in := Info{Size: d.Size, Poses: append([]string{}, d.poseNames...), Expressions: append([]string{}, d.expressionNames...),
		Channels: map[string]float64{}, Signals: Signals}
	for _, c := range d.channels {
		in.Channels[c] = d.defaults[d.slots[c]]
	}
	for _, p := range d.parts {
		if len(p.varNames) > 0 {
			if in.Variants == nil {
				in.Variants = map[string][]string{}
			}
			in.Variants[p.id] = append([]string{}, p.varNames...)
		}
	}
	if d.visemePart >= 0 {
		in.Visemes = d.parts[d.visemePart].id
	}
	return in
}

// HasPose and HasExpression check names used by a timeline.
func (d *Drawing) HasPose(n string) bool       { _, ok := d.poses[n]; return ok }
func (d *Drawing) HasExpression(n string) bool { _, ok := d.expressions[n]; return ok }

// HasChannel reports whether name is one of the drawing's channels.
func (d *Drawing) HasChannel(n string) bool {
	i, ok := d.slots[n]
	return ok && i >= numSignals && i < numSignals+len(d.channels)
}

// Parse reads a drawing file (YAML or JSON).
func Parse(b []byte) (*Drawing, error) {
	v, err := decodeOrdered(b)
	if err != nil {
		return nil, err
	}
	m, err := asMap(v, "a drawing")
	if err != nil {
		return nil, err
	}
	return compile(m)
}

// ParseShapes compiles a list of shapes (with literal colours) as a
// drawing of one part, for props and backgrounds written inline.
func ParseShapes(v any) (*Drawing, error) {
	m := &omap{keys: []string{"parts"}, vals: map[string]any{
		"parts": []any{&omap{keys: []string{"id", "shapes"}, vals: map[string]any{"id": "shapes", "shapes": fromPlain(v)}}},
	}}
	return compile(m)
}

func compile(m *omap) (*Drawing, error) {
	if err := m.unknown("name", "description", "size", "palette", "lineWidth", "outline", "channels", "derived",
		"parts", "poses", "expressions", "visemes"); err != nil {
		return nil, err
	}
	d := &Drawing{palette: map[string]color.NRGBA{}, slots: map[string]int{}, partIdx: map[string]int{},
		poses: map[string]*preset{}, expressions: map[string]*preset{}, visemePart: -1, lineWidth: 4,
		outline: color.NRGBA{A: 255}}
	if s := m.get("size"); s != nil {
		l, err := asSlice(s, "size")
		if err != nil || len(l) != 2 {
			return nil, fmt.Errorf("size must be [width, height]")
		}
		for i := range 2 {
			if d.Size[i], err = asFloat(l[i], "size"); err != nil {
				return nil, err
			}
		}
	}
	pal, err := asMap(m.get("palette"), "palette")
	if err != nil {
		return nil, err
	}
	for _, k := range pal.keys {
		s, _ := pal.vals[k].(string)
		c, err := parseHex(s)
		if err != nil {
			return nil, fmt.Errorf("palette %s: %w", k, err)
		}
		d.palette[k] = c
	}
	if v := m.get("lineWidth"); v != nil {
		if d.lineWidth, err = asFloat(v, "lineWidth"); err != nil {
			return nil, err
		}
	}
	if v := m.get("outline"); v != nil {
		s, _ := v.(string)
		if d.outline, err = d.color(s); err != nil {
			return nil, fmt.Errorf("outline: %w", err)
		}
	}
	for _, s := range Signals {
		d.addSlot(s, 0)
	}
	chans, err := asMap(m.get("channels"), "channels")
	if err != nil {
		return nil, err
	}
	for _, k := range chans.keys {
		if !validName(k) {
			return nil, fmt.Errorf("channel %q: names use letters, digits, _ and . and start with a letter", k)
		}
		if _, dup := d.slots[k]; dup {
			return nil, fmt.Errorf("channel %q: the name is a signal the timeline sets (%s); pick another name", k, strings.Join(Signals, ", "))
		}
		f, err := asFloat(chans.vals[k], "channel "+k)
		if err != nil {
			return nil, err
		}
		d.channels = append(d.channels, k)
		d.addSlot(k, f)
	}
	der, err := asMap(m.get("derived"), "derived")
	if err != nil {
		return nil, err
	}
	for _, k := range der.keys {
		if !validName(k) {
			return nil, fmt.Errorf("derived %q: names use letters, digits, _ and . and start with a letter", k)
		}
		if _, dup := d.slots[k]; dup {
			return nil, fmt.Errorf("derived %q: the name is already a channel or a signal", k)
		}
		n, err := parseNum(der.vals[k], d.scope("derived "+k, false))
		if err != nil {
			return nil, fmt.Errorf("derived %s: %w", k, err)
		}
		d.derived = append(d.derived, derivedVal{slot: d.addSlot(k, 0), n: n})
	}
	parts, err := asSlice(m.get("parts"), "parts")
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("the drawing has no parts")
	}
	// First pass: ids, so parents and clips may point forward.
	raws := make([]*omap, len(parts))
	for i, pv := range parts {
		pm, ok := pv.(*omap)
		if !ok {
			return nil, fmt.Errorf("parts[%d] must be a mapping with an id", i)
		}
		id, _ := asString(pm.get("id"))
		if id == "" {
			return nil, fmt.Errorf("parts[%d] has no id", i)
		}
		if _, dup := d.partIdx[id]; dup {
			return nil, fmt.Errorf("part %q is defined twice", id)
		}
		d.partIdx[id] = i
		raws[i] = pm
	}
	for i, pm := range raws {
		p, err := d.compilePart(pm)
		if err != nil {
			return nil, fmt.Errorf("part %q: %w", d.partIDs()[i], err)
		}
		d.parts = append(d.parts, p)
	}
	if err := d.sortParts(); err != nil {
		return nil, err
	}
	for _, kind := range []string{"poses", "expressions"} {
		pm, err := asMap(m.get(kind), kind)
		if err != nil {
			return nil, err
		}
		for _, name := range pm.keys {
			pr, err := d.compilePreset(pm.vals[name])
			if err != nil {
				return nil, fmt.Errorf("%s %q: %w", strings.TrimSuffix(kind, "s"), name, err)
			}
			if kind == "poses" {
				d.poses[name], d.poseNames = pr, append(d.poseNames, name)
			} else {
				d.expressions[name], d.expressionNames = pr, append(d.expressionNames, name)
			}
		}
	}
	if v := m.get("visemes"); v != nil {
		vm, err := asMap(v, "visemes")
		if err != nil {
			return nil, err
		}
		if err := vm.unknown("part"); err != nil {
			return nil, fmt.Errorf("visemes: %w", err)
		}
		id, _ := asString(vm.get("part"))
		i, ok := d.partIdx[id]
		if !ok {
			return nil, fmt.Errorf("visemes: part %q does not exist", id)
		}
		if _, ok := d.parts[i].variants["X"]; !ok {
			return nil, fmt.Errorf("visemes: part %q needs variants named after the mouth shapes (%s), at least X (rest)", id, strings.Join(VisemeShapes, " "))
		}
		d.visemePart = i
	}
	return d, nil
}

func (d *Drawing) partIDs() []string {
	ids := make([]string, len(d.partIdx))
	for id, i := range d.partIdx {
		ids[i] = id
	}
	return ids
}

func validName(s string) bool {
	if s == "" || !(s[0] == '_' || s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isNameByte(s[i]) {
			return false
		}
	}
	return true
}

func (d *Drawing) addSlot(name string, def float64) int {
	i := len(d.names)
	d.names = append(d.names, name)
	d.slots[name] = i
	d.defaults = append(d.defaults, def)
	return i
}

// scope resolves names; signalsOnly limits presets to the timeline's
// signals (presets are channel values, so they cannot read channels).
func (d *Drawing) scope(where string, signalsOnly bool) scope {
	return func(name string) (int, error) {
		i, ok := d.slots[name]
		if ok && (!signalsOnly || i < numSignals) {
			return i, nil
		}
		if signalsOnly {
			return 0, fmt.Errorf("unknown name %q: a pose or expression value may use only numbers and the signals %s", name, strings.Join(Signals, ", "))
		}
		hint := ""
		if c := closest(name, d.names); c != "" {
			hint = fmt.Sprintf(" (did you mean %q?)", c)
		}
		return 0, fmt.Errorf("unknown name %q%s: declare it under channels or derived, or use a signal (%s)", name, hint, strings.Join(Signals, ", "))
	}
}

func (d *Drawing) compilePart(m *omap) (*part, error) {
	if err := m.unknown("id", "parent", "pivot", "offset", "angle", "scale", "opacity", "clip", "shapes", "variants", "default"); err != nil {
		return nil, err
	}
	sc := d.scope("", false)
	p := &part{parent: -1, clip: -1, angle: Const(0), scale: [2]Num{Const(1), Const(1)}, opacity: Const(1)}
	p.id, _ = asString(m.get("id"))
	if v, ok := asString(m.get("parent")); ok && v != "" {
		i, ok := d.partIdx[v]
		if !ok {
			return nil, fmt.Errorf("parent %q is not a part of this drawing%s", v, hintOf(v, d.partIDs()))
		}
		p.parent = i
	}
	if v, ok := asString(m.get("clip")); ok && v != "" {
		i, ok := d.partIdx[v]
		if !ok {
			return nil, fmt.Errorf("clip %q is not a part of this drawing%s", v, hintOf(v, d.partIDs()))
		}
		p.clip = i
	}
	var err error
	if p.pivot, err = pair(m.get("pivot"), sc, "pivot"); err != nil {
		return nil, err
	}
	if p.offset, err = pair(m.get("offset"), sc, "offset"); err != nil {
		return nil, err
	}
	if v := m.get("angle"); v != nil {
		if p.angle, err = parseNum(v, sc); err != nil {
			return nil, fmt.Errorf("angle: %w", err)
		}
	}
	if v := m.get("opacity"); v != nil {
		if p.opacity, err = parseNum(v, sc); err != nil {
			return nil, fmt.Errorf("opacity: %w", err)
		}
	}
	if v := m.get("scale"); v != nil {
		if l, ok := v.([]any); ok {
			if p.scale, err = pair(l, sc, "scale"); err != nil {
				return nil, err
			}
		} else {
			n, err := parseNum(v, sc)
			if err != nil {
				return nil, fmt.Errorf("scale: %w", err)
			}
			p.scale = [2]Num{n, n}
		}
	}
	if p.shapes, err = d.compileShapes(m.get("shapes"), "shapes"); err != nil {
		return nil, err
	}
	if v := m.get("variants"); v != nil {
		vm, err := asMap(v, "variants")
		if err != nil {
			return nil, err
		}
		p.variants = map[string][]*shape{}
		for _, name := range vm.keys {
			ss, err := d.compileShapes(vm.vals[name], "variant "+name)
			if err != nil {
				return nil, err
			}
			p.variants[name] = ss
			p.varNames = append(p.varNames, name)
		}
		if len(p.varNames) == 0 {
			return nil, fmt.Errorf("variants is empty")
		}
		p.def = p.varNames[0]
	}
	if v, ok := asString(m.get("default")); ok && v != "" {
		if _, ok := p.variants[v]; !ok {
			return nil, fmt.Errorf("default %q is not one of its variants (%s)", v, strings.Join(p.varNames, ", "))
		}
		p.def = v
	}
	return p, nil
}

func hintOf(name string, known []string) string {
	if c := closest(name, known); c != "" {
		return fmt.Sprintf(" (did you mean %q?)", c)
	}
	return ""
}

func pair(v any, sc scope, what string) ([2]Num, error) {
	if v == nil {
		return [2]Num{Const(0), Const(0)}, nil
	}
	l, ok := v.([]any)
	if !ok || len(l) != 2 {
		hint := ""
		if ok && len(l) > 2 {
			hint = " (in YAML, quote a formula that has commas inside [ ], such as \"mod(time, 2)\")"
		}
		return [2]Num{}, fmt.Errorf("%s must be [x, y]%s", what, hint)
	}
	var out [2]Num
	for i := range 2 {
		n, err := parseNum(l[i], sc)
		if err != nil {
			return out, fmt.Errorf("%s: %w", what, err)
		}
		out[i] = n
	}
	return out, nil
}

// sortParts orders parts so every parent comes before its children and
// refuses cycles.
func (d *Drawing) sortParts() error {
	state := make([]int, len(d.parts)) // 0 new, 1 visiting, 2 done
	var visit func(i int, path []string) error
	visit = func(i int, path []string) error {
		switch state[i] {
		case 1:
			return fmt.Errorf("parts form a loop through their parents: %s", strings.Join(append(path, d.parts[i].id), " → "))
		case 2:
			return nil
		}
		state[i] = 1
		if p := d.parts[i].parent; p >= 0 {
			if err := visit(p, append(path, d.parts[i].id)); err != nil {
				return err
			}
		}
		state[i] = 2
		d.order = append(d.order, i)
		return nil
	}
	for i := range d.parts {
		if err := visit(i, nil); err != nil {
			return err
		}
	}
	return nil
}

func (d *Drawing) compilePreset(v any) (*preset, error) {
	m, err := asMap(v, "a pose or expression")
	if err != nil {
		return nil, err
	}
	pr := &preset{picks: map[int]string{}}
	for _, k := range m.keys {
		if pi, ok := d.partIdx[k]; ok && len(d.parts[pi].variants) > 0 {
			name, _ := asString(m.vals[k])
			if _, ok := d.parts[pi].variants[name]; !ok {
				return nil, fmt.Errorf("part %s has no variant %q (it has %s)", k, name, strings.Join(d.parts[pi].varNames, ", "))
			}
			pr.picks[pi] = name
			continue
		}
		if !d.HasChannel(k) {
			return nil, fmt.Errorf("%q is neither a channel nor a part with variants%s", k, hintOf(k, append(append([]string{}, d.channels...), d.partIDs()...)))
		}
		n, err := parseNum(m.vals[k], d.scope("", true))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		pr.vals = append(pr.vals, presetVal{slot: d.slots[k], n: n})
	}
	return pr, nil
}

// shape kinds
const (
	kPath = iota
	kCircle
	kEllipse
	kRect
	kLine
	kText
	kGroup
)

var shapeKinds = []string{"path", "circle", "ellipse", "rect", "line", "text", "group"}

type shape struct {
	kind     int
	path     *pathTpl
	n        []Num
	pts      []linePt
	closed   bool
	radius   [2]Num
	text     string
	at       [2]Num
	size     Num
	align    int // 0 left, 1 centre, 2 right
	fill     *paintSpec
	stroke   *paintSpec
	width    Num
	outline  Num
	outColor *paintSpec
	opacity  Num
	rotate   Num
	origin   [2]Num
	hasRot   bool
	blur     Num
	children []*shape
	clip     []*shape
}

type linePt struct {
	x, y Num
	part int // -1: the shape's own part
}

type paintSpec struct {
	c      color.NRGBA
	grad   bool
	from   [2]Num
	to     [2]Num
	stops  []gradStop
	isNone bool
}

func (d *Drawing) compileShapes(v any, what string) ([]*shape, error) {
	l, err := asSlice(v, what)
	if err != nil {
		return nil, err
	}
	out := make([]*shape, 0, len(l))
	for i, e := range l {
		m, ok := e.(*omap)
		if !ok {
			return nil, fmt.Errorf("%s[%d] must be a mapping such as {circle: [0, 0, 10], fill: \"#fff\"}", what, i)
		}
		s, err := d.compileShape(m)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", what, i, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func (d *Drawing) compileShape(m *omap) (*shape, error) {
	if err := m.unknown(append(shapeKinds, "fill", "stroke", "width", "color", "outline", "outlineColor", "opacity",
		"rotate", "origin", "blur", "radius", "closed", "size", "align", "at", "clip")...); err != nil {
		return nil, err
	}
	sc := d.scope("", false)
	s := &shape{kind: -1, opacity: Const(1), width: Const(d.lineWidth), size: Const(40), blur: Const(0), outline: Const(0)}
	for i, k := range shapeKinds {
		if m.has(k) {
			if s.kind >= 0 {
				return nil, fmt.Errorf("a shape is one of %s; this one has both %s and %s", strings.Join(shapeKinds, ", "), shapeKinds[s.kind], k)
			}
			s.kind = i
		}
	}
	if s.kind < 0 {
		return nil, fmt.Errorf("a shape needs one of %s", strings.Join(shapeKinds, ", "))
	}
	nums := func(key string, n int, form string) error {
		l, ok := m.get(key).([]any)
		if !ok || len(l) != n {
			return fmt.Errorf("%s must be %s", key, form)
		}
		for _, e := range l {
			v, err := parseNum(e, sc)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			s.n = append(s.n, v)
		}
		return nil
	}
	var err error
	switch s.kind {
	case kPath:
		src, ok := m.get("path").(string)
		if !ok {
			return nil, fmt.Errorf("path must be SVG path data such as \"M 0 0 L 10 0 Z\"")
		}
		if s.path, err = parsePath(src, sc); err != nil {
			return nil, fmt.Errorf("path: %w", err)
		}
	case kCircle:
		err = nums("circle", 3, "[cx, cy, r]")
	case kEllipse:
		err = nums("ellipse", 4, "[cx, cy, rx, ry]")
	case kRect:
		err = nums("rect", 4, "[x, y, width, height]")
	case kLine:
		l, ok := m.get("line").([]any)
		if !ok || len(l) < 2 {
			return nil, fmt.Errorf("line must be a list of at least two points [x, y] (or [x, y, part])")
		}
		for j, e := range l {
			pl, ok := e.([]any)
			if !ok || len(pl) < 2 || len(pl) > 3 {
				return nil, fmt.Errorf("line point %d must be [x, y] or [x, y, part]", j)
			}
			lp := linePt{part: -1}
			if lp.x, err = parseNum(pl[0], sc); err != nil {
				return nil, fmt.Errorf("line point %d: %w", j, err)
			}
			if lp.y, err = parseNum(pl[1], sc); err != nil {
				return nil, fmt.Errorf("line point %d: %w", j, err)
			}
			if len(pl) == 3 {
				id, _ := asString(pl[2])
				pi, ok := d.partIdx[id]
				if !ok {
					return nil, fmt.Errorf("line point %d: part %q does not exist%s", j, id, hintOf(id, d.partIDs()))
				}
				lp.part = pi
			}
			s.pts = append(s.pts, lp)
		}
	case kText:
		s.text, _ = asString(m.get("text"))
		if s.at, err = pair(m.get("at"), sc, "at"); err != nil {
			return nil, err
		}
		switch a, _ := m.get("align").(string); a {
		case "", "left":
		case "center", "centre":
			s.align = 1
		case "right":
			s.align = 2
		default:
			return nil, fmt.Errorf("align must be left, center or right")
		}
	case kGroup:
		if s.children, err = d.compileShapes(m.get("group"), "group"); err != nil {
			return nil, err
		}
		if m.has("clip") {
			if s.clip, err = d.compileShapes(m.get("clip"), "clip"); err != nil {
				return nil, err
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if m.has("clip") && s.kind != kGroup {
		return nil, fmt.Errorf("clip belongs on a group shape")
	}
	if v, ok := m.get("closed").(bool); ok {
		s.closed = v
	}
	for _, f := range []struct {
		key string
		dst *Num
	}{{"width", &s.width}, {"outline", &s.outline}, {"opacity", &s.opacity}, {"blur", &s.blur}, {"size", &s.size}} {
		if v := m.get(f.key); v != nil {
			if *f.dst, err = parseNum(v, sc); err != nil {
				return nil, fmt.Errorf("%s: %w", f.key, err)
			}
		}
	}
	if v := m.get("rotate"); v != nil {
		if s.rotate, err = parseNum(v, sc); err != nil {
			return nil, fmt.Errorf("rotate: %w", err)
		}
		s.hasRot = true
		if s.origin, err = pair(m.get("origin"), sc, "origin"); err != nil {
			return nil, err
		}
	}
	if v := m.get("radius"); v != nil {
		if l, ok := v.([]any); ok {
			if s.radius, err = pair(l, sc, "radius"); err != nil {
				return nil, err
			}
		} else {
			n, err := parseNum(v, sc)
			if err != nil {
				return nil, fmt.Errorf("radius: %w", err)
			}
			s.radius = [2]Num{n, n}
		}
	} else {
		s.radius = [2]Num{Const(0), Const(0)}
	}
	if s.fill, err = d.paintOf(m.get("fill")); err != nil {
		return nil, fmt.Errorf("fill: %w", err)
	}
	stroke := m.get("stroke")
	if s.kind == kLine && stroke == nil {
		stroke = m.get("color")
		if stroke == nil {
			stroke = "#000000"
		}
	}
	if s.stroke, err = d.paintOf(stroke); err != nil {
		return nil, fmt.Errorf("stroke: %w", err)
	}
	if s.outColor, err = d.paintOf(m.get("outlineColor")); err != nil {
		return nil, fmt.Errorf("outlineColor: %w", err)
	}
	if s.outColor == nil {
		s.outColor = &paintSpec{c: d.outline}
	}
	if s.kind == kText && s.fill == nil && s.stroke == nil {
		s.fill = &paintSpec{c: color.NRGBA{A: 255}}
	}
	return s, nil
}

func (d *Drawing) paintOf(v any) (*paintSpec, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		c, err := d.color(x)
		if err != nil {
			return nil, err
		}
		if c.A == 0 {
			return nil, nil
		}
		return &paintSpec{c: c}, nil
	case *omap:
		if err := x.unknown("from", "to", "colors"); err != nil {
			return nil, fmt.Errorf("a gradient is {from: [x, y], to: [x, y], colors: [...]}: %w", err)
		}
		p := &paintSpec{grad: true}
		sc := d.scope("", false)
		var err error
		if p.from, err = pair(x.get("from"), sc, "from"); err != nil {
			return nil, err
		}
		if p.to, err = pair(x.get("to"), sc, "to"); err != nil {
			return nil, err
		}
		cl, _ := x.get("colors").([]any)
		if len(cl) < 2 {
			return nil, fmt.Errorf("a gradient needs at least two colors")
		}
		for i, e := range cl {
			s, _ := e.(string)
			c, err := d.color(s)
			if err != nil {
				return nil, err
			}
			p.stops = append(p.stops, gradStop{at: float64(i) / float64(len(cl)-1), c: c})
		}
		return p, nil
	}
	return nil, fmt.Errorf("%v is not a colour", v)
}

func (d *Drawing) color(s string) (color.NRGBA, error) {
	s = strings.TrimSpace(s)
	if c, ok := d.palette[s]; ok {
		return c, nil
	}
	if s == "none" || s == "transparent" {
		return color.NRGBA{}, nil
	}
	if !strings.HasPrefix(s, "#") {
		names := make([]string, 0, len(d.palette))
		for k := range d.palette {
			names = append(names, k)
		}
		sort.Strings(names)
		return color.NRGBA{}, fmt.Errorf("colour %q is not #RRGGBB, #RRGGBBAA or a palette name%s", s, hintOf(s, names))
	}
	return parseHex(s)
}

// parseHex reads #RGB, #RRGGBB or #RRGGBBAA.
func parseHex(s string) (color.NRGBA, error) {
	t := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(t) == 3 {
		t = string([]byte{t[0], t[0], t[1], t[1], t[2], t[2]})
	}
	if len(t) == 6 {
		t += "ff"
	}
	if len(t) != 8 {
		return color.NRGBA{}, fmt.Errorf("colour %q is not #RRGGBB or #RRGGBBAA", s)
	}
	v, err := strconv.ParseUint(t, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("colour %q is not #RRGGBB or #RRGGBBAA", s)
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, nil
}
