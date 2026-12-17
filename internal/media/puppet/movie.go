package puppet

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"sort"
	"strings"

	"capivaraflow/internal/media/align"
	"capivaraflow/internal/media/compose"
)

// Loader reads the files a timeline names (paths in the step's volume).
type Loader interface {
	Drawing(path string) (*Drawing, error)
	Picture(path string) (image.Image, error)
}

// Options are the fixed facts of a video.
type Options struct {
	Width, Height, FPS int
	// Duration of the video in seconds.
	Duration float64
	// Words with their times; `at: {"word": n}` reads them.
	Words []Word
	// Loudness per frame (0..1), before smoothing.
	Loudness []float64
	Language string
	// Cast: actor names to drawings.
	Cast map[string]*Drawing
}

// Movie is a parsed, validated timeline ready to draw frames.
type Movie struct {
	Options
	Frames  int
	talk    []float64
	visemes []string
	starts  []float64 // word starts
	Scenes  []*Scene
	Sounds  []Cue
	Texts   []compose.Text
}

// Cue is a sound played at a moment.
type Cue struct {
	At     float64
	File   any
	Volume float64
}

// Scene is a stretch of the video with its own background, actors and
// camera.
type Scene struct {
	Start, End float64
	Background []*Layer
	Actors     []*Actor
	Shots      []Shot
	Props      []*Prop
}

// Layer is one plane of a background.
type Layer struct {
	Color   *color.NRGBA
	Picture image.Image
	Drawing *Drawing
	Depth   float64
	set     map[string]float64
}

// Actor is a character placed in a scene.
type Actor struct {
	Name        string
	D           *Drawing
	X, Y, Scale float64
	Flip        bool
	Depth       float64
	targets     []target
	blinks      []float64
	phase       float64
	idx         int
}

type target struct {
	at         float64
	vals       []Num // per channel
	picks      []string
	poseChange bool
	speaks     bool
}

// Shot is a camera position: a cut (with a short punch-in) then a slow push.
type Shot struct {
	At, X, Y, Zoom, Push, Punch, Ease float64
}

// Prop is a drawing, picture or inline shapes shown for a while.
type Prop struct {
	At, Until   float64
	Drawing     *Drawing
	Picture     image.Image
	X, Y        float64
	To          *[2]float64
	Scale, Spin float64
	Depth       float64
	Pop         bool
	Opacity     float64
	set         map[string]float64
}

// NewMovie parses and checks the scenes (and sound cues) of a video.
func NewMovie(o Options, scenes, sounds any, ld Loader) (*Movie, error) {
	if o.Width <= 0 || o.Height <= 0 {
		o.Width, o.Height = 1080, 1920
	}
	if o.FPS <= 0 {
		o.FPS = 30
	}
	if o.Duration <= 0 {
		return nil, fmt.Errorf("the video's length is unknown: give an audio file or a duration")
	}
	m := &Movie{Options: o, Frames: int(math.Ceil(o.Duration * float64(o.FPS)))}
	loud := make([]float64, m.Frames+1)
	copy(loud, o.Loudness)
	m.talk = Envelope(loud)
	m.visemes = align.Visemes(o.Words, o.Language, o.FPS, len(loud), loud)
	for _, w := range o.Words {
		m.starts = append(m.starts, w.Start)
	}
	list, err := asSlice(fromPlain(scenes), "scenes")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("scenes is empty: give at least one scene with a background and actors")
	}
	for i, raw := range list {
		sm, ok := raw.(*omap)
		if !ok {
			return nil, fmt.Errorf("scenes[%d] must be an object", i)
		}
		s, err := m.parseScene(sm, i, ld)
		if err != nil {
			return nil, fmt.Errorf("scenes[%d]: %w", i, err)
		}
		if i > 0 && s.Start <= m.Scenes[i-1].Start {
			return nil, fmt.Errorf("scenes[%d]: it starts at %.2fs, not after scene %d (%.2fs); scenes go in time order", i, s.Start, i-1, m.Scenes[i-1].Start)
		}
		m.Scenes = append(m.Scenes, s)
	}
	for i, s := range m.Scenes {
		s.End = o.Duration
		if i+1 < len(m.Scenes) {
			s.End = m.Scenes[i+1].Start
		}
		for _, a := range s.Actors {
			a.blinks = m.blinkTimes(s, a)
		}
	}
	if err := m.parseSounds(sounds); err != nil {
		return nil, err
	}
	// texts need the scenes' ends
	for i, raw := range list {
		sm := raw.(*omap)
		texts, err := asSlice(sm.get("texts"), "texts")
		if err != nil {
			return nil, fmt.Errorf("scenes[%d]: %w", i, err)
		}
		for j, tv := range texts {
			t, err := m.parseText(tv, m.Scenes[i])
			if err != nil {
				return nil, fmt.Errorf("scenes[%d].texts[%d]: %w", i, j, err)
			}
			m.Texts = append(m.Texts, t)
		}
	}
	return m, nil
}

