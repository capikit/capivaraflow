// Package compose turns a list of scenes (a picture, a spoken audio file,
// captions and text overlays) into the two things ffmpeg needs to render a
// video: an ASS subtitle file with every text on screen and the command's
// arguments. It does no I/O, so the whole plan is testable without ffmpeg.
package compose

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Font is the typeface the texts are drawn with (Montserrat ExtraBold,
// SIL Open Font License 1.1, see fonts/OFL.txt).
//
//go:embed fonts/Montserrat-ExtraBold.ttf
var Font []byte

// FontName is the family name ASS styles refer to.
const FontName = "Montserrat ExtraBold"

// Overlay is a text shown over a scene for its whole length.
type Overlay struct {
	// Lines of text; with Reveal they appear one after another.
	Lines []string `json:"lines"`
	// Position: top, center or bottom.
	Position string `json:"position"`
	// Style: box (text on a dark panel) or plain (outlined text).
	Style string `json:"style"`
	// Size: small, medium or large.
	Size string `json:"size"`
	// Reveal shows the lines one by one across the scene.
	Reveal bool `json:"reveal"`
	// HighlightLast paints the last line in the highlight colour.
	HighlightLast bool `json:"highlightLast"`
}

// Scene is one part of the video.
type Scene struct {
	// Image is the picture's path inside the container; empty draws the
	// background colour.
	Image string
	// Audio is the spoken audio's path inside the container; empty is silence.
	Audio string
	// Duration in seconds: the audio's length, or the scene's own length.
	Duration float64
	// Caption is the spoken text, shown as captions while the audio plays.
	Caption string
	// Words, when given, time the captions: when each word is spoken, in
	// seconds from the start of the scene's audio (from the media.align
	// step). Without them the time is shared out by the words' lengths.
	Words    []Word
	Overlays []Overlay
}

// Word is a spoken word and when it is said, in seconds from the start of
// its scene.
type Word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Sound is a short audio file played once at a moment of the video.
type Sound struct {
	// At is when it starts, in seconds from the start of the video.
	At float64
	// File is its path inside the container.
	File string
	// Volume: 1 keeps the file as it is (0 means 1), at most 4.
	Volume float64
}

// Text is an overlay shown from Start to End (seconds from the start of the
// video), for videos whose texts are not tied to scenes.
type Text struct {
	Overlay
	Start, End float64
}

// Plan is a whole video.
type Plan struct {
	Width, Height, FPS int
	// Header is a text kept at the top of every scene.
	Header string
	// Captions shows each scene's spoken text, Words at a time, with the
	// word being spoken in the highlight colour.
	Captions bool
	Words    int
	// Colours as #RRGGBB.
	TextColor, HighlightColor, Background string
	// Motion slowly zooms into every picture.
	Motion bool
	// Gap is silence added after each scene's audio, in seconds.
	Gap    float64
	Scenes []Scene
	// Music is a background audio file (path in the container) looped
	// under the voice at MusicVolume (0..1).
	Music       string
	MusicVolume float64
	// Transition is a short sound played at each change of scene.
	Transition string
	// SubtitlesFile and FontsDir are the paths, inside the container, of
	// the ASS file and of the folder holding Font.
	SubtitlesFile, FontsDir string
	Output                  string

	// Frames is a numbered picture sequence drawn elsewhere, as an ffmpeg
	// pattern such as /work/vol/tmp/%05d.jpg (numbered from 0, at FPS).
	// When set it is the whole picture of the video, and Scenes only give
	// the audio and the texts.
	Frames string
	// Upper writes the captions in capitals.
	Upper bool
	// Phrases ends a caption after a word that closes with punctuation
	// (and leaves out trailing commas and full stops), so captions follow
	// the phrases of the speech.
	Phrases bool
	// CaptionScale makes the captions bigger or smaller (0 means 1).
	CaptionScale float64
	// Sounds are short cues mixed into the audio.
	Sounds []Sound
	// Texts are overlays with their own times.
	Texts []Text
}

// Lengths returns where each scene starts and how long it lasts.
func (p Plan) Lengths() (starts, lengths []float64, total float64) {
	for _, s := range p.Scenes {
		d := s.Duration
		if s.Audio != "" {
			d += p.Gap
		}
		if d <= 0 {
			d = 3
		}
		starts = append(starts, total)
		lengths = append(lengths, d)
		total += d
	}
	return starts, lengths, total
}

// Check fills defaults and refuses a plan ffmpeg cannot render.
func (p *Plan) Check() error {
	if len(p.Scenes) == 0 {
		return errors.New("the video has no scenes")
	}
	if len(p.Scenes) > 200 {
		return errors.New("a video has at most 200 scenes")
	}
	if p.Width <= 0 || p.Height <= 0 {
		p.Width, p.Height = 1080, 1920
	}
	if p.Width%2 == 1 || p.Height%2 == 1 || p.Width > 3840 || p.Height > 3840 || p.Width < 64 || p.Height < 64 {
		return errors.New("width and height must be even numbers from 64 to 3840")
	}
	if p.FPS <= 0 {
		p.FPS = 30
	}
	if p.FPS > 60 {
		return errors.New("at most 60 frames per second")
	}
	if p.Words <= 0 {
		p.Words = 3
	}
	if p.TextColor == "" {
		p.TextColor = "#FFFFFF"
	}
	if p.HighlightColor == "" {
		p.HighlightColor = "#FFD400"
	}
	if p.Background == "" {
		p.Background = "#1D2433"
	}
	for _, c := range []string{p.TextColor, p.HighlightColor, p.Background} {
		if _, err := hexColor(c); err != nil {
			return err
		}
	}
	if p.Gap < 0 || p.Gap > 5 {
		return errors.New("the gap after each scene is from 0 to 5 seconds")
	}
	if p.MusicVolume <= 0 || p.MusicVolume > 1 {
		p.MusicVolume = 0.15
	}
	if len(p.Sounds) > 200 {
		return errors.New("a video has at most 200 sound cues")
	}
	for _, sd := range p.Sounds {
		if sd.File == "" || sd.At < 0 {
			return errors.New("every sound cue needs a file and a time from 0 on")
		}
	}
	_, _, total := p.Lengths()
	if total > 3600 {
		return errors.New("a video lasts at most one hour")
	}
	return nil
}

func hexColor(s string) ([3]int, error) {
	t := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(t) != 6 {
		return [3]int{}, fmt.Errorf("colour %q is not #RRGGBB", s)
	}
	v, err := strconv.ParseUint(t, 16, 32)
	if err != nil {
		return [3]int{}, fmt.Errorf("colour %q is not #RRGGBB", s)
	}
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}, nil
}

