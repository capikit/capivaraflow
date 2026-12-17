package align

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

const rate = 16000

// speechLike builds a recording from parts: a positive length is a voiced
// stretch (a tone with a syllable-like wobble), a negative one silence.
func speechLike(parts ...float64) []float32 {
	var out []float32
	for _, p := range parts {
		n := int(math.Abs(p) * rate)
		for i := range n {
			if p < 0 {
				out = append(out, float32(0.001*math.Sin(float64(i)))) // faint noise floor
				continue
			}
			t := float64(i) / rate
			env := 0.6 + 0.4*math.Sin(2*math.Pi*4*t) // about four syllables a second
			out = append(out, float32(0.5*env*math.Sin(2*math.Pi*180*t)))
		}
	}
	return out
}

func TestWordsSnapPausesToSilences(t *testing.T) {
	// Three sentences of different lengths, separated by silences, plus a
	// short dip inside the first sentence that is not a pause.
	pcm := speechLike(-0.3, 0.7, -0.05, 0.6, -0.5, 1.9, -0.4, 0.5, -0.3)
	text := "Hoje o dia está bonito. Amanhã vai chover bastante na cidade, talvez. Depois sol."
	ws := Words(pcm, rate, text, "pt")
	if len(ws) != 14 {
		t.Fatalf("got %d words: %+v", len(ws), ws)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.06 }
	if !near(ws[0].Start, 0.3) {
		t.Errorf("first word starts at %.3f, want 0.3", ws[0].Start)
	}
	if !near(ws[4].End, 1.65) || !near(ws[5].Start, 2.15) {
		t.Errorf("first sentence ends at %.3f and the second starts at %.3f, want 1.65 and 2.15", ws[4].End, ws[5].Start)
	}
	if !near(ws[11].End, 4.05) || !near(ws[12].Start, 4.45) {
		t.Errorf("second sentence ends at %.3f and the third starts at %.3f, want 4.05 and 4.45", ws[11].End, ws[12].Start)
	}
	if !near(ws[13].End, 4.95) {
		t.Errorf("last word ends at %.3f, want 4.95", ws[13].End)
	}
	dur := float64(len(pcm)) / rate
	for i, w := range ws {
		if w.End < w.Start || w.Start < 0 || w.End > dur+1e-9 || (i > 0 && w.Start < ws[i-1].Start) {
			t.Fatalf("word %d out of order or outside the audio: %+v", i, w)
		}
	}
}

func TestWordsCommaWithoutSilence(t *testing.T) {
	// One unbroken stretch: the comma has no silence to land on, and words
	// still cover the voice from its start to its end.
	pcm := speechLike(-0.2, 2, -0.2)
	ws := Words(pcm, rate, "um, dois três quatro", "pt")
	if len(ws) != 4 || math.Abs(ws[0].Start-0.2) > 0.05 || math.Abs(ws[3].End-2.2) > 0.05 {
		t.Fatalf("words = %+v", ws)
	}
}

func TestWordsClampAndEdgeCases(t *testing.T) {
	if Words(speechLike(1), rate, "  — ", "pt") != nil {
		t.Fatal("a text without words gave words")
	}
	ws := Words(nil, rate, "sem áudio", "pt")
	if len(ws) != 2 || ws[1].End != 0 {
		t.Fatalf("no audio: %+v", ws)
	}
	// All silence: words spread over the whole (tiny) audio, inside it.
	ws = Words(make([]float32, rate/2), rate, "um dois três", "pt")
	if len(ws) != 3 || ws[2].End > 0.5 {
		t.Fatalf("silence: %+v", ws)
	}
	// A dash alone adds a pause to the word before it.
	toks := tokenize("isso — aquilo", "pt")
	if len(toks) != 2 || toks[0].pause != 1 {
		t.Fatalf("tokens = %+v", toks)
	}
}

