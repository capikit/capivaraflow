package puppet

// State holds the values of one frame of a drawing: every slot (signals,
// channels, derived values) and the variant picked for each part.
type State struct {
	V     []float64
	Picks []string
}

// NewState returns the drawing at rest: channel defaults, default variants.
func (d *Drawing) NewState() *State {
	st := &State{V: append([]float64(nil), d.defaults...), Picks: make([]string, len(d.parts))}
	return st
}

// Reset puts the channels back to their defaults (signals are kept).
func (d *Drawing) Reset(st *State) {
	copy(st.V[numSignals:], d.defaults[numSignals:])
	for i := range st.Picks {
		st.Picks[i] = ""
	}
}

// Set gives a channel a value; unknown names are ignored.
func (d *Drawing) Set(st *State, name string, v float64) {
	if d.HasChannel(name) {
		st.V[d.slots[name]] = v
	}
}

// Get returns a slot's value by name.
func (d *Drawing) Get(st *State, name string) float64 {
	if i, ok := d.slots[name]; ok {
		return st.V[i]
	}
	return 0
}

// transforms computes every part's transform (drawing units to pixels)
// and opacity, parents first.
func (d *Drawing) transforms(m mat, v []float64, opacity float64) ([]mat, []float64) {
	mats := make([]mat, len(d.parts))
	ops := make([]float64, len(d.parts))
	for _, i := range d.order {
		p := d.parts[i]
		base, op := m, opacity
		if p.parent >= 0 {
			base, op = mats[p.parent], ops[p.parent]
		}
		local := translate(p.pivot[0].At(v)+p.offset[0].At(v), p.pivot[1].At(v)+p.offset[1].At(v))
		if a := p.angle.At(v); a != 0 {
			local = local.mul(rotate(a))
		}
		if sx, sy := p.scale[0].At(v), p.scale[1].At(v); sx != 1 || sy != 1 {
			local = local.mul(scaleM(sx, sy))
		}
		mats[i] = base.mul(local)
		ops[i] = op * p.opacity.At(v)
	}
	return mats, ops
}

type drawCtx struct {
	d    *Drawing
	cv   *Canvas
	v    []float64
	mats []mat
}

// Draw paints the drawing on a canvas through the transform m (drawing
// units to pixels).
func (d *Drawing) Draw(cv *Canvas, m mat, st *State, opacity float64) {
	v := st.V
	for _, dv := range d.derived {
		v[dv.slot] = dv.n.At(v)
	}
	mats, ops := d.transforms(m, v, opacity)
	dc := &drawCtx{d: d, cv: cv, v: v, mats: mats}
	for i, p := range d.parts {
		if ops[i] <= 0.002 {
			continue
		}
		shapes := dc.shapesOf(i, st)
		if len(shapes) == 0 {
			continue
		}
		var old *mask
		clipped := false
		if p.clip >= 0 {
			var cs []contour
			for _, s := range dc.shapesOf(p.clip, st) {
				cs = append(cs, dc.outline(s, mats[p.clip])...)
			}
			old = cv.pushClip(cs)
			clipped = true
		}
		for _, s := range shapes {
			dc.draw(s, mats[i], ops[i])
		}
		if clipped {
			cv.popClip(old)
		}
	}
}

func (dc *drawCtx) shapesOf(i int, st *State) []*shape {
	p := dc.d.parts[i]
	if p.variants == nil {
		return p.shapes
	}
	name := st.Picks[i]
	if _, ok := p.variants[name]; !ok {
		name = p.def
	}
	return append(p.shapes[:len(p.shapes):len(p.shapes)], p.variants[name]...)
}

// shapeMat applies a shape's own rotation.
func (dc *drawCtx) shapeMat(s *shape, m mat) mat {
	if !s.hasRot {
		return m
	}
	ox, oy := s.origin[0].At(dc.v), s.origin[1].At(dc.v)
	return m.mul(translate(ox, oy)).mul(rotate(s.rotate.At(dc.v))).mul(translate(-ox, -oy))
}

