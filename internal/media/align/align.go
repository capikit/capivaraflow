// Package align times a spoken text against its audio without speech
// models: it finds where the voice is (short-window loudness with a
// threshold that adapts to the recording), spreads the words over the
// voiced stretches by their syllables, and places the pauses that
// punctuation asks for at real silences. It is good enough for karaoke
// captions and lip sync, needs no downloads and does no I/O.
//
// Visemes turns timed words into one mouth shape per video frame, and
// Loudness measures how loud each video frame is.
package align

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Word is one written word of the text and when it is spoken, in seconds
// from the start of the audio.
type Word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// hop is the analysis step (10 ms); each step measures a 20 ms window.
const hop = 0.01

// token is a written word with its timing weight and the pause after it.
type token struct {
	text   string
	weight float64
	pause  int // 0 none, 1 comma-like, 2 end of a sentence
}

// tokenize splits a text into words. Pieces without letters or digits
// (dashes, ellipses alone) add their pause to the word before them.
func tokenize(text, lang string) []token {
	var out []token
	for _, f := range strings.Fields(text) {
		p := pauseAfter(f)
		if !strings.ContainsFunc(f, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			if len(out) > 0 {
				out[len(out)-1].pause = max(out[len(out)-1].pause, p, 1)
			}
			continue
		}
		out = append(out, token{text: f, weight: weight(f, lang), pause: p})
	}
	return out
}

// pauseAfter reads the punctuation that ends a written word.
func pauseAfter(w string) int {
	w = strings.TrimRightFunc(w, func(r rune) bool { return strings.ContainsRune(`"'”’»)]*_`, r) })
	r, _ := utf8.DecodeLastRuneInString(w)
	switch {
	case strings.ContainsRune(".!?…:;", r):
		return 2
	case strings.ContainsRune(",—–-", r):
		return 1
	}
	return 0
}

// weight is how long a written word takes to say, in rough syllable units:
// its syllables (numbers read as words) plus a little for every letter, so
// consonant clusters count too.
func weight(w, lang string) float64 {
	total := 0.0
	for _, part := range strings.Fields(spoken(w, lang)) {
		syl := Syllables(part, lang)
		letters := 0
		for _, r := range part {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if syl == 0 {
			continue
		}
		total += float64(syl) + 0.12*float64(letters)
	}
	if total == 0 {
		total = 1
	}
	return total
}

// voice is the loudness analysis of a recording.
type voice struct {
	db          []float64 // per hop
	voiced      []bool
	floor, peak float64
	duration    float64
}

func analyse(pcm []float32, sampleRate int) voice {
	v := voice{duration: float64(len(pcm)) / float64(sampleRate)}
	step := max(int(hop*float64(sampleRate)), 1)
	win := 2 * step
	n := len(pcm) / step
	v.db = make([]float64, n)
	for i := range n {
		a, b := i*step-step/2, i*step-step/2+win
		a, b = max(a, 0), min(b, len(pcm))
		sum := 0.0
		for _, s := range pcm[a:b] {
			sum += float64(s) * float64(s)
		}
		v.db[i] = 10 * math.Log10(sum/float64(max(b-a, 1))+1e-10)
	}
	v.floor, v.peak = percentile(v.db, 0.10), percentile(v.db, 0.95)
	v.voiced = make([]bool, n)
	if v.peak-v.floor < 6 { // no contrast: all voice (or all silence)
		for i := range v.voiced {
			v.voiced[i] = v.peak > -60
		}
		return v
	}
	thr := v.floor + 0.32*(v.peak-v.floor)
	for i, d := range v.db {
		v.voiced[i] = d > thr
	}
	// Fill voiced gaps shorter than 30 ms and drop voiced blips as short.
	fill(v.voiced, false, 3)
	fill(v.voiced, true, 3)
	return v
}

// fill flips runs of value shorter than n hops that sit between runs of the
// other value.
func fill(b []bool, value bool, n int) {
	for i := 0; i < len(b); {
		if b[i] != value {
			i++
			continue
		}
		j := i
		for j < len(b) && b[j] == value {
			j++
		}
		if i > 0 && j < len(b) && j-i < n {
			for k := i; k < j; k++ {
				b[k] = !value
			}
		}
		i = j
	}
}

func percentile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	return s[min(int(q*float64(len(s))), len(s)-1)]
}

