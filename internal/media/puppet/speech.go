package puppet

import "capivaraflow/internal/media/align"

// Word is a spoken word and when it is said, in seconds. Speech timing,
// mouth shapes and loudness come from internal/media/align.
type Word = align.Word

// Envelope smooths loudness so nothing moves frame by frame: it rises in
// a few frames and falls slower.
func Envelope(loud []float64) []float64 {
	out := make([]float64, len(loud))
	e := 0.0
	for i, v := range loud {
		k := 0.12
		if v > e {
			k = 0.25
		}
		e += (v - e) * k
		out[i] = e
	}
	return out
}