// Time reads a moment: seconds, or {"word": n, "offset": s} for the start
// of word n (counted from 0) plus an offset.
func (m *Movie) Time(v any) (float64, error) {
	switch x := v.(type) {
	case nil:
		return 0, fmt.Errorf("the time is missing")
	case *omap:
		if err := x.unknown("word", "offset"); err != nil {
			return 0, err
		}
		n, err := asFloat(x.get("word"), "word")
		if err != nil {
			return 0, err
		}
		i := int(n)
		if float64(i) != n || i < 0 || i >= len(m.Words) {
			if len(m.Words) == 0 {
				return 0, fmt.Errorf("{\"word\": %v} needs word timings, and none were given", n)
			}
			return 0, fmt.Errorf("word %v does not exist: there are %d words, counted from 0 to %d", n, len(m.Words), len(m.Words)-1)
		}
		off := 0.0
		if x.has("offset") {
			if off, err = asFloat(x.get("offset"), "offset"); err != nil {
				return 0, err
			}
		}
		return math.Max(0, m.Words[i].Start+off), nil
	case map[string]any:
		return m.Time(fromPlain(x))
	}
	f, err := asFloat(v, "a time")
	if err != nil {
		return 0, fmt.Errorf("a time is seconds or {\"word\": n}, got %v", v)
	}
	if f < 0 {
		return 0, fmt.Errorf("a time cannot be negative (%v)", f)
	}
	return f, nil
}

func num(m *omap, key string, def float64) (float64, error) {
	v := m.get(key)
	if v == nil {
		return def, nil
	}
	return asFloat(v, key)
}

