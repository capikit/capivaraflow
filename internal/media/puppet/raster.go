package puppet

import (
	"image"
	"image/color"
	"math"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/vector"
)

// The renderer draws antialiased polygons with golang.org/x/image/vector
// (BSD-3-Clause): curves are flattened here, strokes are built as a union
// of segment quads, round joins and round caps (all wound the same way,
// which the rasterizer's coverage accumulation merges without seams), and
// clipping, blur and gradients go through an alpha mask.

// mat is a 2D affine transform: x' = a*x + c*y + e, y' = b*x + d*y + f.
type mat struct{ a, b, c, d, e, f float64 }

var identity = mat{a: 1, d: 1}

// mul returns m·n: n is applied first.
func (m mat) mul(n mat) mat {
	return mat{
		a: m.a*n.a + m.c*n.b, b: m.b*n.a + m.d*n.b,
		c: m.a*n.c + m.c*n.d, d: m.b*n.c + m.d*n.d,
		e: m.a*n.e + m.c*n.f + m.e, f: m.b*n.e + m.d*n.f + m.f,
	}
}

func translate(x, y float64) mat { return mat{a: 1, d: 1, e: x, f: y} }
func scaleM(x, y float64) mat    { return mat{a: x, d: y} }

// rotate turns by deg degrees; with y pointing down a positive angle
// turns clockwise on screen.
func rotate(deg float64) mat {
	s, c := math.Sincos(deg * math.Pi / 180)
	return mat{a: c, b: s, c: -s, d: c}
}

func (m mat) apply(x, y float64) pt { return pt{m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f} }

// unit returns the average length a unit gets on screen.
func (m mat) unit() float64 { return math.Sqrt(math.Abs(m.a*m.d - m.b*m.c)) }

func (m mat) invert() mat {
	det := m.a*m.d - m.b*m.c
	if det == 0 {
		return identity
	}
	id := 1 / det
	return mat{
		a: m.d * id, b: -m.b * id, c: -m.c * id, d: m.a * id,
		e: (m.c*m.f - m.d*m.e) * id, f: (m.b*m.e - m.a*m.f) * id,
	}
}

type pt struct{ x, y float64 }

func (p pt) sub(q pt) pt           { return pt{p.x - q.x, p.y - q.y} }
func (p pt) add(q pt) pt           { return pt{p.x + q.x, p.y + q.y} }
func (p pt) mul(k float64) pt      { return pt{p.x * k, p.y * k} }
func (p pt) len() float64          { return math.Hypot(p.x, p.y) }
func lerpPt(a, b pt, t float64) pt { return pt{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t} }

// contour is a flattened sub-path in screen pixels.
type contour struct {
	pts    []pt
	closed bool
}

// tolerance is how far, in pixels, a flattened curve may stray.
const tolerance = 0.2

// pathBuilder flattens a path given in local units through a transform.
type pathBuilder struct {
	m     mat
	out   []contour
	cur   []pt
	start pt
	pen   pt // local
	open  bool
}

func (b *pathBuilder) moveTo(x, y float64) {
	b.flush(false)
	b.pen = pt{x, y}
	b.start = b.pen
	b.cur = append(b.cur[:0:0], b.m.apply(x, y))
	b.open = true
}

func (b *pathBuilder) ensure() {
	if !b.open {
		b.moveTo(b.pen.x, b.pen.y)
	}
}

func (b *pathBuilder) lineTo(x, y float64) {
	b.ensure()
	b.pen = pt{x, y}
	b.cur = append(b.cur, b.m.apply(x, y))
}

func (b *pathBuilder) quadTo(x1, y1, x, y float64) {
	b.ensure()
	p0 := b.cur[len(b.cur)-1]
	p1, p2 := b.m.apply(x1, y1), b.m.apply(x, y)
	dd := p0.sub(p1.mul(2)).add(p2).len()
	n := int(math.Ceil(math.Sqrt(dd / (4 * tolerance))))
	n = max(1, min(n, 200))
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		b.cur = append(b.cur, pt{u*u*p0.x + 2*u*t*p1.x + t*t*p2.x, u*u*p0.y + 2*u*t*p1.y + t*t*p2.y})
	}
	b.pen = pt{x, y}
}

