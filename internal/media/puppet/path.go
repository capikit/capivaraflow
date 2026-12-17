package puppet

import (
	"fmt"
	"math"
	"strings"
)

// pathTpl is SVG path data whose numbers may be formulas written in braces:
// "M -46 {-4*smile} Q 0 {20*smile} 46 {-4*smile}".
type pathTpl struct {
	cmds []pathCmd
}

type pathCmd struct {
	c    byte
	args []Num
}

var pathArgs = map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}

func parsePath(d string, sc scope) (*pathTpl, error) {
	var toks []any // byte for commands, Num for numbers
	i := 0
	for i < len(d) {
		ch := d[i]
		switch {
		case ch == ' ' || ch == ',' || ch == '\n' || ch == '\t' || ch == '\r':
			i++
		case ch == '{':
			j := strings.IndexByte(d[i:], '}')
			if j < 0 {
				return nil, fmt.Errorf("a } is missing after %q", d[i:])
			}
			n, err := parseExpr(d[i+1:i+j], sc)
			if err != nil {
				return nil, err
			}
			toks = append(toks, n)
			i += j + 1
		case ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z':
			if _, ok := pathArgs[upper(ch)]; !ok {
				return nil, fmt.Errorf("unknown path command %q", string(ch))
			}
			toks = append(toks, ch)
			i++
		default:
			j := i
			if d[j] == '-' || d[j] == '+' {
				j++
			}
			dot := false
			for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' && !dot) {
				if d[j] == '.' {
					dot = true
				}
				j++
			}
			if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
				j++
				if j < len(d) && (d[j] == '-' || d[j] == '+') {
					j++
				}
				for j < len(d) && d[j] >= '0' && d[j] <= '9' {
					j++
				}
			}
			if j == i || (j == i+1 && (d[i] == '-' || d[i] == '+')) {
				return nil, fmt.Errorf("unexpected %q in path data", string(ch))
			}
			n, err := parseExpr(d[i:j], nil)
			if err != nil {
				return nil, err
			}
			toks = append(toks, n)
			i = j
		}
	}
	t := &pathTpl{}
	var cur byte
	for k := 0; k < len(toks); {
		if c, ok := toks[k].(byte); ok {
			cur = c
			k++
			if upper(c) == 'Z' {
				t.cmds = append(t.cmds, pathCmd{c: c})
				continue
			}
		} else if cur == 0 {
			return nil, fmt.Errorf("path data must start with a command such as M")
		} else if upper(cur) == 'Z' {
			return nil, fmt.Errorf("numbers after Z in path data")
		}
		n := pathArgs[upper(cur)]
		if k+n > len(toks) {
			return nil, fmt.Errorf("command %q needs %d numbers", string(cur), n)
		}
		args := make([]Num, n)
		for j := 0; j < n; j++ {
			v, ok := toks[k+j].(Num)
			if !ok {
				return nil, fmt.Errorf("command %q needs %d numbers", string(cur), n)
			}
			args[j] = v
		}
		k += n
		t.cmds = append(t.cmds, pathCmd{c: cur, args: args})
		// Further pairs after a moveto are linetos.
		if cur == 'M' {
			cur = 'L'
		} else if cur == 'm' {
			cur = 'l'
		}
	}
	if len(t.cmds) == 0 {
		return nil, fmt.Errorf("empty path data")
	}
	return t, nil
}

func upper(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - 32
	}
	return c
}

// build adds the path to a builder with the frame's values.
func (t *pathTpl) build(b *pathBuilder, v []float64) {
	var cx, cy, sx, sy, lcx, lcy float64 // current, subpath start, last control
	var last byte
	var a [7]float64
	for _, cmd := range t.cmds {
		for i, n := range cmd.args {
			a[i] = n.At(v)
		}
		rel := cmd.c >= 'a'
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = cx, cy
		}
		u := upper(cmd.c)
		switch u {
		case 'M':
			cx, cy = a[0]+ox, a[1]+oy
			sx, sy = cx, cy
			b.moveTo(cx, cy)
		case 'L':
			cx, cy = a[0]+ox, a[1]+oy
			b.lineTo(cx, cy)
		case 'H':
			cx = a[0] + ox
			b.lineTo(cx, cy)
		case 'V':
			cy = a[0] + oy
			b.lineTo(cx, cy)
		case 'C':
			b.cubicTo(a[0]+ox, a[1]+oy, a[2]+ox, a[3]+oy, a[4]+ox, a[5]+oy)
			lcx, lcy = a[2]+ox, a[3]+oy
			cx, cy = a[4]+ox, a[5]+oy
		case 'S':
			x1, y1 := cx, cy
			if last == 'C' || last == 'S' {
				x1, y1 = 2*cx-lcx, 2*cy-lcy
			}
			b.cubicTo(x1, y1, a[0]+ox, a[1]+oy, a[2]+ox, a[3]+oy)
			lcx, lcy = a[0]+ox, a[1]+oy
			cx, cy = a[2]+ox, a[3]+oy
		case 'Q':
			b.quadTo(a[0]+ox, a[1]+oy, a[2]+ox, a[3]+oy)
			lcx, lcy = a[0]+ox, a[1]+oy
			cx, cy = a[2]+ox, a[3]+oy
		case 'T':
			x1, y1 := cx, cy
			if last == 'Q' || last == 'T' {
				x1, y1 = 2*cx-lcx, 2*cy-lcy
			}
			b.quadTo(x1, y1, a[0]+ox, a[1]+oy)
			lcx, lcy = x1, y1
			cx, cy = a[0]+ox, a[1]+oy
		case 'A':
			x, y := a[5]+ox, a[6]+oy
			arcTo(b, cx, cy, a[0], a[1], a[2], a[3] != 0, a[4] != 0, x, y)
			cx, cy = x, y
		case 'Z':
			b.close()
			cx, cy = sx, sy
		}
		last = u
	}
}

// arcTo adds an SVG elliptical arc as cubic curves (endpoint form to
// centre form, as the SVG specification describes).
func arcTo(b *pathBuilder, x1, y1, rx, ry, phiDeg float64, large, sweep bool, x2, y2 float64) {
	if rx == 0 || ry == 0 || (x1 == x2 && y1 == y2) {
		b.lineTo(x2, y2)
		return
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	sinP, cosP := math.Sincos(phiDeg * math.Pi / 180)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p, y1p := cosP*dx+sinP*dy, -sinP*dx+cosP*dy
	if l := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); l > 1 {
		s := math.Sqrt(l)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	co := math.Sqrt(math.Max(num/den, 0))
	if large == sweep {
		co = -co
	}
	cxp, cyp := co*rx*y1p/ry, -co*ry*x1p/rx
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	t1 := ang(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dt := ang((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 2)))
	step := dt / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	pt := func(t float64) (float64, float64, float64, float64) {
		s, c := math.Sincos(t)
		x := cx + rx*c*cosP - ry*s*sinP
		y := cy + rx*c*sinP + ry*s*cosP
		ddx := -rx*s*cosP - ry*c*sinP
		ddy := -rx*s*sinP + ry*c*cosP
		return x, y, ddx, ddy
	}
	for i := 0; i < n; i++ {
		a, bb := t1+step*float64(i), t1+step*float64(i+1)
		xa, ya, dxa, dya := pt(a)
		xb, yb, dxb, dyb := pt(bb)
		b.cubicTo(xa+k*dxa, ya+k*dya, xb-k*dxb, yb-k*dyb, xb, yb)
	}
}