func (m *Movie) parseScene(sm *omap, idx int, ld Loader) (*Scene, error) {
	if err := sm.unknown("at", "background", "actors", "shots", "beats", "props", "texts"); err != nil {
		return nil, err
	}
	s := &Scene{}
	if sm.has("at") {
		t, err := m.Time(sm.get("at"))
		if err != nil {
			return nil, fmt.Errorf("at: %w", err)
		}
		s.Start = t
	} else if idx > 0 {
		return nil, fmt.Errorf("at is missing: say when the scene starts, in seconds or {\"word\": n}")
	}
	if idx == 0 {
		s.Start = 0
	}
	// background
	bg := sm.get("background")
	if str, ok := bg.(string); ok {
		bg = []any{&omap{keys: []string{"color"}, vals: map[string]any{"color": str}}}
	}
	layers, err := asSlice(bg, "background")
	if err != nil {
		return nil, err
	}
	for i, lv := range layers {
		l, err := m.parseLayer(lv, ld)
		if err != nil {
			return nil, fmt.Errorf("background[%d]: %w", i, err)
		}
		s.Background = append(s.Background, l)
	}
	actors, err := asSlice(sm.get("actors"), "actors")
	if err != nil {
		return nil, err
	}
	byName := map[string]*Actor{}
	for i, av := range actors {
		a, err := m.parseActor(av, i)
		if err != nil {
			return nil, fmt.Errorf("actors[%d]: %w", i, err)
		}
		if byName[a.Name] != nil {
			return nil, fmt.Errorf("actors[%d]: %q is already in this scene", i, a.Name)
		}
		byName[a.Name] = a
		s.Actors = append(s.Actors, a)
	}
	shots, err := asSlice(sm.get("shots"), "shots")
	if err != nil {
		return nil, err
	}
	for i, sv := range shots {
		sh, err := m.parseShot(sv, s.Start)
		if err != nil {
			return nil, fmt.Errorf("shots[%d]: %w", i, err)
		}
		s.Shots = append(s.Shots, sh)
	}
	sort.SliceStable(s.Shots, func(i, j int) bool { return s.Shots[i].At < s.Shots[j].At })
	beats, err := asSlice(sm.get("beats"), "beats")
	if err != nil {
		return nil, err
	}
	type rawBeat struct {
		at float64
		m  *omap
		i  int
	}
	perActor := map[*Actor][]rawBeat{}
	for i, bv := range beats {
		bm, ok := bv.(*omap)
		if !ok {
			return nil, fmt.Errorf("beats[%d] must be an object", i)
		}
		if err := bm.unknown("at", "actor", "pose", "expression", "look", "turn", "set", "speaks"); err != nil {
			return nil, fmt.Errorf("beats[%d]: %w", i, err)
		}
		at, err := m.Time(bm.get("at"))
		if err != nil {
			return nil, fmt.Errorf("beats[%d].at: %w", i, err)
		}
		name, _ := asString(bm.get("actor"))
		var a *Actor
		if name == "" {
			if len(s.Actors) != 1 {
				return nil, fmt.Errorf("beats[%d]: say which actor (the scene has %d)", i, len(s.Actors))
			}
			a = s.Actors[0]
		} else if a = byName[name]; a == nil {
			return nil, fmt.Errorf("beats[%d]: actor %q is not in this scene's actors", i, name)
		}
		perActor[a] = append(perActor[a], rawBeat{at: math.Max(at, s.Start), m: bm, i: i})
	}
	for ai, a := range s.Actors {
		var am *omap
		if mm, ok := actors[ai].(*omap); ok {
			am = mm
		}
		bs := perActor[a]
		sort.SliceStable(bs, func(i, j int) bool { return bs[i].at < bs[j].at })
		lay := &layers3{over: map[int]Num{}, speaks: true}
		if v, ok := am.get("speaks").(bool); ok {
			lay.speaks = v
		}
		if err := m.applyBeat(a, lay, am, true); err != nil {
			return nil, fmt.Errorf("actors[%d]: %w", ai, err)
		}
		a.targets = []target{lay.target(a.D, s.Start, false)}
		for _, b := range bs {
			changed := b.m.has("pose")
			if err := m.applyBeat(a, lay, b.m, false); err != nil {
				return nil, fmt.Errorf("beats[%d]: %w", b.i, err)
			}
			a.targets = append(a.targets, lay.target(a.D, b.at, changed))
		}
	}
	props, err := asSlice(sm.get("props"), "props")
	if err != nil {
		return nil, err
	}
	for i, pv := range props {
		p, err := m.parseProp(pv, ld)
		if err != nil {
			return nil, fmt.Errorf("props[%d]: %w", i, err)
		}
		s.Props = append(s.Props, p)
	}
	return s, nil
}

func (m *Movie) parseLayer(v any, ld Loader) (*Layer, error) {
	lm, ok := v.(*omap)
	if !ok {
		return nil, fmt.Errorf("a layer is {color}, {image}, {drawing} or {shapes}, with an optional depth")
	}
	if err := lm.unknown("color", "image", "drawing", "shapes", "depth", "set"); err != nil {
		return nil, err
	}
	l := &Layer{Depth: 1}
	n := 0
	for _, k := range []string{"color", "image", "drawing", "shapes"} {
		if lm.has(k) {
			n++
		}
	}
	if n != 1 {
		return nil, fmt.Errorf("a layer has exactly one of color, image, drawing or shapes")
	}
	var err error
	if l.Depth, err = num(lm, "depth", 1); err != nil {
		return nil, err
	}
	if l.Depth < 0 || l.Depth > 1 {
		return nil, fmt.Errorf("depth is from 0 (far away, does not move) to 1 (moves with the actors), got %v", l.Depth)
	}
	switch {
	case lm.has("color"):
		s, _ := lm.get("color").(string)
		c, err := parseHex(s)
		if err != nil {
			return nil, err
		}
		l.Color = &c
	case lm.has("image"):
		p, _ := asString(lm.get("image"))
		if l.Picture, err = ld.Picture(p); err != nil {
			return nil, fmt.Errorf("image %s: %w", p, err)
		}
	case lm.has("drawing"):
		p, _ := asString(lm.get("drawing"))
		if l.Drawing, err = ld.Drawing(p); err != nil {
			return nil, fmt.Errorf("drawing %s: %w", p, err)
		}
	default:
		if l.Drawing, err = ParseShapes(lm.get("shapes")); err != nil {
			return nil, fmt.Errorf("shapes: %w", err)
		}
	}
	if l.set, err = setOf(lm.get("set"), l.Drawing); err != nil {
		return nil, err
	}
	return l, nil
}

