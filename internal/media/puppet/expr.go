package puppet

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Num is a number of a drawing: a constant or a small formula over the
// drawing's channels, derived values and the timeline's signals. Formulas
// are compiled once, so evaluating one per frame is a few function calls.
type Num struct {
	c float64
	f func(v []float64) float64
}

// Const returns a constant number.
func Const(c float64) Num { return Num{c: c} }

// At evaluates the number with the values of one frame.
func (n Num) At(v []float64) float64 {
	if n.f == nil {
		return n.c
	}
	return n.f(v)
}

// IsConst reports whether the number never changes.
func (n Num) IsConst() bool { return n.f == nil }

// scope resolves a name used in a formula to its slot in the value vector.
type scope func(name string) (int, error)

// parseNum reads a number from a decoded YAML/JSON value: a number, or a
// string holding a number or a formula.
func parseNum(v any, sc scope) (Num, error) {
	switch x := v.(type) {
	case float64:
		return Const(x), nil
	case int:
		return Const(float64(x)), nil
	case bool:
		if x {
			return Const(1), nil
		}
		return Const(0), nil
	case string:
		return parseExpr(x, sc)
	case nil:
		return Num{}, fmt.Errorf("a number is missing")
	}
	return Num{}, fmt.Errorf("%v is not a number or a formula", v)
}

// parseExpr compiles a formula. Grammar: + - * / with the usual precedence,
// unary minus, parentheses, numbers, names (letters, digits, _ and .) and
// the functions sin cos abs min max clamp mod sqrt floor lerp step.
func parseExpr(src string, sc scope) (Num, error) {
	p := &exprParser{src: src, sc: sc}
	p.next()
	n, err := p.sum()
	if err != nil {
		return Num{}, fmt.Errorf("formula %q: %w", src, err)
	}
	if p.tok != "" {
		return Num{}, fmt.Errorf("formula %q: unexpected %q", src, p.tok)
	}
	return n, nil
}

type exprParser struct {
	src  string
	pos  int
	tok  string // "" at the end
	kind byte   // 'n' number, 'i' name, 'o' operator
	sc   scope
}

func (p *exprParser) next() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n') {
		p.pos++
	}
	if p.pos >= len(p.src) {
		p.tok, p.kind = "", 0
		return
	}
	start := p.pos
	ch := p.src[p.pos]
	switch {
	case ch >= '0' && ch <= '9' || ch == '.':
		for p.pos < len(p.src) && (p.src[p.pos] >= '0' && p.src[p.pos] <= '9' || p.src[p.pos] == '.' ||
			p.src[p.pos] == 'e' && p.pos+1 < len(p.src) && (p.src[p.pos+1] == '-' || p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9') ||
			(p.src[p.pos] == '-' && p.pos > start && p.src[p.pos-1] == 'e')) {
			p.pos++
		}
		p.kind = 'n'
	case ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z':
		for p.pos < len(p.src) && isNameByte(p.src[p.pos]) {
			p.pos++
		}
		p.kind = 'i'
	default:
		p.pos++
		p.kind = 'o'
	}
	p.tok = p.src[start:p.pos]
}