// outline returns a shape's area as contours in pixels (for fills and
// clips); lines give their stroke's area.
func (dc *drawCtx) outline(s *shape, m mat) []contour {
	m = dc.shapeMat(s, m)
	v := dc.v
	b := &pathBuilder{m: m}
	switch s.kind {
	case kPath:
		s.path.build(b, v)
		// Fills close every sub-path.
		cs := b.done()
		for i := range cs {
			cs[i].closed = true
		}
		return cs
	case kCircle:
		r := s.n[2].At(v)
		b.ellipse(s.n[0].At(v), s.n[1].At(v), r, r)
	case kEllipse:
		b.ellipse(s.n[0].At(v), s.n[1].At(v), s.n[2].At(v), s.n[3].At(v))
	case kRect:
		b.roundRect(s.n[0].At(v), s.n[1].At(v), s.n[2].At(v), s.n[3].At(v), s.radius[0].At(v), s.radius[1].At(v))
	case kText:
		x, y := s.at[0].At(v), s.at[1].At(v)
		size := s.size.At(v)
		switch s.align {
		case 1:
			x -= textWidth(s.text, size) / 2
		case 2:
			x -= textWidth(s.text, size)
		}
		textPath(b, s.text, x, y, size)
	case kLine:
		return strokeOutline(dc.linePts(s, m), s.width.At(v)*m.unit())
	case kGroup:
		var out []contour
		for _, c := range s.children {
			out = append(out, dc.outline(c, m)...)
		}
		return out
	}
	return b.done()
}

func (dc *drawCtx) linePts(s *shape, m mat) []contour {
	pts := make([]pt, len(s.pts))
	for i, p := range s.pts {
		mm := m
		if p.part >= 0 {
			mm = dc.mats[p.part]
		}
		pts[i] = mm.apply(p.x.At(dc.v), p.y.At(dc.v))
	}
	return []contour{{pts: pts, closed: s.closed}}
}

func (dc *drawCtx) paint(ps *paintSpec, m mat, opacity float64) paint {
	if !ps.grad {
		return solidPaint(ps.c, opacity)
	}
	p0 := m.apply(ps.from[0].At(dc.v), ps.from[1].At(dc.v))
	p1 := m.apply(ps.to[0].At(dc.v), ps.to[1].At(dc.v))
	dx, dy := p1.x-p0.x, p1.y-p0.y
	l2 := dx*dx + dy*dy
	if l2 < 1e-9 {
		return solidPaint(ps.stops[0].c, opacity)
	}
	g := &gradPaint{gx: dx / l2, gy: dy / l2, g0: -(p0.x*dx + p0.y*dy) / l2, stops: ps.stops}
	return paint{solid: solidPaint(ps.stops[0].c, opacity).solid, grad: g}.withFactor(opacity)
}

func (p paint) withFactor(opacity float64) paint {
	p.solid.A = uint16(65535*clamp01(opacity) + 0.5)
	return p
}

func (dc *drawCtx) draw(s *shape, m mat, opacity float64) {
	v := dc.v
	opacity *= s.opacity.At(v)
	if opacity <= 0.002 {
		return
	}
	cv := dc.cv
	switch s.kind {
	case kGroup:
		mm := dc.shapeMat(s, m)
		var old *mask
		if len(s.clip) > 0 {
			var cs []contour
			for _, c := range s.clip {
				cs = append(cs, dc.outline(c, mm)...)
			}
			old = cv.pushClip(cs)
		}
		for _, c := range s.children {
			dc.draw(c, mm, opacity)
		}
		if len(s.clip) > 0 {
			cv.popClip(old)
		}
		return
	case kLine:
		mm := dc.shapeMat(s, m)
		cs := dc.linePts(s, mm)
		w := s.width.At(v) * mm.unit()
		if o := s.outline.At(v); o > 0 {
			cv.fill(strokeOutline(cs, w+2*o*mm.unit()), dc.paint(s.outColor, mm, opacity), 0)
		}
		if s.stroke != nil {
			cv.fill(strokeOutline(cs, w), dc.paint(s.stroke, mm, opacity), 0)
		}
		return
	}
	mm := dc.shapeMat(s, m)
	var cs []contour
	if s.kind == kPath {
		b := &pathBuilder{m: mm}
		s.path.build(b, v)
		cs = b.done()
	} else {
		cs = dc.outline(s, m)
	}
	if len(cs) == 0 {
		return
	}
	w := s.width.At(v) * mm.unit()
	if s.kind == kText && s.stroke != nil {
		cv.fill(strokeOutline(cs, w), dc.paint(s.stroke, mm, opacity), 0)
	}
	if s.fill != nil {
		blur := s.blur.At(v) * mm.unit()
		cv.fill(cs, dc.paint(s.fill, mm, opacity), blur)
	}
	if s.kind != kText && s.stroke != nil && w > 0 {
		cv.fill(strokeOutline(cs, w), dc.paint(s.stroke, mm, opacity), 0)
	}
}