func (b *pathBuilder) cubicTo(x1, y1, x2, y2, x, y float64) {
	b.ensure()
	p0 := b.cur[len(b.cur)-1]
	p1, p2, p3 := b.m.apply(x1, y1), b.m.apply(x2, y2), b.m.apply(x, y)
	dd := math.Max(p0.sub(p1.mul(2)).add(p2).len(), p1.sub(p2.mul(2)).add(p3).len())
	n := int(math.Ceil(math.Sqrt(dd * 0.75 / tolerance)))
	n = max(1, min(n, 200))
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		a, bb, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		b.cur = append(b.cur, pt{a*p0.x + bb*p1.x + c*p2.x + d*p3.x, a*p0.y + bb*p1.y + c*p2.y + d*p3.y})
	}
	b.pen = pt{x, y}
}

func (b *pathBuilder) close() {
	b.flush(true)
	b.pen = b.start
}

func (b *pathBuilder) flush(closed bool) {
	if b.open && len(b.cur) > 1 {
		b.out = append(b.out, contour{pts: b.cur, closed: closed})
	}
	b.cur = nil
	b.open = false
}

func (b *pathBuilder) done() []contour {
	b.flush(false)
	return b.out
}

// kappa places cubic control points for a quarter of an ellipse.
const kappa = 0.5522847498

func (b *pathBuilder) ellipse(cx, cy, rx, ry float64) {
	kx, ky := rx*kappa, ry*kappa
	b.moveTo(cx+rx, cy)
	b.cubicTo(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry)
	b.cubicTo(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy)
	b.cubicTo(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry)
	b.cubicTo(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy)
	b.close()
}

func (b *pathBuilder) roundRect(x, y, w, h, rx, ry float64) {
	if w < 0 {
		x, w = x+w, -w
	}
	if h < 0 {
		y, h = y+h, -h
	}
	rx, ry = math.Min(math.Max(rx, 0), w/2), math.Min(math.Max(ry, 0), h/2)
	if rx == 0 || ry == 0 {
		b.moveTo(x, y)
		b.lineTo(x+w, y)
		b.lineTo(x+w, y+h)
		b.lineTo(x, y+h)
		b.close()
		return
	}
	kx, ky := rx*kappa, ry*kappa
	b.moveTo(x+rx, y)
	b.lineTo(x+w-rx, y)
	b.cubicTo(x+w-rx+kx, y, x+w, y+ry-ky, x+w, y+ry)
	b.lineTo(x+w, y+h-ry)
	b.cubicTo(x+w, y+h-ry+ky, x+w-rx+kx, y+h, x+w-rx, y+h)
	b.lineTo(x+rx, y+h)
	b.cubicTo(x+rx-kx, y+h, x, y+h-ry+ky, x, y+h-ry)
	b.lineTo(x, y+ry)
	b.cubicTo(x, y+ry-ky, x+rx-kx, y, x+rx, y)
	b.close()
}