// assColor writes a colour the way ASS does: &HAABBGGRR, alpha 0 opaque.
func assColor(s string, alpha int) string {
	c, _ := hexColor(s)
	return fmt.Sprintf("&H%02X%02X%02X%02X", alpha, c[2], c[1], c[0])
}

// inlineColor writes a colour for an override tag: &HBBGGRR&.
func inlineColor(s string) string {
	c, _ := hexColor(s)
	return fmt.Sprintf("&H%02X%02X%02X&", c[2], c[1], c[0])
}

func assTime(t float64) string {
	if t < 0 {
		t = 0
	}
	cs := int(math.Round(t * 100))
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

// assText keeps a text from being read as ASS override codes.
func assText(s string) string {
	r := strings.NewReplacer("\\", "⧵", "{", "(", "}", ")", "\r", "", "\n", "\\N")
	return r.Replace(strings.TrimSpace(s))
}

// ASS returns the subtitle file with every text of the video.
func (p Plan) ASS() string {
	h := float64(p.Height)
	px := func(f float64) int { return int(math.Round(h * f)) }
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n", p.Width, p.Height)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	text, black, panel := assColor(p.TextColor, 0), assColor("#000000", 0), assColor("#000000", 0x50)
	margin := px(0.045)
	style := func(name string, size, border, outline, shadow, align, marginV int, back string) {
		fmt.Fprintf(&b, "Style: %s,%s,%d,%s,%s,%s,%s,0,0,0,0,100,100,0,0,%d,%d,%d,%d,%d,%d,%d,1\n",
			name, FontName, size, text, text, black, back, border, outline, shadow, align, margin, margin, marginV)
	}
	capScale := p.CaptionScale
	if capScale <= 0 {
		capScale = 1
	}
	style("Caption", int(math.Round(float64(px(0.047))*capScale)), 1, int(math.Round(float64(px(0.0045))*capScale)), px(0.002), 2, px(0.2), black)
	style("Header", px(0.026), 1, px(0.003), 0, 8, px(0.05), black)
	for _, sz := range []struct {
		name string
		f    float64
	}{{"S", 0.03}, {"M", 0.042}, {"L", 0.06}} {
		style("Box"+sz.name, px(sz.f), 3, px(0.012), 0, 5, 0, panel)
		style("Plain"+sz.name, px(sz.f), 1, px(0.0045), px(0.002), 5, 0, black)
	}
	b.WriteString("\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	starts, lengths, total := p.Lengths()
	ev := func(layer int, from, to float64, st, txt string) {
		if to-from < 0.01 || txt == "" {
			return
		}
		fmt.Fprintf(&b, "Dialogue: %d,%s,%s,%s,,0,0,0,,%s\n", layer, assTime(from), assTime(to), st, txt)
	}
	if hd := assText(p.Header); hd != "" {
		ev(3, 0, total, "Header", hd)
	}
	hl := "{\\c" + inlineColor(p.HighlightColor) + "}"
	reset := "{\\c" + inlineColor(p.TextColor) + "}"
	for _, t := range p.Texts {
		end := t.End
		if end <= t.Start || end > total {
			end = total
		}
		p.overlay(&b, ev, t.Overlay, t.Start, end-t.Start, hl)
	}
	for i, s := range p.Scenes {
		start, length := starts[i], lengths[i]
		for _, o := range s.Overlays {
			p.overlay(&b, ev, o, start, length, hl)
		}
		if !p.Captions || s.Caption == "" {
			continue
		}
		speak := s.Duration
		if speak <= 0 || s.Audio == "" {
			speak = length
		}
		words := strings.Fields(s.Caption)
		at := captionTimes(words, s.Words, speak)
		for k := range at {
			at[k] = math.Min(at[k], length)
		}
		for g, end := 0, 0; g < len(words); g = end {
			end = min(g+p.Words, len(words))
			if p.Phrases {
				for j := g; j < end; j++ {
					if strings.ContainsAny(words[j][len(words[j])-1:], ".,!?:;") {
						end = j + 1
						break
					}
				}
			}
			for k := g; k < end; k++ {
				var line []string
				for j := g; j < end; j++ {
					w := words[j]
					if p.Phrases {
						w = strings.TrimRight(w, ".,;:")
					}
					w = assText(p.caseOf(w))
					if j == k {
						w = hl + w + reset
					}
					line = append(line, w)
				}
				pop := ""
				if k == g {
					pop = "{\\fscx112\\fscy112\\t(0,90,\\fscx100\\fscy100)}"
				}
				if p.Phrases { // shrink a long caption to one line instead of wrapping it
					size := float64(px(0.047)) * capScale
					avail := float64(p.Width) - 2*float64(margin) - 2*float64(px(0.0045))*capScale
					raw := make([]string, end-g)
					for j := g; j < end; j++ {
						raw[j-g] = p.caseOf(strings.TrimRight(words[j], ".,;:"))
					}
					if wd := textWidth(strings.Join(raw, " "), size); wd > avail {
						f := int(100 * avail / wd)
						if k == g {
							pop = fmt.Sprintf("{\\fscx%d\\fscy%d\\t(0,90,\\fscx%d\\fscy%d)}", f*112/100, f*112/100, f, f)
						} else {
							pop = fmt.Sprintf("{\\fscx%d\\fscy%d}", f, f)
						}
					}
				}
				from, to := start+at[k], start+at[k+1]
				if k == 0 {
					from = start
				}
				if end == len(words) && k == end-1 {
					to = start + length // the last words stay until the scene ends
				}
				ev(2, from, to, "Caption", pop+strings.Join(line, " "))
			}
		}
	}
	return b.String()
}

func (p Plan) caseOf(s string) string {
	if p.Upper {
		return strings.ToUpper(s)
	}
	return s
}

// captionTimes returns when each caption word starts, in seconds from the
// start of its scene, plus the end of the speech as a last entry. With timed
// words it follows them: one to one when the caption has the same number of
// words, otherwise by the position of each caption word in the text, mapped
// onto the timed words by their letters. Without them, the speaking time is
// shared out by the words' lengths.
func captionTimes(words []string, timed []Word, speak float64) []float64 {
	at := make([]float64, len(words)+1)
	clean := timed[:0:0]
	for _, w := range timed {
		if w.End >= w.Start && w.Start >= 0 {
			clean = append(clean, w)
		}
	}
	if len(clean) == 0 {
		sum := 0.0
		for _, w := range words {
			sum += float64(utf8.RuneCountInString(w)) + 1
		}
		t := 0.0
		for k, w := range words {
			at[k] = t
			t += speak * (float64(utf8.RuneCountInString(w)) + 1) / sum
		}
		at[len(words)] = speak
		return at
	}
	last := clean[len(clean)-1].End
	if len(clean) == len(words) {
		for k, w := range clean {
			at[k] = w.Start
		}
		at[len(words)] = last
		return monotonic(at)
	}
	// Character positions of both texts, from 0 to 1.
	pos := func(ws []string) []float64 {
		out := make([]float64, len(ws)+1)
		for k, w := range ws {
			out[k+1] = out[k] + float64(utf8.RuneCountInString(w)) + 1
		}
		for k := range out {
			out[k] /= out[len(ws)]
		}
		return out
	}
	texts := make([]string, len(clean))
	for k, w := range clean {
		texts[k] = w.Text
	}
	cp, tp := pos(words), pos(texts)
	for k := range words {
		x := cp[k]
		j := 0
		for j+1 < len(clean) && tp[j+1] <= x {
			j++
		}
		frac := 0.0
		if d := tp[j+1] - tp[j]; d > 0 {
			frac = math.Min((x-tp[j])/d, 1)
		}
		at[k] = clean[j].Start + frac*(clean[j].End-clean[j].Start)
	}
	at[len(words)] = last
	return monotonic(at)
}

// monotonic keeps times from going backwards.
func monotonic(at []float64) []float64 {
	for k := 1; k < len(at); k++ {
		at[k] = math.Max(at[k], at[k-1])
	}
	return at
}

func (p Plan) overlay(b *strings.Builder, ev func(int, float64, float64, string, string), o Overlay, start, length float64, hl string) {
	var lines []string
	for _, l := range o.Lines {
		for _, part := range strings.Split(l, "\n") {
			if t := assText(part); t != "" {
				lines = append(lines, t)
			}
		}
	}
	if len(lines) == 0 {
		return
	}
	st := "Box"
	if o.Style == "plain" {
		st = "Plain"
	}
	switch o.Size {
	case "small":
		st += "S"
	case "large":
		st += "L"
	default:
		st += "M"
	}
	h := float64(p.Height)
	y := h * 0.5
	switch o.Position {
	case "top":
		y = h * 0.2
	case "bottom":
		y = h * 0.62
	}
	pos := fmt.Sprintf("{\\an5\\pos(%d,%d)}", p.Width/2, int(y))
	pop := "{\\fad(120,0)\\fscx80\\fscy80\\t(0,160,\\fscx100\\fscy100)}"
	stages := 1
	if o.Reveal {
		stages = len(lines)
	}
	for k := 0; k < stages; k++ {
		shown := lines
		if o.Reveal {
			shown = lines[:k+1]
		}
		out := make([]string, len(shown))
		copy(out, shown)
		if o.HighlightLast && len(shown) == len(lines) {
			out[len(out)-1] = hl + out[len(out)-1]
		}
		from := start + length*float64(k)/float64(stages)*0.8
		to := start + length
		if k < stages-1 {
			to = start + length*float64(k+1)/float64(stages)*0.8
		}
		anim := ""
		if k == 0 {
			anim = pop
		}
		ev(1, from, to, st, pos+anim+strings.Join(out, "\\N"))
	}
}

// Args returns ffmpeg's arguments for the plan (after Check).
func (p Plan) Args() []string {
	starts, lengths, total := p.Lengths()
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	w, h := p.Width, p.Height
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	var filters []string
	in := 0
	vids, auds := make([]string, len(p.Scenes)), make([]string, len(p.Scenes))
	bg := "0x" + strings.TrimPrefix(p.Background, "#")
	if p.Frames != "" {
		args = append(args, "-framerate", strconv.Itoa(p.FPS), "-start_number", "0", "-i", p.Frames)
		filters = append(filters, fmt.Sprintf("[%d:v]setsar=1,fps=%d,format=yuv420p,tpad=stop_mode=clone:stop_duration=%s,trim=duration=%s,setpts=PTS-STARTPTS[vcat]", in, p.FPS, f(total), f(total)))
		in++
	}
	for i, s := range p.Scenes {
		d := lengths[i]
		frames := int(math.Ceil(d * float64(p.FPS)))
		if p.Frames != "" {
			// the picture comes from the frames
		} else if s.Image != "" {
			args = append(args, "-loop", "1", "-framerate", strconv.Itoa(p.FPS), "-t", f(d), "-i", s.Image)
			cover := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", w, h, w, h)
			if p.Motion {
				// Zoom in from a larger copy so the slow movement stays smooth.
				cover = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='1+0.12*on/%d':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=1:s=%dx%d:fps=%d",
					w*3/2, h*3/2, w*3/2, h*3/2, max(frames, 1), w, h, p.FPS)
			}
			filters = append(filters, fmt.Sprintf("[%d:v]%s,setsar=1,fps=%d,format=yuv420p,trim=duration=%s,setpts=PTS-STARTPTS[v%d]", in, cover, p.FPS, f(d), i))
		} else {
			args = append(args, "-f", "lavfi", "-t", f(d), "-i", fmt.Sprintf("color=c=%s:s=%dx%d:r=%d", bg, w, h, p.FPS))
			filters = append(filters, fmt.Sprintf("[%d:v]setsar=1,format=yuv420p,trim=duration=%s,setpts=PTS-STARTPTS[v%d]", in, f(d), i))
		}
		if p.Frames == "" {
			in++
		}
		vids[i] = fmt.Sprintf("[v%d]", i)
		if s.Audio != "" {
			args = append(args, "-i", s.Audio)
			filters = append(filters, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,apad,atrim=0:%s,asetpts=N/SR/TB[a%d]", in, f(d), i))
			in++
		} else {
			filters = append(filters, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=0:%s,aformat=sample_fmts=fltp,asetpts=N/SR/TB[a%d]", f(d), i))
		}
		auds[i] = fmt.Sprintf("[a%d]", i)
	}
	n := len(p.Scenes)
	if p.Frames == "" {
		filters = append(filters, strings.Join(vids, "")+fmt.Sprintf("concat=n=%d:v=1:a=0[vcat]", n))
	}
	filters = append(filters, strings.Join(auds, "")+fmt.Sprintf("concat=n=%d:v=0:a=1[voice]", n))
	video := "[vcat]"
	if p.SubtitlesFile != "" {
		filters = append(filters, fmt.Sprintf("[vcat]subtitles=filename=%s:fontsdir=%s[vout]", p.SubtitlesFile, p.FontsDir))
		video = "[vout]"
	}
	mix := []string{"[voice]"}
	if p.Music != "" {
		args = append(args, "-stream_loop", "-1", "-i", p.Music)
		filters = append(filters, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=0:%s,volume=%s,afade=t=out:st=%s:d=1.5[music]",
			in, f(total), f(p.MusicVolume), f(math.Max(total-1.5, 0))))
		mix = append(mix, "[music]")
		in++
	}
	if p.Transition != "" && n > 1 {
		args = append(args, "-i", p.Transition)
		var outs []string
		for i := 1; i < n; i++ {
			outs = append(outs, fmt.Sprintf("[t%d]", i))
		}
		filters = append(filters, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,asplit=%d%s", in, n-1, strings.Join(outs, "")))
		for i := 1; i < n; i++ {
			ms := int(math.Round(starts[i] * 1000))
			filters = append(filters, fmt.Sprintf("[t%d]adelay=%d|%d,volume=0.6[td%d]", i, ms, ms, i))
			mix = append(mix, fmt.Sprintf("[td%d]", i))
		}
		in++
	}
	for k, sd := range p.Sounds {
		vol := sd.Volume
		if vol <= 0 {
			vol = 1
		}
		ms := int(math.Round(sd.At * 1000))
		args = append(args, "-i", sd.File)
		filters = append(filters, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,volume=%s,adelay=%d|%d[s%d]", in, f(math.Min(vol, 4)), ms, ms, k))
		mix = append(mix, fmt.Sprintf("[s%d]", k))
		in++
	}
	audio := "[voice]"
	if len(mix) > 1 {
		filters = append(filters, strings.Join(mix, "")+fmt.Sprintf("amix=inputs=%d:duration=first:dropout_transition=0:normalize=0,alimiter=limit=0.95[aout]", len(mix)))
		audio = "[aout]"
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"),
		"-map", video, "-map", audio,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p", "-r", strconv.Itoa(p.FPS),
		"-c:a", "aac", "-b:a", "160k", "-t", f(total), "-movflags", "+faststart", p.Output)
	return args
}

var (
	fontOnce sync.Once
	fontFace *sfnt.Font
)

// textWidth estimates how wide a line of Font is drawn by libass at an
// ASS font size, which counts the font's ascent plus descent, not its em.
func textWidth(s string, size float64) float64 {
	fontOnce.Do(func() { fontFace, _ = sfnt.Parse(Font) })
	if fontFace == nil {
		return 0
	}
	var buf sfnt.Buffer
	upm := fixed.Int26_6(fontFace.UnitsPerEm()) << 6
	m, err := fontFace.Metrics(&buf, upm, font.HintingNone)
	if err != nil || m.Ascent+m.Descent <= 0 {
		return 0
	}
	w := fixed.Int26_6(0)
	prev := sfnt.GlyphIndex(0)
	for i, r := range s {
		g, err := fontFace.GlyphIndex(&buf, r)
		if err != nil {
			continue
		}
		if i > 0 {
			if k, err := fontFace.Kern(&buf, prev, g, upm, font.HintingNone); err == nil {
				w += k
			}
		}
		if a, err := fontFace.GlyphAdvance(&buf, g, upm, font.HintingNone); err == nil {
			w += a
		}
		prev = g
	}
	// libass sizes by the OS/2 "win" ascent plus descent, about 1.13 times
	// the hhea height sfnt reports for this typeface.
	return float64(w) / float64(m.Ascent+m.Descent) * size / 1.13
}