// gap is a silence inside the speech, in seconds.
type gap struct{ start, end float64 }

func (v voice) speech() (start, end float64, gaps []gap) {
	first, last := -1, -1
	for i, on := range v.voiced {
		if on {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, v.duration, nil
	}
	start, end = float64(first)*hop, math.Min(float64(last+1)*hop, v.duration)
	for i := first; i <= last; {
		if v.voiced[i] {
			i++
			continue
		}
		j := i
		for j <= last && !v.voiced[j] {
			j++
		}
		if j-i >= 6 { // 60 ms: shorter dips are stop consonants
			gaps = append(gaps, gap{float64(i) * hop, float64(j) * hop})
		}
		i = j
	}
	return start, end, gaps
}

// Words times every written word of text against the audio. Numbers count
// as the words they are read as, and the pauses after punctuation land on
// silences of the audio when there are some nearby. All times stay inside
// the audio. A text without words gives nil.
func Words(pcm []float32, sampleRate int, text, lang string) []Word {
	toks := tokenize(text, lang)
	if len(toks) == 0 {
		return nil
	}
	out := make([]Word, len(toks))
	for i, t := range toks {
		out[i].Text = t.text
	}
	if sampleRate <= 0 || len(pcm) == 0 {
		return out
	}
	v := analyse(pcm, sampleRate)
	start, end, gaps := v.speech()
	cuts := place(toks, start, end, gaps)
	// Inside each stretch between chosen silences, words follow the voiced
	// time: quiet hops count less, so a word does not sit in a dip.
	soft := make([]float64, len(v.voiced)+1)
	for i, on := range v.voiced {
		w := 0.35
		if on {
			w = 1
		}
		soft[i+1] = soft[i] + w
	}
	at := func(t float64) float64 { // cumulative soft time at t
		x := t / hop
		i := int(x)
		if i < 0 {
			return 0
		}
		if i >= len(soft)-1 {
			return soft[len(soft)-1]
		}
		return soft[i] + (x-float64(i))*(soft[i+1]-soft[i])
	}
	inv := func(c float64) float64 { // the time where cumulative soft time is c
		i, _ := slices.BinarySearch(soft, c)
		if i <= 0 {
			return 0
		}
		if i >= len(soft) {
			return float64(len(soft)-1) * hop
		}
		d := soft[i] - soft[i-1]
		return (float64(i-1) + (c-soft[i-1])/d) * hop
	}
	for s := 0; s+1 < len(cuts); s++ {
		a, b := cuts[s], cuts[s+1]
		w := 0.0
		for k := a.token; k < b.token; k++ {
			w += toks[k].weight
		}
		ca, cb := at(a.end), at(b.start)
		acc := 0.0
		for k := a.token; k < b.token; k++ {
			out[k].Start = inv(ca + (cb-ca)*acc/w)
			acc += toks[k].weight
			out[k].End = inv(ca + (cb-ca)*acc/w)
		}
		if a.token < b.token {
			out[a.token].Start = a.end
			out[b.token-1].End = b.start
		}
	}
	prev := 0.0
	for i := range out {
		out[i].Start = math.Max(math.Min(out[i].Start, v.duration), prev)
		out[i].End = math.Max(math.Min(out[i].End, v.duration), out[i].Start)
		prev = out[i].Start
		out[i].Start, out[i].End = round3(out[i].Start), round3(out[i].End)
	}
	return out
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

// cut is a chosen boundary: the words before token end at start, the
// words from token on begin at end.
type cut struct {
	token      int
	start, end float64
}

// place chooses which silences hold which word boundaries. It is a dynamic
// programme over (boundary, silence) pairs: a stretch of words between two
// chosen silences costs how far its speaking rate is from the overall rate,
// a silence left inside words costs its length, and a punctuation mark
// without a silence costs a little; a silence at punctuation earns a bonus.
func place(toks []token, start, end float64, gaps []gap) []cut {
	n, m := len(toks), len(gaps)
	cw := make([]float64, n+1) // cumulative weights
	for i, t := range toks {
		cw[i+1] = cw[i] + t.weight
	}
	// Nodes: 0 is the speech start, 1..m the silences, m+1 the speech end.
	node := func(j int) gap {
		switch j {
		case 0:
			return gap{start, start}
		case m + 1:
			return gap{end, end}
		}
		return gaps[j-1]
	}
	punctCost := func(k int) float64 {
		switch toks[k-1].pause {
		case 2:
			return 1.2
		case 1:
			return 0.5
		}
		return 0
	}
	// Punctuation boundaries strictly inside tokens (k, k'): their cost.
	cpc := make([]float64, n+1)
	for k := 1; k < n; k++ {
		cpc[k] = cpc[k-1] + punctCost(k)
	}
	cpc[n] = cpc[n-1]
	inside := func(k, k2 int) float64 {
		if k2-1 <= k {
			return 0
		}
		return cpc[k2-1] - cpc[k]
	}
	skip := make([]float64, m+2) // cumulative cost of silences left inside words
	for j := 1; j <= m; j++ {
		g := gaps[j-1]
		skip[j] = skip[j-1] + 12*math.Max(g.end-g.start-0.04, 0)
	}
	skip[m+1] = skip[m]
	bonus := func(k, j int) float64 {
		if k == 0 || k == n {
			return 0
		}
		g := node(j)
		l := math.Min(g.end-g.start, 0.6)
		switch toks[k-1].pause {
		case 2:
			return 2 + 4*l
		case 1:
			return 1.2 + 3*l
		}
		return -0.6 + 2*l // a breath where no punctuation is written
	}
	total := cw[n]
	voicedLen := end - start
	for _, g := range gaps {
		if g.end-g.start >= 0.15 {
			voicedLen -= g.end - g.start
		}
	}
	rate := math.Max(voicedLen, 0.01*total) / total
	span := end - start
	band := math.Max(5, 0.2*span)
	const maxWords, maxSkip = 60, 40
	var best []cut
	for round := 0; round < 2; round++ {
		inf := math.Inf(1)
		cost := make([][]float64, n+1)
		from := make([][][2]int, n+1)
		for k := range cost {
			cost[k] = make([]float64, m+2)
			from[k] = make([][2]int, m+2)
			for j := range cost[k] {
				cost[k][j] = inf
			}
		}
		// A boundary k may only meet a silence near where the overall rate
		// puts it.
		near := func(k, j int) bool {
			if k == 0 {
				return j == 0
			}
			if k == n {
				return j == m+1
			}
			if j == 0 || j == m+1 {
				return false
			}
			want := start + cw[k]/total*span
			return math.Abs(node(j).start-want) <= band
		}
		cost[0][0] = 0
		for k := 0; k < n; k++ {
			for j := 0; j <= m; j++ {
				if cost[k][j] == inf {
					continue
				}
				a := node(j)
				for k2 := k + 1; k2 <= min(n, k+maxWords); k2++ {
					w := cw[k2] - cw[k]
					for j2 := j + 1; j2 <= min(m+1, j+maxSkip); j2++ {
						if (k2 == n) != (j2 == m+1) || !near(k2, j2) {
							continue
						}
						d := node(j2).start - a.end
						if d <= 0 {
							continue
						}
						r := math.Log(d / (w * rate))
						c := cost[k][j] + 1.5*w*r*r + (skip[j2-1] - skip[j]) + inside(k, k2) - bonus(k2, j2)
						if c < cost[k2][j2] {
							cost[k2][j2] = c
							from[k2][j2] = [2]int{k, j}
						}
					}
				}
			}
		}
		if cost[n][m+1] == inf {
			break
		}
		var cuts []cut
		for k, j := n, m+1; ; {
			g := node(j)
			cuts = append(cuts, cut{k, g.start, g.end})
			if k == 0 {
				break
			}
			p := from[k][j]
			k, j = p[0], p[1]
		}
		slices.Reverse(cuts)
		best = cuts
		// Re-estimate the rate from the stretches that were chosen.
		spoken := 0.0
		for s := 0; s+1 < len(cuts); s++ {
			spoken += cuts[s+1].start - cuts[s].end
		}
		rate = spoken / total
	}
	if best == nil { // nothing fits: one stretch over all the speech
		best = []cut{{0, start, start}, {n, end, end}}
	}
	return best
}