// strokeOutline turns contours into filled pieces that cover a stroke of
// width w pixels with round joins and caps.
func strokeOutline(cs []contour, w float64) []contour {
	h := w / 2
	if h <= 0.01 {
		return nil
	}
	var out []contour
	add := func(p []pt) {
		if area(p) < 0 {
			for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
				p[i], p[j] = p[j], p[i]
			}
		}
		out = append(out, contour{pts: p, closed: true})
	}
	circle := func(c pt) {
		n := int(math.Ceil(2 * math.Pi * h / 3))
		n = max(8, min(n, 96))
		p := make([]pt, n)
		for i := range p {
			s, co := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			p[i] = pt{c.x + co*h, c.y + s*h}
		}
		add(p)
	}
	for _, c := range cs {
		pts := dedupe(c.pts)
		if c.closed && len(pts) > 2 && pts[0].sub(pts[len(pts)-1]).len() < 1e-6 {
			pts = pts[:len(pts)-1]
		}
		if len(pts) == 1 {
			circle(pts[0])
			continue
		}
		n := len(pts)
		segs := n - 1
		if c.closed {
			segs = n
		}
		normal := func(i int) pt { // of segment i (pts[i] → pts[i+1])
			a, b := pts[i], pts[(i+1)%n]
			d := b.sub(a)
			l := d.len()
			return pt{-d.y / l * h, d.x / l * h}
		}
		for i := 0; i < segs; i++ {
			a, b := pts[i], pts[(i+1)%n]
			nn := normal(i)
			add([]pt{a.add(nn), b.add(nn), b.sub(nn), a.sub(nn)})
		}
		// joins
		for i := 0; i < n; i++ {
			if !c.closed && (i == 0 || i == n-1) {
				continue
			}
			prev := (i - 1 + n) % n
			if !c.closed {
				prev = i - 1
			}
			n0, n1 := normal(prev), normal(i)
			a0, a1 := math.Atan2(n0.y, n0.x), math.Atan2(n1.y, n1.x)
			turn := a1 - a0
			for turn > math.Pi {
				turn -= 2 * math.Pi
			}
			for turn < -math.Pi {
				turn += 2 * math.Pi
			}
			if math.Abs(turn) < 1e-3 {
				continue
			}
			// The gap opens on the outer side: the normals' side for one
			// turning direction, the opposite side for the other.
			if turn > 0 {
				a0 += math.Pi
			}
			k := int(math.Ceil(math.Abs(turn) / (math.Pi / 16) * math.Max(1, math.Sqrt(h)/3)))
			k = max(1, min(k, 64))
			p := make([]pt, 0, k+2)
			p = append(p, pts[i])
			for j := 0; j <= k; j++ {
				t := a0 + turn*float64(j)/float64(k)
				s, co := math.Sincos(t)
				p = append(p, pt{pts[i].x + co*h, pts[i].y + s*h})
			}
			add(p)
		}
		if !c.closed {
			circle(pts[0])
			circle(pts[n-1])
		}
	}
	return out
}

func dedupe(p []pt) []pt {
	out := make([]pt, 0, len(p))
	for i, q := range p {
		if i == 0 || q.sub(out[len(out)-1]).len() > 1e-6 {
			out = append(out, q)
		}
	}
	return out
}

func area(p []pt) float64 {
	s := 0.0
	for i := range p {
		j := (i + 1) % len(p)
		s += p[i].x*p[j].y - p[j].x*p[i].y
	}
	return s / 2
}

// paint is a fill: a solid colour (premultiplied) or a linear gradient.
type paint struct {
	solid color.RGBA64
	grad  *gradPaint
}

type gradPaint struct {
	// t = gx*x + gy*y + g0 in screen pixels.
	gx, gy, g0 float64
	stops      []gradStop
}

type gradStop struct {
	at float64
	c  color.NRGBA
}

func (g *gradPaint) at(t float64) (r, gg, b, a float64) {
	s := g.stops
	if t <= s[0].at {
		c := s[0].c
		return float64(c.R), float64(c.G), float64(c.B), float64(c.A)
	}
	for i := 1; i < len(s); i++ {
		if t <= s[i].at {
			u := (t - s[i-1].at) / math.Max(s[i].at-s[i-1].at, 1e-9)
			c0, c1 := s[i-1].c, s[i].c
			return float64(c0.R) + (float64(c1.R)-float64(c0.R))*u, float64(c0.G) + (float64(c1.G)-float64(c0.G))*u,
				float64(c0.B) + (float64(c1.B)-float64(c0.B))*u, float64(c0.A) + (float64(c1.A)-float64(c0.A))*u
		}
	}
	c := s[len(s)-1].c
	return float64(c.R), float64(c.G), float64(c.B), float64(c.A)
}

func solidPaint(c color.NRGBA, opacity float64) paint {
	a := float64(c.A) / 255 * clamp01(opacity)
	return paint{solid: color.RGBA64{
		R: uint16(float64(c.R)*257*a + 0.5), G: uint16(float64(c.G)*257*a + 0.5),
		B: uint16(float64(c.B)*257*a + 0.5), A: uint16(65535*a + 0.5)}}
}

func clamp01(v float64) float64 { return math.Min(math.Max(v, 0), 1) }

// mask is an alpha coverage over a rectangle of the canvas.
type mask struct {
	r image.Rectangle
	a []uint8
}

func (m *mask) at(x, y int) uint8 {
	if !(image.Point{x, y}.In(m.r)) {
		return 0
	}
	return m.a[(y-m.r.Min.Y)*m.r.Dx()+(x-m.r.Min.X)]
}

// Canvas is a frame being drawn.
type Canvas struct {
	Img  *image.RGBA
	ras  vector.Rasterizer
	clip *mask
	buf  []uint8
}