func setOf(v any, d *Drawing) (map[string]float64, error) {
	if v == nil {
		return nil, nil
	}
	sm, err := asMap(v, "set")
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, k := range sm.keys {
		if d == nil || !d.HasChannel(k) {
			return nil, fmt.Errorf("set: %q is not a channel of the drawing", k)
		}
		if out[k], err = asFloat(sm.vals[k], "set "+k); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (m *Movie) parseActor(v any, idx int) (*Actor, error) {
	am, ok := v.(*omap)
	if !ok {
		return nil, fmt.Errorf("an actor is {name, x, y, scale, flip}")
	}
	if err := am.unknown("name", "x", "y", "scale", "flip", "depth", "pose", "expression", "look", "turn", "set", "speaks"); err != nil {
		return nil, err
	}
	name, _ := asString(am.get("name"))
	d := m.Cast[name]
	if d == nil {
		names := make([]string, 0, len(m.Cast))
		for k := range m.Cast {
			names = append(names, k)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("%q is not in the cast (the cast has %s)", name, strings.Join(names, ", "))
	}
	a := &Actor{Name: name, D: d, idx: idx, phase: float64(idx) * 1.7}
	var err error
	if a.X, err = num(am, "x", float64(m.Width)/2); err != nil {
		return nil, err
	}
	if a.Y, err = num(am, "y", float64(m.Height)*0.9); err != nil {
		return nil, err
	}
	if a.Scale, err = num(am, "scale", 1); err != nil {
		return nil, err
	}
	if a.Depth, err = num(am, "depth", 1); err != nil {
		return nil, err
	}
	a.Flip, _ = am.get("flip").(bool)
	return a, nil
}

// layers3 is an actor's state as beats change it: a pose, an expression,
// and single channels set on top (cleared by the next pose).
type layers3 struct {
	pose, expr *preset
	over       map[int]Num
	speaks     bool
}

func (m *Movie) applyBeat(a *Actor, l *layers3, bm *omap, initial bool) error {
	if bm == nil {
		return nil
	}
	d := a.D
	if v, ok := asString(bm.get("pose")); ok && v != "" {
		p := d.poses[v]
		if p == nil {
			return fmt.Errorf("the drawing of %q has no pose %q (it has %s)", a.Name, v, listOr(d.poseNames))
		}
		l.pose = p
		l.over = map[int]Num{}
	}
	if v, ok := asString(bm.get("expression")); ok && v != "" {
		p := d.expressions[v]
		if p == nil {
			return fmt.Errorf("the drawing of %q has no expression %q (it has %s)", a.Name, v, listOr(d.expressionNames))
		}
		l.expr = p
	}
	setCh := func(name string, v any) error {
		if !d.HasChannel(name) {
			return fmt.Errorf("the drawing of %q has no channel %q (it has %s)", a.Name, name, listOr(d.channels))
		}
		f, err := asFloat(v, name)
		if err != nil {
			return err
		}
		l.over[d.slots[name]] = Const(f)
		return nil
	}
	if v := bm.get("look"); v != nil {
		lp, ok := v.([]any)
		if !ok || len(lp) != 2 {
			return fmt.Errorf("look must be [x, y], each from -1 to 1")
		}
		if err := setCh("look.x", lp[0]); err != nil {
			return fmt.Errorf("look: %w", err)
		}
		if err := setCh("look.y", lp[1]); err != nil {
			return fmt.Errorf("look: %w", err)
		}
	}
	if v := bm.get("turn"); v != nil {
		if err := setCh("turn", v); err != nil {
			return err
		}
	}
	if v := bm.get("set"); v != nil {
		sm, err := asMap(v, "set")
		if err != nil {
			return err
		}
		for _, k := range sm.keys {
			if err := setCh(k, sm.vals[k]); err != nil {
				return err
			}
		}
	}
	if v, ok := bm.get("speaks").(bool); ok {
		l.speaks = v
	}
	return nil
}

func listOr(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

func (l *layers3) target(d *Drawing, at float64, poseChange bool) target {
	t := target{at: at, poseChange: poseChange, speaks: l.speaks,
		vals: make([]Num, len(d.channels)), picks: make([]string, len(d.parts))}
	for i := range d.channels {
		t.vals[i] = Const(d.defaults[numSignals+i])
	}
	for _, p := range []*preset{l.pose, l.expr} {
		if p == nil {
			continue
		}
		for _, pv := range p.vals {
			t.vals[pv.slot-numSignals] = pv.n
		}
		for pi, name := range p.picks {
			t.picks[pi] = name
		}
	}
	for slot, n := range l.over {
		t.vals[slot-numSignals] = n
	}
	return t
}

func (m *Movie) parseShot(v any, sceneStart float64) (Shot, error) {
	sm, ok := v.(*omap)
	if !ok {
		return Shot{}, fmt.Errorf("a shot is {at, x, y, zoom, push}")
	}
	if err := sm.unknown("at", "x", "y", "zoom", "push", "punch", "ease"); err != nil {
		return Shot{}, err
	}
	sh := Shot{At: sceneStart}
	var err error
	if sm.has("at") {
		if sh.At, err = m.Time(sm.get("at")); err != nil {
			return sh, fmt.Errorf("at: %w", err)
		}
		sh.At = math.Max(sh.At, sceneStart)
	}
	for _, f := range []struct {
		k   string
		dst *float64
		def float64
	}{{"x", &sh.X, float64(m.Width) / 2}, {"y", &sh.Y, float64(m.Height) / 2}, {"zoom", &sh.Zoom, 1},
		{"push", &sh.Push, 0.04}, {"punch", &sh.Punch, 0.06}, {"ease", &sh.Ease, 0}} {
		if *f.dst, err = num(sm, f.k, f.def); err != nil {
			return sh, err
		}
	}
	if sh.Zoom <= 0.05 || sh.Zoom > 20 {
		return sh, fmt.Errorf("zoom must be above 0.05 and at most 20, got %v", sh.Zoom)
	}
	return sh, nil
}

func (m *Movie) parseProp(v any, ld Loader) (*Prop, error) {
	pm, ok := v.(*omap)
	if !ok {
		return nil, fmt.Errorf("a prop is {at, until, drawing|image|shapes, x, y}")
	}
	if err := pm.unknown("at", "until", "drawing", "image", "shapes", "x", "y", "to", "scale", "spin", "depth", "pop", "opacity", "set"); err != nil {
		return nil, err
	}
	p := &Prop{Pop: true, Until: math.Inf(1)}
	var err error
	if p.At, err = m.Time(pm.get("at")); err != nil {
		return nil, fmt.Errorf("at: %w", err)
	}
	if pm.has("until") {
		if p.Until, err = m.Time(pm.get("until")); err != nil {
			return nil, fmt.Errorf("until: %w", err)
		}
		if p.Until <= p.At {
			return nil, fmt.Errorf("until (%.2fs) must come after at (%.2fs)", p.Until, p.At)
		}
	}
	n := 0
	for _, k := range []string{"drawing", "image", "shapes"} {
		if pm.has(k) {
			n++
		}
	}
	if n != 1 {
		return nil, fmt.Errorf("a prop has exactly one of drawing, image or shapes")
	}
	switch {
	case pm.has("drawing"):
		path, _ := asString(pm.get("drawing"))
		if p.Drawing, err = ld.Drawing(path); err != nil {
			return nil, fmt.Errorf("drawing %s: %w", path, err)
		}
	case pm.has("image"):
		path, _ := asString(pm.get("image"))
		if p.Picture, err = ld.Picture(path); err != nil {
			return nil, fmt.Errorf("image %s: %w", path, err)
		}
	default:
		if p.Drawing, err = ParseShapes(pm.get("shapes")); err != nil {
			return nil, fmt.Errorf("shapes: %w", err)
		}
	}
	for _, f := range []struct {
		k   string
		dst *float64
		def float64
	}{{"x", &p.X, 0}, {"y", &p.Y, 0}, {"scale", &p.Scale, 1}, {"spin", &p.Spin, 0}, {"depth", &p.Depth, 1}, {"opacity", &p.Opacity, 1}} {
		if *f.dst, err = num(pm, f.k, f.def); err != nil {
			return nil, err
		}
	}
	if v, ok := pm.get("pop").(bool); ok {
		p.Pop = v
	}
	if v := pm.get("to"); v != nil {
		l, ok := v.([]any)
		if !ok || len(l) != 2 {
			return nil, fmt.Errorf("to must be [x, y]")
		}
		var to [2]float64
		for i := range 2 {
			if to[i], err = asFloat(l[i], "to"); err != nil {
				return nil, err
			}
		}
		if math.IsInf(p.Until, 1) {
			return nil, fmt.Errorf("a prop that moves (to) needs until: the move lasts from at to until")
		}
		p.To = &to
	}
	if p.set, err = setOf(pm.get("set"), p.Drawing); err != nil {
		return nil, err
	}
	return p, nil
}

func (m *Movie) parseText(v any, s *Scene) (compose.Text, error) {
	tm, ok := v.(*omap)
	if !ok {
		return compose.Text{}, fmt.Errorf("a text is {at, until, lines, position, style, size}")
	}
	if err := tm.unknown("at", "until", "lines", "text", "position", "style", "size", "reveal", "highlightLast"); err != nil {
		return compose.Text{}, err
	}
	t := compose.Text{Start: s.Start, End: s.End}
	var err error
	if tm.has("at") {
		if t.Start, err = m.Time(tm.get("at")); err != nil {
			return t, fmt.Errorf("at: %w", err)
		}
	}
	if tm.has("until") {
		if t.End, err = m.Time(tm.get("until")); err != nil {
			return t, fmt.Errorf("until: %w", err)
		}
	}
	if t.End <= t.Start {
		return t, fmt.Errorf("until (%.2fs) must come after at (%.2fs)", t.End, t.Start)
	}
	switch l := tm.get("lines").(type) {
	case []any:
		for _, e := range l {
			if s, ok := asString(e); ok {
				t.Lines = append(t.Lines, s)
			}
		}
	case string:
		t.Lines = append(t.Lines, l)
	}
	if s, ok := asString(tm.get("text")); ok && s != "" {
		t.Lines = append(t.Lines, s)
	}
	if len(t.Lines) == 0 {
		return t, fmt.Errorf("lines is empty")
	}
	t.Position, _ = tm.get("position").(string)
	t.Style, _ = tm.get("style").(string)
	t.Size, _ = tm.get("size").(string)
	t.Reveal, _ = tm.get("reveal").(bool)
	t.HighlightLast, _ = tm.get("highlightLast").(bool)
	return t, nil
}

func (m *Movie) parseSounds(v any) error {
	list, err := asSlice(fromPlain(v), "sounds")
	if err != nil {
		return err
	}
	for i, e := range list {
		sm, ok := e.(*omap)
		if !ok {
			return fmt.Errorf("sounds[%d] must be {at, file, volume}", i)
		}
		if err := sm.unknown("at", "file", "volume"); err != nil {
			return fmt.Errorf("sounds[%d]: %w", i, err)
		}
		c := Cue{Volume: 1}
		if c.At, err = m.Time(sm.get("at")); err != nil {
			return fmt.Errorf("sounds[%d].at: %w", i, err)
		}
		if c.At >= m.Duration {
			return fmt.Errorf("sounds[%d]: at %.2fs is after the end of the video (%.2fs)", i, c.At, m.Duration)
		}
		c.File = sm.get("file")
		if c.File == nil {
			return fmt.Errorf("sounds[%d]: file is missing", i)
		}
		if fm, ok := c.File.(*omap); ok { // a volume reference
			plain := map[string]any{}
			for _, k := range fm.keys {
				plain[k] = fm.vals[k]
			}
			c.File = plain
		}
		if c.Volume, err = num(sm, "volume", 1); err != nil {
			return fmt.Errorf("sounds[%d]: %w", i, err)
		}
		m.Sounds = append(m.Sounds, c)
	}
	return nil
}

func (m *Movie) blinkTimes(s *Scene, a *Actor) []float64 {
	r := rand.New(rand.NewPCG(uint64(a.idx)+7, uint64(s.Start*1000)+3))
	var out []float64
	for t := s.Start + 0.6 + r.Float64()*0.5; t < s.End; t += 1.8 + r.Float64()*1.8 {
		out = append(out, t)
	}
	for i, sh := range s.Shots {
		if i > 0 || sh.At > s.Start {
			out = append(out, sh.At+0.05)
		}
	}
	return out
}

// easing
func easeIO(t float64) float64 {
	t = clamp01(t)
	return t * t * (3 - 2*t)
}

func easeOut(t float64) float64 {
	t = clamp01(t)
	return 1 - (1-t)*(1-t)*(1-t)
}

func easeOutBack(t, k float64) float64 {
	t = clamp01(t) - 1
	return t*t*((k+1)*t+k) + 1
}

// SceneAt returns the scene shown at time t.
func (m *Movie) SceneAt(t float64) *Scene {
	s := m.Scenes[0]
	for _, x := range m.Scenes {
		if t >= x.Start {
			s = x
		}
	}
	return s
}

type camera struct{ x, y, zoom float64 }

func (m *Movie) cameraAt(s *Scene, t float64) camera {
	if len(s.Shots) == 0 {
		return camera{float64(m.Width) / 2, float64(m.Height) / 2, 1}
	}
	i := 0
	for k, sh := range s.Shots {
		if t >= sh.At {
			i = k
		}
	}
	return m.shotCam(s, i, t)
}

func (m *Movie) shotCam(s *Scene, i int, t float64) camera {
	sh := s.Shots[i]
	end := s.End
	if i+1 < len(s.Shots) {
		end = s.Shots[i+1].At
	}
	p := (t - sh.At) / math.Max(end-sh.At, 0.1)
	c := camera{sh.X, sh.Y, sh.Zoom * (1 + sh.Push*easeIO(p))}
	if sh.Ease > 0 && i > 0 {
		if u := (t - sh.At) / sh.Ease; u < 1 {
			from := m.shotCam(s, i-1, sh.At)
			e := easeIO(u)
			c.x = from.x + (c.x-from.x)*e
			c.y = from.y + (c.y-from.y)*e
			c.zoom = from.zoom + (c.zoom-from.zoom)*e
		}
	} else {
		c.zoom *= 1 + sh.Punch*(1-easeOut((t-sh.At)/0.2))
	}
	return c
}

// view returns the transform from world units to pixels for a plane at a
// depth: far planes (depth 0) stay still, near ones (1) follow the camera.
func (m *Movie) view(c camera, depth float64) mat {
	w2, h2 := float64(m.Width)/2, float64(m.Height)/2
	z := 1 + (c.zoom-1)*depth
	cx, cy := w2+(c.x-w2)*depth, h2+(c.y-h2)*depth
	return translate(w2, h2).mul(scaleM(z, z)).mul(translate(-cx, -cy))
}

// Frame draws frame f on the canvas.
func (m *Movie) Frame(cv *Canvas, f int) {
	t := float64(f) / float64(m.FPS)
	s := m.SceneAt(t)
	cam := m.cameraAt(s, t)
	cv.Clear(color.NRGBA{A: 255})
	type item struct {
		depth float64
		draw  func()
	}
	var items []item
	for _, a := range s.Actors {
		items = append(items, item{a.Depth, func() { m.drawActor(cv, s, a, cam, t, f) }})
	}
	for _, p := range s.Props {
		if t < p.At || t >= p.Until {
			continue
		}
		items = append(items, item{p.Depth, func() { m.drawProp(cv, p, cam, t) }})
	}
	done := make([]bool, len(items))
	flush := func(maxDepth float64, all bool) {
		for i, it := range items {
			if !done[i] && (all || it.depth < maxDepth) {
				it.draw()
				done[i] = true
			}
		}
	}
	for _, l := range s.Background {
		// items nearer than every remaining layer go before it
		flush(l.Depth, false)
		m.drawLayer(cv, l, cam, t)
	}
	flush(0, true)
}

func (m *Movie) drawLayer(cv *Canvas, l *Layer, cam camera, t float64) {
	switch {
	case l.Color != nil:
		cv.Clear(*l.Color)
	case l.Picture != nil:
		b := l.Picture.Bounds()
		sc := math.Max(float64(m.Width)/float64(b.Dx()), float64(m.Height)/float64(b.Dy()))
		ox, oy := (float64(m.Width)-float64(b.Dx())*sc)/2, (float64(m.Height)-float64(b.Dy())*sc)/2
		cv.drawImage(l.Picture, m.view(cam, l.Depth).mul(translate(ox, oy)).mul(scaleM(sc, sc)).mul(translate(-float64(b.Min.X), -float64(b.Min.Y))), 1)
	case l.Drawing != nil:
		st := l.Drawing.NewState()
		st.V[sigTime] = t
		for k, v := range l.set {
			l.Drawing.Set(st, k, v)
		}
		l.Drawing.Draw(cv, m.view(cam, l.Depth), st, 1)
	}
}

func (m *Movie) drawProp(cv *Canvas, p *Prop, cam camera, t float64) {
	x, y := p.X, p.Y
	if p.To != nil {
		u := easeIO((t - p.At) / (p.Until - p.At))
		x, y = x+(p.To[0]-x)*u, y+(p.To[1]-y)*u
	}
	k := p.Scale
	if p.Pop {
		k *= math.Max(easeOutBack((t-p.At)/0.3, 1.8), 0)
	}
	if k <= 0 {
		return
	}
	mm := m.view(cam, p.Depth).mul(translate(x, y))
	if p.Spin != 0 {
		mm = mm.mul(rotate(p.Spin * (t - p.At)))
	}
	mm = mm.mul(scaleM(k, k))
	if p.Picture != nil {
		b := p.Picture.Bounds()
		cv.drawImage(p.Picture, mm.mul(translate(-float64(b.Min.X)-float64(b.Dx())/2, -float64(b.Min.Y)-float64(b.Dy())/2)), p.Opacity)
		return
	}
	st := p.Drawing.NewState()
	st.V[sigTime] = t
	for k, v := range p.set {
		p.Drawing.Set(st, k, v)
	}
	p.Drawing.Draw(cv, mm, st, p.Opacity)
}

// ActorState computes an actor's values at time t (frame f): signals,
// blended channels and variant picks.
func (m *Movie) ActorState(s *Scene, a *Actor, t float64, f int) *State {
	d := a.D
	st := d.NewState()
	v := st.V
	k := 0
	for i, tg := range a.targets {
		if t >= tg.at {
			k = i
		}
	}
	cur := a.targets[k]
	talk := 0.0
	if cur.speaks && f < len(m.talk) {
		talk = m.talk[f]
	}
	v[sigTime] = t
	v[sigTalk] = talk
	v[sigBreath] = math.Sin(2*math.Pi*t/2.6 + a.phase)
	v[sigSway] = math.Sin(0.8*t + a.phase)
	// a nod at the start of every word, eased in and out
	nod := 0.0
	j := sort.SearchFloat64s(m.starts, t+1e-9)
	for i := j - 1; i >= 0 && t-m.starts[i] < 0.35; i-- {
		if d := t - m.starts[i]; d >= 0 {
			nod = math.Max(nod, math.Sin(d/0.35*math.Pi))
		}
	}
	v[sigNod] = nod * talk
	bl := 9.0
	for _, b := range a.blinks {
		bl = math.Min(bl, math.Abs(t-b))
	}
	switch {
	case bl < 0.04:
		v[sigBlink] = 1
	case bl < 0.1:
		v[sigBlink] = 1 - (bl-0.04)/0.06
	}
	since := -1.0
	for i := k; i > 0; i-- {
		if a.targets[i].poseChange {
			since = t - a.targets[i].at
			break
		}
	}
	if since >= 0 && since < 0.25 {
		v[sigSquash] = math.Sin(since / 0.25 * math.Pi)
	}
	// blend from the previous target
	u := 1.0
	prev := cur
	if k > 0 {
		prev = a.targets[k-1]
		if cur.poseChange {
			u = easeOutBack((t-cur.at)/0.28, 1.6)
		} else {
			u = easeIO((t - cur.at) / 0.25)
		}
	}
	for i := range d.channels {
		b := cur.vals[i].At(v)
		if u != 1 {
			a0 := prev.vals[i].At(v)
			b = a0 + (b-a0)*u
		}
		v[numSignals+i] = b
	}
	for i := range st.Picks {
		if u > 0.5 {
			st.Picks[i] = cur.picks[i]
		} else {
			st.Picks[i] = prev.picks[i]
		}
	}
	if d.visemePart >= 0 {
		vis := "X"
		if talk > 0 && f < len(m.visemes) {
			vis = m.visemes[f]
		}
		st.Picks[d.visemePart] = d.mouth(vis)
	}
	return st
}

// mouth picks the drawing's variant for a mouth shape.
func (d *Drawing) mouth(v string) string {
	p := d.parts[d.visemePart]
	if _, ok := p.variants[v]; ok {
		return v
	}
	for _, alt := range visemeFallback[v] {
		if _, ok := p.variants[alt]; ok {
			return alt
		}
	}
	return "X"
}

func (m *Movie) drawActor(cv *Canvas, s *Scene, a *Actor, cam camera, t float64, f int) {
	st := m.ActorState(s, a, t, f)
	sx := a.Scale
	if a.Flip {
		sx = -sx
	}
	a.D.Draw(cv, m.view(cam, a.Depth).mul(translate(a.X, a.Y)).mul(scaleM(sx, a.Scale)), st, 1)
}

// Describe lists the vocabulary of every cast member.
func Describe(cast map[string]*Drawing) map[string]Info {
	out := map[string]Info{}
	for k, d := range cast {
		out[k] = d.Info()
	}
	return out
}