func TestNumbersReadAsWords(t *testing.T) {
	for _, c := range []struct{ in, lang, want string }{
		{"30", "pt", "trinta"},
		{"12", "pt-BR", "doze"},
		{"240", "pt", "duzentos e quarenta"},
		{"100", "pt", "cem"},
		{"101", "pt", "cento e um"},
		{"1.000", "pt", "mil"},
		{"1200", "pt", "mil e duzentos"},
		{"1250", "pt", "mil duzentos e cinquenta"},
		{"2.000.000", "pt", "dois milhões"},
		{"12,50", "pt", "doze vírgula cinquenta"},
		{"50%", "pt", "cinquenta por cento"},
		{"R$30,", "pt", "R trinta"},
		{"21", "es", "veintiuno"},
		{"45", "es", "cuarenta y cinco"},
		{"100", "es", "cien"},
		{"1000000", "es", "un millón"},
		{"240", "en", "two hundred forty"},
		{"1,500", "en", "one thousand five hundred"},
		{"3.14", "en", "three point one four"},
		{"word", "en", "word"},
	} {
		if got := spoken(c.in, c.lang); got != c.want {
			t.Errorf("spoken(%q, %s) = %q, want %q", c.in, c.lang, got, c.want)
		}
	}
	// A number weighs what it takes to say.
	if weight("240", "pt") <= weight("duzentos", "pt") {
		t.Error("240 should weigh more than one of its words")
	}
}

func TestSyllables(t *testing.T) {
	for _, c := range []struct {
		w, lang string
		want    int
	}{
		{"praia", "pt", 2}, {"reais", "pt", 2}, {"dia", "pt", 2}, {"aposentar", "pt", 4},
		{"infalível", "pt", 4}, {"despertador", "pt", 4}, {"pão", "pt", 1}, {"limões", "pt", 2},
		{"queijo", "pt", 2}, {"guerra", "pt", 2}, {"saída", "pt", 3}, {"série", "pt", 2},
		{"ciudad", "es", 2}, {"historia", "es", 3}, {"muy", "es", 1}, {"poeta", "es", 3},
		{"make", "en", 1}, {"table", "en", 2}, {"jumped", "en", 1}, {"wanted", "en", 2}, {"beautiful", "en", 3},
		{"R$", "pt", 1}, {"—", "pt", 0},
	} {
		if got := Syllables(c.w, c.lang); got != c.want {
			t.Errorf("Syllables(%q, %s) = %d, want %d", c.w, c.lang, got, c.want)
		}
	}
}

func TestVisemes(t *testing.T) {
	// "mapa" over 0.0–0.4 s at 30 fps: closed, wide, closed, wide (vowels last longer).
	got := strings.Join(Visemes([]Word{{"mapa", 0, 0.4}}, "pt", 30, 16, nil), "")
	if got != "AADDDDAADDDDXXXX" {
		t.Errorf("mapa = %s", got)
	}
	// Final o reads as u in Portuguese, f is lip on teeth.
	if s := strings.Join(Visemes([]Word{{"fogo", 0, 0.4}}, "pt", 30, 12, nil), ""); s[:2] != "GG" || !strings.HasSuffix(strings.TrimRight(s, "X"), "F") {
		t.Errorf("fogo = %s", s)
	}
	// Every shape lasts at least two frames, closed lips included.
	vs := Visemes([]Word{{"ambipupa", 0, 0.3}, {"vovô", 0.35, 0.5}}, "pt", 30, 0, nil)
	for i := 0; i < len(vs); {
		j := i
		for j < len(vs) && vs[j] == vs[i] {
			j++
		}
		if j-i < 2 {
			t.Fatalf("one-frame shape %s at %d: %v", vs[i], i, vs)
		}
		i = j
	}
	if len(vs) != 15 {
		t.Fatalf("frames = %d, want 15 (up to the last word)", len(vs))
	}
	// Quiet frames rest, except closed lips.
	loud := make([]float64, 12)
	for i := range loud {
		loud[i] = 1
	}
	loud[4], loud[5] = 0, 0 // inside the "a" after m
	s := strings.Join(Visemes([]Word{{"mapa", 0, 0.4}}, "pt", 30, 12, loud), "")
	if s[4:6] != "XX" || s[0] != 'A' {
		t.Errorf("quiet frames = %s", s)
	}
	// English: "moon" puckers on oo.
	if s := strings.Join(Visemes([]Word{{"moon", 0, 0.3}}, "en", 30, 9, nil), ""); !strings.Contains(s, "F") || s[0] != 'A' {
		t.Errorf("moon = %s", s)
	}
	// Numbers are read: "7" in pt is "sete".
	if ph := phones("7", "pt"); len(ph) == 0 || ph[0].shape != Teeth {
		t.Errorf("7 = %+v", ph)
	}
}