// NewCanvas returns a canvas of w×h pixels.
func NewCanvas(w, h int) *Canvas {
	return &Canvas{Img: image.NewRGBA(image.Rect(0, 0, w, h))}
}

// Clear fills the canvas with a colour.
func (cv *Canvas) Clear(c color.NRGBA) {
	p := solidPaint(c, 1)
	r, g, b, a := uint8(p.solid.R>>8), uint8(p.solid.G>>8), uint8(p.solid.B>>8), uint8(p.solid.A>>8)
	pix := cv.Img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, a
	}
}

func bounds(cs []contour) (minx, miny, maxx, maxy float64) {
	minx, miny, maxx, maxy = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range cs {
		for _, p := range c.pts {
			minx, maxx = math.Min(minx, p.x), math.Max(maxx, p.x)
			miny, maxy = math.Min(miny, p.y), math.Max(maxy, p.y)
		}
	}
	return
}

// area of the canvas a set of contours touches, grown by pad pixels.
func (cv *Canvas) box(cs []contour, pad float64) image.Rectangle {
	minx, miny, maxx, maxy := bounds(cs)
	if math.IsInf(minx, 0) || math.IsNaN(minx+miny+maxx+maxy) {
		return image.Rectangle{}
	}
	r := image.Rect(int(math.Floor(minx-pad)), int(math.Floor(miny-pad)), int(math.Ceil(maxx+pad))+1, int(math.Ceil(maxy+pad))+1)
	r = r.Intersect(cv.Img.Bounds())
	if cv.clip != nil {
		r = r.Intersect(cv.clip.r)
	}
	return r
}

func (cv *Canvas) addPath(cs []contour, r image.Rectangle) {
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, c := range cs {
		if len(c.pts) < 2 {
			continue
		}
		cv.ras.MoveTo(float32(c.pts[0].x-ox), float32(c.pts[0].y-oy))
		for _, p := range c.pts[1:] {
			cv.ras.LineTo(float32(p.x-ox), float32(p.y-oy))
		}
		cv.ras.ClosePath()
	}
}

// coverage rasterizes contours into a mask over r; a kept mask gets its
// own memory, others reuse the canvas's buffer.
func (cv *Canvas) coverage(cs []contour, r image.Rectangle, keep bool) *mask {
	cv.ras.Reset(r.Dx(), r.Dy())
	cv.addPath(cs, r)
	n := r.Dx() * r.Dy()
	var buf []uint8
	if keep {
		buf = make([]uint8, n)
	} else {
		if cap(cv.buf) < n {
			cv.buf = make([]uint8, n)
		}
		buf = cv.buf[:n]
	}
	a := &image.Alpha{Pix: buf, Stride: r.Dx(), Rect: image.Rect(0, 0, r.Dx(), r.Dy())}
	cv.ras.DrawOp = xdraw.Src
	cv.ras.Draw(a, a.Bounds(), image.Opaque, image.Point{})
	return &mask{r: r, a: a.Pix}
}

// fill paints the inside of contours (non-zero rule).
func (cv *Canvas) fill(cs []contour, p paint, blur float64) {
	pad := 0.0
	if blur > 0.3 {
		pad = blur * 2
	}
	r := cv.box(cs, pad)
	if r.Empty() {
		return
	}
	if p.grad == nil && p.solid.A == 0 {
		return
	}
	m := cv.coverage(cs, r, false)
	if pad > 0 {
		boxBlur(m, blur)
	}
	if cv.clip != nil {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := m.a[(y-r.Min.Y)*r.Dx():]
			for x := r.Min.X; x < r.Max.X; x++ {
				row[x-r.Min.X] = uint8(uint32(row[x-r.Min.X]) * uint32(cv.clip.at(x, y)) / 255)
			}
		}
	}
	cv.composite(m, p)
}

