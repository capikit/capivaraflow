package puppet

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

const sample = `
size: [200, 300]
palette: { ink: "#000000", red: "#FF0000" }
lineWidth: 4
channels: { arm: 0, smile: 0.5, look.x: 0, look.y: 0, turn: 0 }
derived:
  twice: arm * 2
parts:
  - id: body
    pivot: [0, -100]
    shapes: [{ rect: [-20, -50, 40, 100], fill: red }]
  - id: arm
    parent: body
    pivot: [20, -40]
    angle: arm
    shapes: [{ line: [[0, 0], [0, 50]], width: 10, color: ink }]
  - id: mouth
    parent: body
    variants:
      X: [{ path: "M -10 {-2 * smile} Q 0 {10 * smile} 10 {-2 * smile}", stroke: ink }]
      D: [{ ellipse: [0, 0, 8, 6], fill: ink }]
poses:
  wave: { arm: 90 + 10 * sin(time), mouth: D }
  rest: {}
expressions:
  glad: { smile: 1 }
visemes: { part: mouth }
`

func mustParse(t *testing.T, src string) *Drawing {
	t.Helper()
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParseDrawing(t *testing.T) {
	d := mustParse(t, sample)
	in := d.Info()
	if strings.Join(in.Poses, ",") != "wave,rest" || strings.Join(in.Expressions, ",") != "glad" || in.Visemes != "mouth" {
		t.Fatalf("info = %+v", in)
	}
	if in.Channels["smile"] != 0.5 || len(in.Variants["mouth"]) != 2 || in.Size != [2]float64{200, 300} {
		t.Fatalf("info = %+v", in)
	}
	// JSON is accepted too.
	if _, err := Parse([]byte(`{"parts":[{"id":"a","shapes":[{"circle":[0,0,5],"fill":"#fff"}]}]}`)); err != nil {
		t.Fatal(err)
	}
}

func TestDrawingErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`parts: [{id: a, parent: b}]`, `parent "b" is not a part`},
		{`parts: [{id: a, parent: b}, {id: b, parent: a}]`, "loop"},
		{`channels: {arm: 0}
parts: [{id: a, angle: amr}]`, `unknown name "amr" (did you mean "arm"?)`},
		{`parts: [{id: a, shapes: [{circle: [0, 0]}]}]`, "circle must be [cx, cy, r]"},
		{`parts: [{id: a, shapes: [{circle: [0, 0, 1], fill: blue}]}]`, `colour "blue"`},
		{`parts: [{id: a, shapes: [{circle: [0, 0, 1], rect: [0, 0, 1, 1]}]}]`, "has both circle and rect"},
		{`parts: [{id: a, shpes: []}]`, `unknown field "shpes" (did you mean "shapes"?)`},
		{`parts: [{id: a, variants: {open: []}}]
visemes: {part: a}`, "at least X"},
		{`parts: [{id: a, variants: {X: []}}]
poses: {p: {a: Y}}`, `part a has no variant "Y"`},
		{`channels: {arm: 0}
parts: [{id: a}]
poses: {p: {arm: arm * 2}}`, "only numbers and the signals"},
		{`channels: {time: 1}
parts: [{id: a}]`, "is a signal"},
		{`parts: [{id: a, offset: [mod(time, 2), 0]}]`, "quote a formula"},
		{`parts: [{id: a, shapes: [{path: "M 0 0 L 1"}]}]`, "needs 2 numbers"},
		{`parts: []`, "no parts"},
	} {
		_, err := Parse([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s\n  error %v, want %q", c.src, err, c.want)
		}
	}
}

