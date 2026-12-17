package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // picture formats for backgrounds and props
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/media/align"
	"capivaraflow/internal/media/compose"
	"capivaraflow/internal/media/puppet"
	"capivaraflow/internal/nodes"
)

func animateNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "media.animate", DisplayName: "Animate characters", Category: "ai", Icon: "drama", Risk: nodes.RiskWrite, Check: true,
		Description: "Draws flat 2D characters that talk, move and change poses over backgrounds, timed by the speech, into an MP4 video kept in a volume.",
		Params: []nodes.ParamSpec{
			{Name: "mode", Label: "What to do", Type: nodes.TOptions, Default: "render", NoExpr: true, Options: []nodes.Option{
				{Value: "render", Label: "Make the video"}, {Value: "describe", Label: "List what each character can do"}}},
			{Name: "cast", Label: "Characters", Type: nodes.TJSON, Required: true,
				Description: `Names to drawing files in the volume, e.g. {"host":"characters/host.yaml"}. The drawing format is in docs/animation.md.`},
			{Name: "scenes", Label: "Scenes", Type: nodes.TJSON, ShowIf: map[string][]string{"mode": {"render"}},
				Description: `A list of {"at","background","actors","shots","beats","props","texts"}; times are seconds or {"word": n}.`},
			{Name: "audio", Label: "Audio", Type: nodes.TString, Default: "{{ $json.audio }}", ShowIf: map[string][]string{"mode": {"render"}},
				Description: "The spoken audio (a WAV from Text to speech or a path in the volume); the video lasts as long as it plus the tail."},
			{Name: "words", Label: "Word timings", Type: nodes.TJSON, Default: "{{ $json.timing }}", ShowIf: map[string][]string{"mode": {"render"}},
				Description: `From Time the speech: {"words":[...],"duration"} or the list of {"text","start","end"}. They time captions, lip sync and {"word": n}.`},
			{Name: "text", Label: "Spoken text", Type: nodes.TString, Multiline: true, ShowIf: map[string][]string{"mode": {"render"}},
				Description: "Without word timings, this text is timed against the audio here."},
			{Name: "language", Label: "Spoken language", Type: nodes.TOptions, Default: "pt", Options: []nodes.Option{
				{Value: "pt", Label: "Portuguese"}, {Value: "es", Label: "Spanish"}, {Value: "en", Label: "English"}},
				ShowIf: map[string][]string{"mode": {"render"}}, Description: "How words turn into mouth shapes."},
			{Name: "duration", Label: "Length (seconds)", Type: nodes.TNumber, ShowIf: map[string][]string{"mode": {"render"}},
				Description: "Without audio, or to make the video longer than the audio."},
			{Name: "tail", Label: "Time after the speech (seconds)", Type: nodes.TNumber, Default: 0.8, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "sounds", Label: "Sound effects", Type: nodes.TJSON, ShowIf: map[string][]string{"mode": {"render"}},
				Description: `A list of {"at","file","volume"}: short audio files in the volume played at a time.`},
			{Name: "format", Label: "Format", Type: nodes.TOptions, Default: "portrait", NoExpr: true, ShowIf: map[string][]string{"mode": {"render"}}, Options: []nodes.Option{
				{Value: "portrait", Label: "Portrait 1080×1920"}, {Value: "landscape", Label: "Landscape 1920×1080"}, {Value: "square", Label: "Square 1080×1080"}}},
			{Name: "fps", Label: "Frames per second", Type: nodes.TNumber, Default: 30, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "captions", Label: "Show captions", Type: nodes.TBoolean, Default: true, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "captionWords", Label: "Words per caption", Type: nodes.TNumber, Default: 3, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "captionSize", Label: "Caption size", Type: nodes.TOptions, Default: "large", ShowIf: map[string][]string{"mode": {"render"}}, Options: []nodes.Option{
				{Value: "medium", Label: "Medium"}, {Value: "large", Label: "Large"}}},
			{Name: "capitals", Label: "Captions in capitals", Type: nodes.TBoolean, Default: true, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "highlightColor", Label: "Highlight colour", Type: nodes.TString, Default: "#FFD400", ShowIf: map[string][]string{"mode": {"render"}},
				Description: "The word being spoken and highlighted lines."},
			{Name: "header", Label: "Fixed text at the top", Type: nodes.TString, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "music", Label: "Background music", Type: nodes.TString, ShowIf: map[string][]string{"mode": {"render"}},
				Description: "An audio file in the volume, looped under the voice."},
			{Name: "musicVolume", Label: "Music volume", Type: nodes.TNumber, Default: 0.15, ShowIf: map[string][]string{"mode": {"render"}}, Description: "From 0 to 1."},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "media",
				Description: "Where the drawings, pictures and sounds are read from and the video is saved."},
			{Name: "output", Label: "Video path in the volume", Type: nodes.TString, Placeholder: "videos/final.mp4", ShowIf: map[string][]string{"mode": {"render"}},
				Description: "Empty names it after the execution."},
			{Name: "workers", Label: "Drawing threads", Type: nodes.TNumber, ShowIf: map[string][]string{"mode": {"render"}},
				Description: "How many frames are drawn at once; empty uses every processor (at most 8)."},
			{Name: "memoryMB", Label: "Memory (MB)", Type: nodes.TNumber, Default: 2048, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "timeout", Label: "Time limit (minutes)", Type: nodes.TNumber, Default: 30, ShowIf: map[string][]string{"mode": {"render"}}},
			{Name: "field", Label: "Output field", Type: nodes.TString, Default: "video", NoExpr: true},
		},
		AgentHints: `Animates flat 2D characters drawn as files (YAML or JSON in the volume; format in docs/animation.md: parts in a tree, channels, poses, expressions, mouth shapes) over backgrounds, in Go, then encodes with ffmpeg in a container (like media.video). One video per item. ` +
			`First learn what the characters can do: run it with mode "describe" (or a check run), which returns {"cast":{name:{"poses","expressions","channels","variants","visemes","signals","size"}}}; plan beats only with those names. ` +
			`Typical chain: media.speech → media.align (writes "timing") → media.animate (audio "{{ $json.audio }}", words "{{ $json.timing }}"). ` +
			`scenes: [{"at": 0 | {"word": n, "offset": s} (word n counted from 0), ` +
			`"background": [{"color":"#hex"} | {"image": path} | {"drawing": path} | {"shapes": [...]}, each with "depth" 0..1 (0 still, 1 moves with the actors; parallax)], ` +
			`"actors": [{"name": cast name, "x","y" (feet, in the 1080×1920 frame), "scale", "flip", "pose", "expression"}], ` +
			`"shots": [{"at","x","y","zoom","push" (slow push, default 0.04),"punch" (cut punch-in, default 0.06),"ease" (seconds to glide from the last shot instead of a cut)}], ` +
			`"beats": [{"at","actor" (optional with one actor),"pose","expression","look":[x,y],"turn","set":{channel:value},"speaks":true|false}] (eased; a pose change clears look/turn/set), ` +
			`"props": [{"at","until","drawing"|"image"|"shapes","x","y","to":[x,y],"scale","spin","depth","pop" (default true)}], ` +
			`"texts": [{"at","until","lines":[...],"position":"top|center|bottom","style":"box|plain","size","reveal","highlightLast"}]}]. ` +
			`Breathing, sway, blinks, a nod at word starts, lip sync and gestures come from the drawing's formulas over the signals (time, talk, nod, breath, sway, blink, squash). ` +
			`sounds: [{"at","file","volume"}]. Captions follow the word timings. Output under "field" (default "video"): {"volume","path","fileName","mimeType","size","duration","frames"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		field, _ := c.String("field", 0)
		if field == "" {
			field = "video"
		}
		out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
			res := domain.Item{}
			for k, v := range it {
				res[k] = v
			}
			v, err := animate(c, i)
			if err != nil {
				return nil, err
			}
			if mode, _ := c.String("mode", i); mode == "describe" {
				for k, x := range v {
					res[k] = x
				}
			} else {
				res[field] = v
				if c.Check() { // the plan reads these on the item itself
					res["name"] = fmt.Sprintf("%s/%s", v["volume"], v["path"])
					res["changed"], res["action"], res["detail"] = true, v["action"], v["detail"]
				}
			}
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// volumeLoader reads drawings and pictures from the step's volume, once each.
type volumeLoader struct {
	c        nodes.Context
	volume   string
	drawings map[string]*puppet.Drawing
	pictures map[string]image.Image
}

func (l *volumeLoader) Drawing(p string) (*puppet.Drawing, error) {
	if d := l.drawings[p]; d != nil {
		return d, nil
	}
	b, _, err := readMediaFile(l.c, p, l.volume)
	if err != nil {
		return nil, err
	}
	d, err := puppet.Parse(b)
	if err != nil {
		return nil, err
	}
	l.drawings[p] = d
	return d, nil
}

func (l *volumeLoader) Picture(p string) (image.Image, error) {
	if im := l.pictures[p]; im != nil {
		return im, nil
	}
	b, _, err := readMediaFile(l.c, p, l.volume)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("not a PNG, JPEG, GIF or WebP picture")
	}
	if cfg.Width*cfg.Height > 40_000_000 {
		return nil, fmt.Errorf("the picture is %d×%d; at most 40 megapixels", cfg.Width, cfg.Height)
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	l.pictures[p] = im
	return im, nil
}

// jsonParam reads a JSON parameter that may arrive as text.
func jsonParam(c nodes.Context, name string, i int) (any, error) {
	v, err := c.Param(name, i)
	if err != nil {
		return nil, err
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, nil
		}
		var x any
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			return nil, fmt.Errorf("%s: not JSON: %w", name, err)
		}
		return x, nil
	}
	return v, nil
}

func animate(c nodes.Context, i int) (map[string]any, error) {
	volume, _ := c.String("volume", i)
	if strings.TrimSpace(volume) == "" {
		return nil, errors.New("set the volume the drawings are in and the video is saved to")
	}
	mode, _ := c.String("mode", i)
	ld := &volumeLoader{c: c, volume: volume, drawings: map[string]*puppet.Drawing{}, pictures: map[string]image.Image{}}
	castRaw, err := jsonParam(c, "cast", i)
	if err != nil {
		return nil, err
	}
	castMap, ok := castRaw.(map[string]any)
	if !ok || len(castMap) == 0 {
		return nil, errors.New(`cast: give the characters as {"name": "path/to/drawing.yaml"}`)
	}
	cast := map[string]*puppet.Drawing{}
	for name, pv := range castMap {
		p, _ := pv.(string)
		if p == "" {
			return nil, fmt.Errorf("cast %q: give the path of its drawing file in the volume", name)
		}
		d, err := ld.Drawing(p)
		if err != nil {
			return nil, fmt.Errorf("cast %q (%s): %w", name, p, err)
		}
		cast[name] = d
	}
	info := puppet.Describe(cast)
	if mode == "describe" {
		return map[string]any{"cast": info}, nil
	}

	fps, _ := c.Number("fps", i)
	if fps <= 0 {
		fps = 30
	}
	if fps > 60 {
		return nil, errors.New("at most 60 frames per second")
	}
	format, _ := c.String("format", i)
	w, h := 1080, 1920
	switch format {
	case "landscape":
		w, h = 1920, 1080
	case "square":
		w, h = 1080, 1080
	}
	lang, _ := c.String("language", i)
	in := &mediaInput{c: c, volume: volume, files: map[string][]byte{}}

	// Speech: audio, loudness and word timings.
	audio, err := c.Param("audio", i)
	if err != nil {
		return nil, err
	}
	if s, ok := audio.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
		var ref map[string]any
		if json.Unmarshal([]byte(s), &ref) == nil {
			audio = ref
		}
	}
	var pcm []float32
	var rate int
	voice := ""
	if s, ok := audio.(string); !(ok && strings.TrimSpace(s) == "") && audio != nil {
		b, _, err := readMediaFile(c, audio, volume)
		if err != nil {
			return nil, fmt.Errorf("audio: %w", err)
		}
		if pcm, rate, err = align.ReadWAV(b); err != nil {
			return nil, fmt.Errorf("audio: %w (give the WAV from Text to speech)", err)
		}
		if voice, err = in.place(audio, "audio"); err != nil {
			return nil, err
		}
	}
	wordsRaw, err := c.Param("words", i)
	if err != nil {
		return nil, err
	}
	cw, err := parseWords(wordsRaw)
	if err != nil {
		return nil, err
	}
	words := make([]puppet.Word, len(cw))
	for k, x := range cw {
		words[k] = puppet.Word{Text: x.Text, Start: x.Start, End: x.End}
	}
	if len(words) == 0 {
		if text, _ := c.String("text", i); strings.TrimSpace(text) != "" {
			if rate == 0 {
				return nil, errors.New("timing the text needs the audio; give the audio or word timings")
			}
			words = align.Words(pcm, rate, text, lang)
		}
	}
	duration, _ := c.Number("duration", i)
	if rate > 0 {
		tail, err := c.Number("tail", i)
		if err != nil {
			tail = 0.8
		}
		duration = max(duration, float64(len(pcm))/float64(rate)+max(tail, 0))
	}
	if duration <= 0 {
		return nil, errors.New("the video's length is unknown: give the audio, or a length in seconds")
	}
	if duration > 1800 {
		return nil, errors.New("an animation lasts at most 30 minutes")
	}
	var loud []float64
	if rate > 0 {
		loud = align.Loudness(pcm, rate, int(fps))
	}
	scenes, err := jsonParam(c, "scenes", i)
	if err != nil {
		return nil, err
	}
	sounds, err := jsonParam(c, "sounds", i)
	if err != nil {
		return nil, err
	}
	movie, err := puppet.NewMovie(puppet.Options{Width: w, Height: h, FPS: int(fps), Duration: duration, Words: words,
		Loudness: loud, Language: lang, Cast: cast}, scenes, sounds, ld)
	if err != nil {
		return nil, err
	}

	output, _ := c.String("output", i)
	if strings.TrimSpace(output) == "" {
		output = fmt.Sprintf("videos/%s-%d.mp4", c.ExecutionID(), i)
	}
	rel, err := cleanVolumePath(output)
	if err != nil {
		return nil, err
	}
	captions, err := c.Bool("captions", i)
	if err != nil {
		captions = true
	}
	capitals, err := c.Bool("capitals", i)
	if err != nil {
		capitals = true
	}
	perCaption, _ := c.Number("captionWords", i)
	capScale := 1.4
	if size, _ := c.String("captionSize", i); size == "medium" {
		capScale = 1
	}
	hl, _ := c.String("highlightColor", i)
	header, _ := c.String("header", i)
	musicVol, _ := c.Number("musicVolume", i)
	tmpRel := fmt.Sprintf(".animate-%s-%d", c.ExecutionID(), i)
	p := compose.Plan{Width: w, Height: h, FPS: int(fps), Header: header, Captions: captions, Words: int(perCaption), Upper: capitals, Phrases: true, CaptionScale: capScale,
		HighlightColor: hl, MusicVolume: musicVol, SubtitlesFile: workDir + "/subs.ass", FontsDir: workDir + "/fonts",
		Output: volMount + "/" + rel, Frames: volMount + "/" + tmpRel + "/%05d.jpg", Texts: movie.Texts}
	scene := compose.Scene{Audio: voice, Duration: duration}
	var spoken []string
	for _, x := range words {
		scene.Words = append(scene.Words, compose.Word{Text: x.Text, Start: x.Start, End: x.End})
		spoken = append(spoken, x.Text)
	}
	scene.Caption = strings.Join(spoken, " ")
	p.Scenes = []compose.Scene{scene}
	music, _ := c.String("music", i)
	if p.Music, err = in.place(music, "music"); err != nil {
		return nil, err
	}
	for k, cue := range movie.Sounds {
		f, err := in.place(cue.File, fmt.Sprintf("sounds[%d]", k))
		if err != nil {
			return nil, err
		}
		if f == "" {
			return nil, fmt.Errorf("sounds[%d]: file is empty", k)
		}
		p.Sounds = append(p.Sounds, compose.Sound{At: cue.At, File: f, Volume: cue.Volume})
	}
	if err := p.Check(); err != nil {
		return nil, err
	}
	if c.Check() {
		return map[string]any{"volume": volume, "path": rel, "changed": true, "action": "render", "duration": duration,
			"frames": movie.Frames, "scenes": len(movie.Scenes), "cast": info,
			"detail": fmt.Sprintf("%d frames, %.1f s, %d scenes", movie.Frames, duration, len(movie.Scenes))}, nil
	}

	dir, err := volumeDir(c, volume)
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(dir, tmpRel)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	workers, _ := c.Number("workers", i)
	n := int(workers)
	if n <= 0 {
		n = min(runtime.NumCPU(), 8)
	}
	n = max(1, min(n, 32))
	c.Log("drawing %d frames with %d threads", movie.Frames, n)
	started := time.Now()
	if err := drawFrames(c.Ctx(), movie, tmp, n, func(done int) {
		c.Log("drawn %d of %d frames", done, movie.Frames)
	}); err != nil {
		return nil, err
	}
	drawTime := time.Since(started)
	c.Log("frames drawn in %s (%.0f ms per frame)", drawTime.Round(time.Millisecond), float64(drawTime.Milliseconds())/float64(max(movie.Frames, 1)))
	in.files[p.SubtitlesFile] = []byte(p.ASS())
	in.files[p.FontsDir+"/font.ttf"] = compose.Font
	ref, err := runFFmpeg(c, i, volume, rel, p.Args(), in.files)
	if err != nil {
		return nil, err
	}
	c.Audit("media.animate.render", volume+"/"+rel, map[string]any{"frames": movie.Frames, "seconds": duration, "scenes": len(movie.Scenes)})
	ref["duration"] = duration
	ref["frames"] = movie.Frames
	return ref, nil
}

// drawFrames draws every frame of the movie as a numbered JPEG in dir,
// with n goroutines.
func drawFrames(ctx context.Context, m *puppet.Movie, dir string, n int, progress func(int)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan int)
	var done atomic.Int64
	var once sync.Once
	var firstErr error
	fail := func(err error) {
		once.Do(func() { firstErr = err; cancel() })
	}
	var wg sync.WaitGroup
	step := max(m.Frames/10, 1)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cv := puppet.NewCanvas(m.Width, m.Height)
			for f := range jobs {
				m.Frame(cv, f)
				fh, err := os.Create(filepath.Join(dir, fmt.Sprintf("%05d.jpg", f)))
				if err != nil {
					fail(err)
					continue
				}
				err = jpeg.Encode(fh, cv.Img, &jpeg.Options{Quality: 92})
				if cerr := fh.Close(); err == nil {
					err = cerr
				}
				if err != nil {
					fail(err)
					continue
				}
				if d := done.Add(1); d%int64(step) == 0 && progress != nil {
					progress(int(d))
				}
			}
		}()
	}
feed:
	for f := 0; f < m.Frames; f++ {
		select {
		case jobs <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}
