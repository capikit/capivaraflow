package align

import (
	"math"
	"strings"
	"unicode"
)

// Mouth shapes, one letter each:
//
//	X rest (silence)          A closed (m, b, p)
//	B teeth, most consonants  C open (e)
//	D wide open (a)           E round (o)
//	F pucker (u, w)           G lip on teeth (f, v)
const (
	Rest, Closed, Teeth, Open, Wide, Round, Pucker, LipTeeth = "X", "A", "B", "C", "D", "E", "F", "G"
)

// phone is one mouth shape inside a word and its share of the word's time.
type phone struct {
	shape  string
	weight float64
}

// phones reads a word letter by letter into mouth shapes. Portuguese and
// Spanish are written close to how they sound; English is rough.
func phones(word, lang string) []phone {
	lang = baseLang(lang)
	var out []phone
	for _, part := range strings.Fields(spoken(word, lang)) {
		rs := []rune(strings.ToLower(part))
		var l []rune
		for _, r := range rs {
			if unicode.IsLetter(r) {
				l = append(l, r)
			}
		}
		for i := 0; i < len(l); i++ {
			r := l[i]
			next := rune(0)
			if i+1 < len(l) {
				next = l[i+1]
			}
			last := i == len(l)-1 || (i == len(l)-2 && l[len(l)-1] == 's')
			var s string
			w := 1.0
			switch {
			case strings.ContainsRune("aáàâã", r):
				s, w = Wide, 2
			case strings.ContainsRune("eéê", r):
				s, w = Open, 2
				if lang == "pt" && last && r == 'e' && len(l) > 2 { // final e sounds like i
					s = Teeth
				}
				if lang == "en" && last && r == 'e' && len(l) > 2 { // silent e
					continue
				}
				if lang == "en" && next == 'e' { // ee
					s = Teeth
					i++
				}
			case strings.ContainsRune("iíy", r):
				if r == 'y' && i == 0 {
					s = Teeth
					break
				}
				s, w = Teeth, 1.6
			case strings.ContainsRune("oóôõ", r):
				s, w = Round, 2
				if lang == "pt" && last && r == 'o' && len(l) > 2 { // final o sounds like u
					s = Pucker
				}
				if lang == "en" && next == 'o' { // oo
					s = Pucker
					i++
				}
			case strings.ContainsRune("uúü", r):
				if i > 0 && (l[i-1] == 'q' || l[i-1] == 'g') && strings.ContainsRune("eiéí", next) && lang != "en" {
					continue // silent u of que, gui
				}
				s, w = Pucker, 2
			case r == 'w':
				s = Pucker
			case r == 'm' || r == 'b' || r == 'p':
				s, w = Closed, 1.2
			case r == 'f' || r == 'v':
				s, w = LipTeeth, 1.2
			case r == 'h' && lang != "en":
				continue // silent, or part of ch, lh, nh
			default:
				s = Teeth
			}
			if n := len(out); n > 0 && out[n-1].shape == s {
				out[n-1].weight += w
				continue
			}
			out = append(out, phone{s, w})
		}
	}
	return out
}

// Visemes gives one mouth shape per video frame, from timed words: each
// word's letters become shapes spread over its time, frames outside words
// rest (X), and every shape is held at least two frames so the mouth does not
// flicker. frames is the number of frames (0: up to the last word, or the
// length of loudness). loudness (0..1 per frame, from Loudness) is optional:
// quiet frames rest, except closed lips.
func Visemes(words []Word, lang string, fps int, frames int, loudness []float64) []string {
	if fps <= 0 {
		fps = 30
	}
	if frames <= 0 {
		frames = len(loudness)
		for _, w := range words {
			frames = max(frames, int(math.Ceil(w.End*float64(fps))))
		}
	}
	out := make([]string, frames)
	for i := range out {
		out[i] = Rest
	}
	for _, w := range words {
		ph := phones(w.Text, lang)
		if len(ph) == 0 || w.End <= w.Start {
			continue
		}
		total := 0.0
		for _, p := range ph {
			total += p.weight
		}
		f0 := max(int(math.Round(w.Start*float64(fps))), 0)
		f1 := min(int(math.Round(w.End*float64(fps))), frames)
		for f := f0; f < f1; f++ {
			pos := ((float64(f)+0.5)/float64(fps) - w.Start) / (w.End - w.Start) * total
			acc := 0.0
			shape := ph[len(ph)-1].shape
			for _, p := range ph {
				acc += p.weight
				if pos < acc {
					shape = p.shape
					break
				}
			}
			out[f] = shape
		}
	}
	if len(loudness) > 0 {
		for f := range out {
			if f < len(loudness) && loudness[f] < 0.1 && out[f] != Closed {
				out[f] = Rest
			}
		}
	}
	holdTwo(out)
	return out
}

// holdTwo removes one-frame shapes: closed lips borrow the next frame (they
// must be seen), any other shape takes its neighbour's.
func holdTwo(s []string) {
	for i := 0; i < len(s); i++ {
		if (i > 0 && s[i-1] == s[i]) || (i+1 < len(s) && s[i+1] == s[i]) {
			continue
		}
		switch {
		case s[i] == Closed && i+1 < len(s):
			s[i+1] = Closed
			i++
		case i > 0:
			s[i] = s[i-1]
		case i+1 < len(s):
			s[i] = s[i+1]
		}
	}
}

// Loudness measures every video frame of the audio from 0 (the recording's
// quiet floor) to 1 (its loud peaks), for lip sync and gestures.
func Loudness(pcm []float32, sampleRate, fps int) []float64 {
	if sampleRate <= 0 || len(pcm) == 0 {
		return nil
	}
	if fps <= 0 {
		fps = 30
	}
	n := int(math.Ceil(float64(len(pcm)) * float64(fps) / float64(sampleRate)))
	db := make([]float64, n)
	for f := range n {
		a := int(float64(f) * float64(sampleRate) / float64(fps))
		b := min(int(float64(f+1)*float64(sampleRate)/float64(fps)), len(pcm))
		sum := 0.0
		for _, s := range pcm[a:b] {
			sum += float64(s) * float64(s)
		}
		db[f] = 10 * math.Log10(sum/float64(max(b-a, 1))+1e-10)
	}
	floor, peak := percentile(db, 0.10), percentile(db, 0.95)
	out := make([]float64, n)
	if peak-floor < 6 {
		for f := range out {
			if peak > -60 {
				out[f] = 1
			}
		}
		return out
	}
	for f, d := range db {
		out[f] = math.Max(0, math.Min(1, (d-floor)/(peak-floor)))
	}
	return out
}