func TestFormulas(t *testing.T) {
	sc := func(name string) (int, error) {
		switch name {
		case "a":
			return 0, nil
		case "b.c":
			return 1, nil
		}
		return 0, errUnknown(name)
	}
	v := []float64{2, 3}
	for src, want := range map[string]float64{
		"1 + 2 * 3": 7, "(1 + 2) * 3": 9, "-a * b.c": -6, "a / 0": 0, "clamp(a * 10, 0, 5)": 5,
		"mod(-1, 4)": 3, "step(2.5, b.c)": 1, "lerp(0, 10, 0.25)": 2.5, "abs(sin(pi / 2) - 2)": 1, "1e2": 100,
	} {
		n, err := parseExpr(src, sc)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := n.At(v); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
	if n, _ := parseExpr("2 * (3 + 4)", nil); !n.IsConst() {
		t.Error("a constant formula was not folded")
	}
	for _, bad := range []string{"1 +", "foo(1)", "min(1)", "(1", "x"} {
		if _, err := parseExpr(bad, sc); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

type errUnknown string

func (e errUnknown) Error() string { return "unknown " + string(e) }

func TestTransformChain(t *testing.T) {
	d := mustParse(t, sample)
	st := d.NewState()
	d.Set(st, "arm", 90)
	mats, _ := d.transforms(translate(100, 200).mul(scaleM(2, 2)), st.V, 1)
	arm := mats[d.partIdx["arm"]]
	// The arm's origin sits at body (0,-100) + (20,-40), times 2, plus (100, 200).
	if p := arm.apply(0, 0); math.Abs(p.x-140) > 1e-9 || math.Abs(p.y-(-80)) > 1e-9 {
		t.Fatalf("arm origin at %+v", p)
	}
	// Turned 90° clockwise on screen, the hand (0, 50) points left.
	if p := arm.apply(0, 50); math.Abs(p.x-40) > 1e-9 || math.Abs(p.y-(-80)) > 1e-9 {
		t.Fatalf("hand at %+v", p)
	}
	inv := arm.invert().mul(arm)
	if math.Abs(inv.a-1) > 1e-9 || math.Abs(inv.e) > 1e-9 {
		t.Fatalf("invert: %+v", inv)
	}
}

func near(c color.RGBA, r, g, b uint8) bool {
	d := func(x, y uint8) bool { return x-y < 4 || y-x < 4 }
	return d(c.R, r) && d(c.G, g) && d(c.B, b)
}

func TestRenderPixels(t *testing.T) {
	d := mustParse(t, `
parts:
  - id: a
    shapes:
      - { rect: [10, 10, 40, 20], fill: "#FF0000", stroke: "#0000FF", width: 5 }
      - { line: [[70, 20], [90, 20]], width: 10, color: "#00FF00" }
      - group: [{ rect: [0, 40, 100, 40], fill: "#000000" }]
        clip: [{ circle: [50, 60, 10] }]
      - { circle: [80, 60, 8], fill: { from: [0, 52], to: [0, 68], colors: ["#FFFFFF", "#000000"] } }
`)
	cv := NewCanvas(100, 100)
	cv.Clear(color.NRGBA{255, 255, 255, 255})
	d.Draw(cv, identity, d.NewState(), 1)
	at := func(x, y int) color.RGBA { return cv.Img.RGBAAt(x, y) }
	checks := []struct {
		x, y    int
		r, g, b uint8
		what    string
	}{
		{30, 20, 255, 0, 0, "inside the rectangle"},
		{30, 10, 0, 0, 255, "on its stroke"},
		{30, 5, 255, 255, 255, "outside"},
		{80, 20, 0, 255, 0, "on the line"},
		{93, 20, 0, 255, 0, "inside the round cap"},
		{97, 20, 255, 255, 255, "past the cap"},
		{50, 60, 0, 0, 0, "inside the clip"},
		{30, 60, 255, 255, 255, "outside the clip"},
	}
	for _, c := range checks {
		if got := at(c.x, c.y); !near(got, c.r, c.g, c.b) {
			t.Errorf("%s (%d,%d) = %v", c.what, c.x, c.y, got)
		}
	}
	// Antialiased edge: a pixel half covered is a blend.
	if e := at(7, 20); e.B != 255 || e.G == 255 || e.G == 0 {
		t.Errorf("stroke edge (7,20) = %v, want a blend of blue and white", e)
	}
	// The gradient goes from light at the top to dark at the bottom.
	if top, bottom := at(80, 54), at(80, 66); top.R <= bottom.R {
		t.Errorf("gradient top %v, bottom %v", top, bottom)
	}
}

func TestTextShape(t *testing.T) {
	d := mustParse(t, `parts: [{id: t, shapes: [{text: "HI", at: [10, 60], size: 50, fill: "#000000"}]}]`)
	cv := NewCanvas(120, 80)
	cv.Clear(color.NRGBA{255, 255, 255, 255})
	d.Draw(cv, identity, d.NewState(), 1)
	dark := 0
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			if cv.Img.RGBAAt(x, y).R < 100 {
				dark++
				if y > 62 || x < 9 {
					t.Fatalf("ink outside the text box at (%d,%d)", x, y)
				}
			}
		}
	}
	if dark < 300 || textWidth("HI", 50) < 40 {
		t.Fatalf("text drew %d dark pixels, width %v", dark, textWidth("HI", 50))
	}
}

type noFiles struct{}

func (noFiles) Drawing(string) (*Drawing, error)     { return nil, errUnknown("file") }
func (noFiles) Picture(string) (image.Image, error) { return nil, errUnknown("file") }

func testMovie(t *testing.T, scenes any) (*Movie, error) {
	t.Helper()
	d := mustParse(t, sample)
	words := []Word{{Text: "one", Start: 0.5, End: 0.9}, {Text: "two", Start: 1.2, End: 1.6}, {Text: "three", Start: 2, End: 2.5}}
	return NewMovie(Options{Width: 200, Height: 300, FPS: 10, Duration: 4, Words: words, Cast: map[string]*Drawing{"bob": d}}, scenes, nil, noFiles{})
}

func TestTimeline(t *testing.T) {
	m, err := testMovie(t, []any{
		map[string]any{"background": "#336699", "actors": []any{map[string]any{"name": "bob", "pose": "rest"}},
			"beats": []any{
				map[string]any{"at": map[string]any{"word": 1}, "pose": "wave"},
				map[string]any{"at": 3.0, "expression": "glad"},
			}},
		map[string]any{"at": map[string]any{"word": 2, "offset": 1.5}, "background": []any{map[string]any{"color": "#000000"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Scenes) != 2 || m.Scenes[1].Start != 3.5 || m.Scenes[0].End != 3.5 {
		t.Fatalf("scenes: %+v %+v", m.Scenes[0], m.Scenes[1])
	}
	s := m.Scenes[0]
	a := s.Actors[0]
	arm := func(tt float64) float64 {
		return a.D.Get(m.ActorState(s, a, tt, int(tt*10)), "arm")
	}
	// Before the beat (word 1 starts at 1.2 s) the arm rests.
	if v := arm(1.1); v != 0 {
		t.Fatalf("arm before the beat = %v", v)
	}
	// At the beat it starts from the rest value, overshoots, then settles
	// at the pose's value (90 + 10 sin t).
	if v := arm(1.2); math.Abs(v) > 1e-6 {
		t.Fatalf("arm at the beat = %v", v)
	}
	mid := arm(1.2 + 0.14)
	if mid <= 0 || mid >= 120 {
		t.Fatalf("arm halfway = %v", mid)
	}
	if v, want := arm(2), 90+10*math.Sin(2); math.Abs(v-want) > 1e-6 {
		t.Fatalf("arm after the blend = %v, want %v", v, want)
	}
	over := 0.0
	for tt := 1.2; tt < 1.5; tt += 0.01 {
		over = math.Max(over, arm(tt)-(90+10*math.Sin(tt)))
	}
	if over <= 0 {
		t.Error("the pose change does not overshoot")
	}
	// The pose's variant switches halfway through the blend.
	st := m.ActorState(s, a, 1.6, 16)
	if st.Picks[a.D.partIdx["mouth"]] != "X" { // not speaking at 1.6: mouth at rest
		t.Errorf("mouth = %q", st.Picks[a.D.partIdx["mouth"]])
	}
	// The expression eases in and out over 0.25 s.
	smile := func(tt float64) float64 { return a.D.Get(m.ActorState(s, a, tt, int(tt*10)), "smile") }
	if v := smile(3); math.Abs(v-0.5) > 1e-9 {
		t.Errorf("smile at the beat = %v", v)
	}
	if v := smile(3.125); math.Abs(v-0.75) > 1e-9 {
		t.Errorf("smile halfway = %v, want 0.75", v)
	}
	if v := smile(3.3); v != 1 {
		t.Errorf("smile after = %v", v)
	}
	// Frames draw without panicking, in both scenes.
	cv := NewCanvas(200, 300)
	m.Frame(cv, 15)
	if c := cv.Img.RGBAAt(5, 5); !near(c, 0x33, 0x66, 0x99) {
		t.Errorf("background = %v", c)
	}
	m.Frame(cv, 38)
}

func TestTimelineErrors(t *testing.T) {
	for _, c := range []struct {
		scenes any
		want   string
	}{
		{[]any{}, "scenes is empty"},
		{[]any{map[string]any{"actors": []any{map[string]any{"name": "eve"}}}}, `"eve" is not in the cast (the cast has bob)`},
		{[]any{map[string]any{"actors": []any{map[string]any{"name": "bob"}},
			"beats": []any{map[string]any{"at": 1.0, "pose": "dance"}}}}, `no pose "dance" (it has wave, rest)`},
		{[]any{map[string]any{"actors": []any{map[string]any{"name": "bob"}},
			"beats": []any{map[string]any{"at": map[string]any{"word": 7}}}}}, "word 7 does not exist: there are 3 words"},
		{[]any{map[string]any{}, map[string]any{"background": "#000000"}}, "at is missing"},
		{[]any{map[string]any{"background": []any{map[string]any{"color": "#000000", "image": "x.png"}}}}, "exactly one of"},
		{[]any{map[string]any{"background": []any{map[string]any{"color": "#000000", "depth": 2.0}}}}, "depth is from 0"},
		{[]any{map[string]any{"actors": []any{map[string]any{"name": "bob"}},
			"beats": []any{map[string]any{"at": 1.0, "set": map[string]any{"leg": 1.0}}}}}, `no channel "leg"`},
		{[]any{map[string]any{"shots": []any{map[string]any{"zoom": 0.0}}}}, "zoom must be"},
		{[]any{map[string]any{"props": []any{map[string]any{"at": 1.0, "shapes": []any{}, "to": []any{1.0, 2.0}}}}}, "needs until"},
		{[]any{map[string]any{"bogus": 1.0}}, `unknown field "bogus"`},
	} {
		_, err := testMovie(t, c.scenes)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v\n  error %v, want %q", c.scenes, err, c.want)
		}
	}
}