func TestLoudness(t *testing.T) {
	pcm := speechLike(-0.5, 0.5, -0.5)
	l := Loudness(pcm, rate, 10)
	if len(l) != 15 {
		t.Fatalf("frames = %d", len(l))
	}
	if l[1] > 0.05 || l[7] < 0.8 || l[13] > 0.05 {
		t.Fatalf("loudness = %v", l)
	}
	if Loudness(nil, rate, 30) != nil {
		t.Fatal("no audio gave loudness")
	}
}

func wav(samples [][]int16, sampleRate int) []byte {
	ch := len(samples[0])
	data := make([]byte, 0, len(samples)*ch*2)
	for _, f := range samples {
		for _, s := range f {
			data = binary.LittleEndian.AppendUint16(data, uint16(s))
		}
	}
	b := []byte("RIFF\x00\x00\x00\x00WAVE")
	b = append(b, "fmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, uint16(ch))
	b = binary.LittleEndian.AppendUint32(b, uint32(sampleRate))
	b = binary.LittleEndian.AppendUint32(b, uint32(sampleRate*ch*2))
	b = binary.LittleEndian.AppendUint16(b, uint16(ch*2))
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "LIST"...) // an extra chunk with an odd size, padded
	b = binary.LittleEndian.AppendUint32(b, 3)
	b = append(b, 'a', 'b', 'c', 0)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
	b = append(b, data...)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return b
}

func TestReadWAV(t *testing.T) {
	mono := wav([][]int16{{0}, {16384}, {-32768}, {32767}}, 22050)
	pcm, sr, err := ReadWAV(mono)
	if err != nil || sr != 22050 || len(pcm) != 4 || pcm[1] != 0.5 || pcm[2] != -1 {
		t.Fatalf("mono: %v %d %v", pcm, sr, err)
	}
	stereo := wav([][]int16{{16384, -16384}, {16384, 16384}, {0, 8192}}, 48000)
	pcm, sr, err = ReadWAV(stereo)
	if err != nil || sr != 48000 || len(pcm) != 3 || pcm[0] != 0 || pcm[1] != 0.5 || pcm[2] != 0.125 {
		t.Fatalf("stereo: %v %d %v", pcm, sr, err)
	}
	// A streamed file with an unknown data size is read to its end.
	streamed := wav([][]int16{{1}, {2}, {3}}, 8000)
	copy(streamed[len(streamed)-10:], []byte{0xff, 0xff, 0xff, 0xff})
	if pcm, _, err := ReadWAV(streamed); err != nil || len(pcm) != 3 {
		t.Fatalf("streamed: %v %v", pcm, err)
	}
	if _, _, err := ReadWAV([]byte("ID3 not a wav at all")); err == nil {
		t.Fatal("an MP3 was read")
	}
	bits8 := wav([][]int16{{1}}, 8000)
	bits8[34] = 8
	if _, _, err := ReadWAV(bits8); err == nil {
		t.Fatal("8-bit audio was read as 16-bit")
	}
}