func (cv *Canvas) composite(m *mask, p paint) {
	r := m.r
	pix := cv.Img.Pix
	stride := cv.Img.Stride
	w := r.Dx()
	// Colours as premultiplied 8-bit values: a solid one, or a table of 256
	// steps along a gradient.
	var lut [][4]uint32
	if p.grad != nil {
		lut = make([][4]uint32, 256)
		f := float64(p.solid.A) / 65535
		for i := range lut {
			cr, cg, cb, ca := p.grad.at(float64(i) / 255)
			al := ca / 255 * f
			lut[i] = [4]uint32{uint32(cr*al + 0.5), uint32(cg*al + 0.5), uint32(cb*al + 0.5), uint32(255*al + 0.5)}
		}
	}
	sc := [4]uint32{uint32(p.solid.R >> 8), uint32(p.solid.G >> 8), uint32(p.solid.B >> 8), uint32(p.solid.A >> 8)}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := m.a[(y-r.Min.Y)*w : (y-r.Min.Y+1)*w]
		i := (y-cv.Img.Rect.Min.Y)*stride + (r.Min.X-cv.Img.Rect.Min.X)*4
		fy := float64(y) + 0.5
		for x := r.Min.X; x < r.Max.X; x, i = x+1, i+4 {
			ma := uint32(row[x-r.Min.X])
			if ma == 0 {
				continue
			}
			c := sc
			if lut != nil {
				t := p.grad.gx*(float64(x)+0.5) + p.grad.gy*fy + p.grad.g0
				k := int(t*255 + 0.5)
				c = lut[min(max(k, 0), 255)]
			}
			if ma == 255 && c[3] == 255 {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = uint8(c[0]), uint8(c[1]), uint8(c[2]), 255
				continue
			}
			// out = src*ma + dst*(1 - srcA*ma), in 0..255 with rounding
			sa := c[3] * ma
			inv := 255*255 - sa
			pix[i] = uint8((c[0]*ma*255 + uint32(pix[i])*inv + 32512) / 65025)
			pix[i+1] = uint8((c[1]*ma*255 + uint32(pix[i+1])*inv + 32512) / 65025)
			pix[i+2] = uint8((c[2]*ma*255 + uint32(pix[i+2])*inv + 32512) / 65025)
			pix[i+3] = uint8((sa*255 + uint32(pix[i+3])*inv + 32512) / 65025)
		}
	}
}

// boxBlur softens a mask with three box passes (close to a Gaussian of
// about radius r).
func boxBlur(m *mask, radius float64) {
	w, h := m.r.Dx(), m.r.Dy()
	k := int(math.Round(radius / 1.7))
	if k < 1 || w == 0 || h == 0 {
		return
	}
	tmp := make([]uint8, len(m.a))
	pass := func(src, dst []uint8, n, count, step, lineStep int) {
		for line := 0; line < count; line++ {
			base := line * lineStep
			sum := 0
			for i := -k; i <= k; i++ {
				j := min(max(i, 0), n-1)
				sum += int(src[base+j*step])
			}
			div := 2*k + 1
			for i := 0; i < n; i++ {
				dst[base+i*step] = uint8(sum / div)
				out := min(max(i-k, 0), n-1)
				in := min(max(i+k+1, 0), n-1)
				sum += int(src[base+in*step]) - int(src[base+out*step])
			}
		}
	}
	for range 3 {
		pass(m.a, tmp, w, h, 1, w)
		pass(tmp, m.a, h, w, w, 1)
	}
}

// pushClip limits drawing to a mask (intersected with the current clip)
// and returns the clip to restore.
func (cv *Canvas) pushClip(cs []contour) *mask {
	old := cv.clip
	r := cv.box(cs, 0)
	var m *mask
	if r.Empty() {
		m = &mask{}
	} else {
		cv.clip = nil
		m = cv.coverage(cs, r, true)
		cv.clip = old
		if old != nil {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					i := (y-r.Min.Y)*r.Dx() + x - r.Min.X
					m.a[i] = uint8(uint32(m.a[i]) * uint32(old.at(x, y)) / 255)
				}
			}
		}
	}
	cv.clip = m
	return old
}

func (cv *Canvas) popClip(old *mask) { cv.clip = old }

// drawImage draws a picture through a transform from its pixels to the
// canvas, with bilinear filtering.
func (cv *Canvas) drawImage(src image.Image, m mat, opacity float64) {
	if opacity <= 0 {
		return
	}
	var opts *xdraw.Options
	if opacity < 1 {
		opts = &xdraw.Options{SrcMask: image.NewUniform(color.Alpha{A: uint8(opacity*255 + 0.5)})}
	}
	xdraw.ApproxBiLinear.Transform(cv.Img, f64.Aff3{m.a, m.c, m.e, m.b, m.d, m.f}, src, src.Bounds(), xdraw.Over, opts)
}
