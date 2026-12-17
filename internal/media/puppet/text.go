package puppet

import (
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"capivaraflow/internal/media/compose"
)

// Texts in drawings use the typeface the captions use (compose.Font). Glyph
// outlines are read once, in font units, and kept for every frame.

type glyph struct {
	segs    sfnt.Segments
	advance float64
	index   sfnt.GlyphIndex
}

var (
	fontOnce sync.Once
	fontFace *sfnt.Font
	fontErr  error
	fontUPM  float64
	glyphMu  sync.RWMutex
	glyphs   = map[rune]*glyph{}
)

func theFont() (*sfnt.Font, error) {
	fontOnce.Do(func() {
		fontFace, fontErr = sfnt.Parse(compose.Font)
		if fontErr == nil {
			fontUPM = float64(fontFace.UnitsPerEm())
		}
	})
	return fontFace, fontErr
}

func glyphOf(r rune) *glyph {
	glyphMu.RLock()
	g := glyphs[r]
	glyphMu.RUnlock()
	if g != nil {
		return g
	}
	f, err := theFont()
	if err != nil {
		return &glyph{}
	}
	var buf sfnt.Buffer
	ppem := fixed.Int26_6(fontUPM * 64)
	idx, err := f.GlyphIndex(&buf, r)
	g = &glyph{index: idx}
	if err == nil {
		if segs, err := f.LoadGlyph(&buf, idx, ppem, nil); err == nil {
			g.segs = append(sfnt.Segments(nil), segs...)
		}
		if adv, err := f.GlyphAdvance(&buf, idx, ppem, font.HintingNone); err == nil {
			g.advance = float64(adv) / 64
		}
	}
	glyphMu.Lock()
	glyphs[r] = g
	glyphMu.Unlock()
	return g
}

func kern(a, b *glyph) float64 {
	f, err := theFont()
	if err != nil || a == nil {
		return 0
	}
	var buf sfnt.Buffer
	k, err := f.Kern(&buf, a.index, b.index, fixed.Int26_6(fontUPM*64), font.HintingNone)
	if err != nil {
		return 0
	}
	return float64(k) / 64
}

// textWidth measures a line in units of the given size.
func textWidth(s string, size float64) float64 {
	if _, err := theFont(); err != nil {
		return 0
	}
	w := 0.0
	var prev *glyph
	for _, r := range s {
		g := glyphOf(r)
		w += kern(prev, g) + g.advance
		prev = g
	}
	return w * size / fontUPM
}

// textPath adds a line of text with its baseline starting at (x, y).
func textPath(b *pathBuilder, s string, x, y, size float64) {
	if _, err := theFont(); err != nil {
		return
	}
	k := size / fontUPM
	pen := 0.0
	var prev *glyph
	for _, r := range s {
		g := glyphOf(r)
		pen += kern(prev, g)
		ox := x + pen*k
		for _, seg := range g.segs {
			p := func(i int) (float64, float64) {
				return ox + float64(seg.Args[i].X)/64*k, y + float64(seg.Args[i].Y)/64*k
			}
			switch seg.Op {
			case sfnt.SegmentOpMoveTo:
				b.close()
				x0, y0 := p(0)
				b.moveTo(x0, y0)
			case sfnt.SegmentOpLineTo:
				x1, y1 := p(0)
				b.lineTo(x1, y1)
			case sfnt.SegmentOpQuadTo:
				x1, y1 := p(0)
				x2, y2 := p(1)
				b.quadTo(x1, y1, x2, y2)
			case sfnt.SegmentOpCubeTo:
				x1, y1 := p(0)
				x2, y2 := p(1)
				x3, y3 := p(2)
				b.cubicTo(x1, y1, x2, y2, x3, y3)
			}
		}
		b.close()
		pen += g.advance
		prev = g
	}
}