func isNameByte(c byte) bool {
	return c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (p *exprParser) sum() (Num, error) {
	a, err := p.product()
	if err != nil {
		return a, err
	}
	for p.tok == "+" || p.tok == "-" {
		op := p.tok
		p.next()
		b, err := p.product()
		if err != nil {
			return a, err
		}
		if op == "+" {
			a = bin(a, b, func(x, y float64) float64 { return x + y })
		} else {
			a = bin(a, b, func(x, y float64) float64 { return x - y })
		}
	}
	return a, nil
}

func (p *exprParser) product() (Num, error) {
	a, err := p.unary()
	if err != nil {
		return a, err
	}
	for p.tok == "*" || p.tok == "/" {
		op := p.tok
		p.next()
		b, err := p.unary()
		if err != nil {
			return a, err
		}
		if op == "*" {
			a = bin(a, b, func(x, y float64) float64 { return x * y })
		} else {
			a = bin(a, b, func(x, y float64) float64 {
				if y == 0 {
					return 0
				}
				return x / y
			})
		}
	}
	return a, nil
}

func (p *exprParser) unary() (Num, error) {
	if p.tok == "-" {
		p.next()
		a, err := p.unary()
		if err != nil {
			return a, err
		}
		return un(a, func(x float64) float64 { return -x }), nil
	}
	if p.tok == "+" {
		p.next()
		return p.unary()
	}
	return p.primary()
}

var funcs = map[string]struct {
	args int
	f    func(a []float64) float64
}{
	"sin":   {1, func(a []float64) float64 { return math.Sin(a[0]) }},
	"cos":   {1, func(a []float64) float64 { return math.Cos(a[0]) }},
	"abs":   {1, func(a []float64) float64 { return math.Abs(a[0]) }},
	"sqrt":  {1, func(a []float64) float64 { return math.Sqrt(math.Max(a[0], 0)) }},
	"floor": {1, func(a []float64) float64 { return math.Floor(a[0]) }},
	"min":   {2, func(a []float64) float64 { return math.Min(a[0], a[1]) }},
	"max":   {2, func(a []float64) float64 { return math.Max(a[0], a[1]) }},
	"step":  {2, func(a []float64) float64 { return b2f(a[1] >= a[0]) }},
	"mod": {2, func(a []float64) float64 {
		if a[1] == 0 {
			return 0
		}
		m := math.Mod(a[0], a[1])
		if m < 0 {
			m += math.Abs(a[1])
		}
		return m
	}},
	"clamp": {3, func(a []float64) float64 { return math.Min(math.Max(a[0], a[1]), a[2]) }},
	"lerp":  {3, func(a []float64) float64 { return a[0] + (a[1]-a[0])*a[2] }},
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (p *exprParser) primary() (Num, error) {
	switch p.kind {
	case 'n':
		v, err := strconv.ParseFloat(p.tok, 64)
		if err != nil {
			return Num{}, fmt.Errorf("%q is not a number", p.tok)
		}
		p.next()
		return Const(v), nil
	case 'i':
		name := p.tok
		p.next()
		if p.tok == "(" {
			fn, ok := funcs[name]
			if !ok {
				return Num{}, fmt.Errorf("unknown function %s (there are sin, cos, abs, sqrt, floor, min, max, step, mod, clamp, lerp)", name)
			}
			p.next()
			var args []Num
			for p.tok != ")" {
				a, err := p.sum()
				if err != nil {
					return Num{}, err
				}
				args = append(args, a)
				if p.tok == "," {
					p.next()
				} else if p.tok != ")" {
					return Num{}, fmt.Errorf("expected , or ) in %s(…)", name)
				}
			}
			p.next()
			if len(args) != fn.args {
				return Num{}, fmt.Errorf("%s takes %d values, got %d", name, fn.args, len(args))
			}
			return call(args, fn.f), nil
		}
		switch name {
		case "pi":
			return Const(math.Pi), nil
		}
		if p.sc == nil {
			return Num{}, fmt.Errorf("%s: names are not allowed here", name)
		}
		slot, err := p.sc(name)
		if err != nil {
			return Num{}, err
		}
		return Num{f: func(v []float64) float64 { return v[slot] }}, nil
	}
	if p.tok == "(" {
		p.next()
		a, err := p.sum()
		if err != nil {
			return a, err
		}
		if p.tok != ")" {
			return a, fmt.Errorf("a ) is missing")
		}
		p.next()
		return a, nil
	}
	if p.tok == "" {
		return Num{}, fmt.Errorf("it ends too early")
	}
	return Num{}, fmt.Errorf("unexpected %q", p.tok)
}

func bin(a, b Num, op func(x, y float64) float64) Num {
	if a.f == nil && b.f == nil {
		return Const(op(a.c, b.c))
	}
	return Num{f: func(v []float64) float64 { return op(a.At(v), b.At(v)) }}
}

func un(a Num, op func(x float64) float64) Num {
	if a.f == nil {
		return Const(op(a.c))
	}
	return Num{f: func(v []float64) float64 { return op(a.At(v)) }}
}

func call(args []Num, f func(a []float64) float64) Num {
	allConst := true
	for _, a := range args {
		allConst = allConst && a.f == nil
	}
	if allConst {
		vals := make([]float64, len(args))
		for i, a := range args {
			vals[i] = a.c
		}
		return Const(f(vals))
	}
	return Num{f: func(v []float64) float64 {
		var buf [3]float64
		vals := buf[:len(args)]
		for i, a := range args {
			vals[i] = a.At(v)
		}
		return f(vals)
	}}
}

// closest names the known name nearest to a misspelt one, for messages.
func closest(name string, known []string) string {
	best, bestD := "", 4
	for _, k := range known {
		if d := editDistance(strings.ToLower(name), strings.ToLower(k)); d < bestD {
			best, bestD = k, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
