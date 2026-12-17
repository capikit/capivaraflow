package native

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/media/compose"
	"capivaraflow/internal/nodes"
)

// FFmpegImage renders videos: a static ffmpeg build with libass and x264.
const FFmpegImage = "docker.io/mwader/static-ffmpeg:9.1"

const (
	workDir  = "/work"
	volMount = "/work/vol"
)

func videoNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "media.video", DisplayName: "Make a video", Category: "ai", Icon: "clapperboard", Risk: nodes.RiskWrite,
		Description: "Puts pictures, spoken audio, captions and texts together into an MP4 video kept in a volume.",
		Params: []nodes.ParamSpec{
			{Name: "source", Label: "Scenes from", Type: nodes.TOptions, Default: "items", NoExpr: true, Options: []nodes.Option{
				{Value: "items", Label: "Each input item is a scene (one video)"}, {Value: "list", Label: "A list of scenes per item (a video per item)"}}},
			{Name: "scenes", Label: "Scenes", Type: nodes.TJSON, Default: "{{ $json.scenes }}", ShowIf: map[string][]string{"source": {"list"}},
				Description: `A list of {"image","audio","caption","duration","overlays","words"}; "words" are the word timings from Time the speech.`},
			{Name: "image", Label: "Picture", Type: nodes.TString, Default: "{{ $json.image }}", ShowIf: map[string][]string{"source": {"items"}},
				Description: "A picture from Create a picture, a path in the volume, or empty for a plain background."},
			{Name: "audio", Label: "Audio", Type: nodes.TString, Default: "{{ $json.audio }}", ShowIf: map[string][]string{"source": {"items"}},
				Description: "Audio from Text to speech or a path in the volume; the scene lasts as long as it."},
			{Name: "caption", Label: "Captions text", Type: nodes.TString, Multiline: true, ShowIf: map[string][]string{"source": {"items"}},
				Description: "What is said in the scene, shown as captions."},
			{Name: "timing", Label: "Word timings", Type: nodes.TJSON, Default: "{{ $json.timing }}", ShowIf: map[string][]string{"source": {"items"}},
				Description: "From Time the speech: times the captions to the voice. Empty estimates them from the words' lengths."},
			{Name: "duration", Label: "Scene length (seconds)", Type: nodes.TNumber, ShowIf: map[string][]string{"source": {"items"}},
				Description: "For a scene without audio."},
			{Name: "overlays", Label: "Texts on screen", Type: nodes.TJSON, ShowIf: map[string][]string{"source": {"items"}},
				Description: `A list of {"lines":[...],"position":"top|center|bottom","style":"box|plain","size":"small|medium|large","reveal":true,"highlightLast":true}.`},
			{Name: "format", Label: "Format", Type: nodes.TOptions, Default: "portrait", NoExpr: true, Options: []nodes.Option{
				{Value: "portrait", Label: "Portrait 1080×1920"}, {Value: "landscape", Label: "Landscape 1920×1080"}, {Value: "square", Label: "Square 1080×1080"}}},
			{Name: "fps", Label: "Frames per second", Type: nodes.TNumber, Default: 30},
			{Name: "header", Label: "Fixed text at the top", Type: nodes.TString},
			{Name: "captions", Label: "Show captions", Type: nodes.TBoolean, Default: true},
			{Name: "words", Label: "Words per caption", Type: nodes.TNumber, Default: 3},
			{Name: "highlightColor", Label: "Highlight colour", Type: nodes.TString, Default: "#FFD400", Description: "The word being spoken and highlighted lines."},
			{Name: "background", Label: "Background colour", Type: nodes.TString, Default: "#1D2433"},
			{Name: "motion", Label: "Slow zoom on pictures", Type: nodes.TBoolean, Default: true},
			{Name: "gap", Label: "Pause after each scene (seconds)", Type: nodes.TNumber, Default: 0.25},
			{Name: "music", Label: "Background music", Type: nodes.TString, Description: "An audio file in the volume, looped under the voice."},
			{Name: "musicVolume", Label: "Music volume", Type: nodes.TNumber, Default: 0.15, Description: "From 0 to 1."},
			{Name: "transition", Label: "Sound between scenes", Type: nodes.TString, Description: "A short audio file in the volume."},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "media", Description: "Where the video is saved; pictures and audio given as paths are read from it too."},
			{Name: "output", Label: "Video path in the volume", Type: nodes.TString, Placeholder: "videos/final.mp4", Description: "Empty names it after the execution."},
			{Name: "memoryMB", Label: "Memory (MB)", Type: nodes.TNumber, Default: 2048},
			{Name: "timeout", Label: "Time limit (minutes)", Type: nodes.TNumber, Default: 30},
			{Name: "field", Label: "Output field", Type: nodes.TString, Default: "video", NoExpr: true},
		},
		AgentHints: `Renders with ffmpeg in a container of the built-in engine (the image is downloaded once). ` +
			`source "items": every input item is a scene, in order, and one video comes out; typical chain: split the scenes into items → media.speech (audio) → media.image (image) → media.video. ` +
			`source "list": each item holds "scenes" (a list) and gets its own video. A scene lasts as long as its audio plus "gap" (or "duration" without audio). ` +
			`Captions are timed by word timings when a scene has them (media.align after media.speech writes them to "timing", which "items" scenes read by default; a "list" scene takes them as "words"); otherwise they are estimated from the words' lengths. ` +
			`Overlays are texts over the scene: {"lines":["A","B"],"position":"top|center|bottom","style":"box|plain","size":"small|medium|large","reveal":true (lines appear one by one),"highlightLast":true}. ` +
			`Output under "field" (default "video"): {"volume","path","fileName","mimeType","size","duration"}; save "path" in a table column and an app's video block (same volume) plays it.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		source, _ := c.String("source", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "video"
		}
		if source == "list" {
			out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
				raw, err := c.Param("scenes", i)
				if err != nil {
					return nil, err
				}
				list, err := asList(raw)
				if err != nil {
					return nil, fmt.Errorf("scenes: %w", err)
				}
				ref, err := renderVideo(c, i, list)
				if err != nil {
					return nil, err
				}
				res := domain.Item{}
				for k, v := range it {
					res[k] = v
				}
				res[field] = ref
				return []domain.Item{res}, nil
			})
			if err != nil {
				return nil, err
			}
			return nodes.Main(out), nil
		}
		in := c.Input()
		if len(in) == 0 {
			return nil, errors.New("no scenes: the step got no items")
		}
		scenes := make([]any, len(in))
		for i := range in {
			s := map[string]any{}
			for _, k := range []string{"image", "audio", "caption", "duration", "overlays", "timing"} {
				v, err := c.Param(k, i)
				if err != nil {
					return nil, fmt.Errorf("scene %d %s: %w", i+1, k, err)
				}
				s[k] = v
			}
			scenes[i] = s
		}
		ref, err := renderVideo(c, 0, scenes)
		if err != nil {
			return nil, err
		}
		return nodes.Main([]domain.Item{{field: ref, "scenes": len(scenes)}}), nil
	})
}

func asList(v any) ([]any, error) {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, errors.New("empty")
		}
		var out any
		if err := json.Unmarshal([]byte(s), &out); err != nil {
			return nil, fmt.Errorf("not JSON: %w", err)
		}
		v = out
	}
	list, ok := v.([]any)
	if !ok {
		return nil, errors.New("expected a list")
	}
	return list, nil
}

// mediaInput places a picture or audio file for ffmpeg: a reference to the
// step's own volume is read where it is (mounted), anything else is copied
// into the container.
type mediaInput struct {
	c      nodes.Context
	volume string
	files  map[string][]byte
	n      int
}

func (m *mediaInput) place(v any, kind string) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		x = strings.TrimSpace(x)
		if x == "" {
			return "", nil
		}
		if strings.HasPrefix(x, "{") { // a reference that went through a text field
			var ref map[string]any
			if json.Unmarshal([]byte(x), &ref) == nil {
				return m.place(ref, kind)
			}
		}
		rel, err := cleanVolumePath(x)
		if err != nil {
			return "", err
		}
		return volMount + "/" + rel, nil
	case map[string]any:
		if vol, _ := x["volume"].(string); (vol == "" || vol == m.volume) && x["data"] == nil {
			p, _ := x["path"].(string)
			return m.place(p, kind)
		}
	}
	b, name, err := readMediaFile(m.c, v, m.volume)
	if err != nil {
		return "", fmt.Errorf("%s: %w", kind, err)
	}
	m.n++
	p := fmt.Sprintf("%s/in/%d%s", workDir, m.n, path.Ext(name))
	m.files[p] = b
	return p, nil
}

// audioLength reads an audio file's length: the duration a Text to speech
// reference carries, or the WAV header of the file itself.
func (m *mediaInput) audioLength(v any) float64 {
	if ref, ok := v.(map[string]any); ok {
		if d, ok := ref["duration"].(float64); ok && d > 0 {
			return d
		}
	}
	if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
		var ref map[string]any
		if json.Unmarshal([]byte(s), &ref) == nil {
			return m.audioLength(ref)
		}
	}
	b, _, err := readMediaFile(m.c, v, m.volume)
	if err != nil {
		return 0
	}
	d, _ := wavDuration(b)
	return d
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		f, _ := jsonValue(x).(float64)
		return f
	}
	return 0
}

// parseWords reads word timings: the output of Time the speech
// ({"words":[...],"duration"}), its list of words alone, or either as JSON
// text. Nothing (or an empty text) means none.
func parseWords(v any) ([]compose.Word, error) {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		var x any
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			return nil, fmt.Errorf("word timings: not JSON: %w", err)
		}
		v = x
	}
	if m, ok := v.(map[string]any); ok {
		v = m["words"]
	}
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, errors.New(`word timings: expected {"words":[{"text","start","end"}]} from Time the speech`)
	}
	out := make([]compose.Word, 0, len(list))
	for k, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("word timings: word %d is not {text, start, end}", k+1)
		}
		w := compose.Word{Start: num(m["start"]), End: num(m["end"])}
		w.Text, _ = m["text"].(string)
		if w.End < w.Start {
			w.End = w.Start
		}
		out = append(out, w)
	}
	return out, nil
}

func parseOverlays(v any) ([]compose.Overlay, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	list, err := asList(v)
	if err != nil {
		if m, ok := v.(map[string]any); ok { // a single overlay
			list = []any{m}
		} else {
			return nil, fmt.Errorf("overlays: %w", err)
		}
	}
	var out []compose.Overlay
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		o := compose.Overlay{}
		o.Position, _ = m["position"].(string)
		o.Style, _ = m["style"].(string)
		o.Size, _ = m["size"].(string)
		o.Reveal, _ = m["reveal"].(bool)
		o.HighlightLast, _ = m["highlightLast"].(bool)
		switch l := m["lines"].(type) {
		case []any:
			for _, s := range l {
				o.Lines = append(o.Lines, fmt.Sprint(s))
			}
		case string:
			o.Lines = append(o.Lines, l)
		}
		if t, ok := m["text"].(string); ok && t != "" {
			o.Lines = append(o.Lines, t)
		}
		if len(o.Lines) > 0 {
			out = append(out, o)
		}
	}
	return out, nil
}

func renderVideo(c nodes.Context, i int, scenes []any) (map[string]any, error) {
	volume, _ := c.String("volume", i)
	if strings.TrimSpace(volume) == "" {
		return nil, errors.New("set the volume to keep the video in")
	}
	output, _ := c.String("output", i)
	if strings.TrimSpace(output) == "" {
		output = fmt.Sprintf("videos/%s-%d.mp4", c.ExecutionID(), i)
	}
	rel, err := cleanVolumePath(output)
	if err != nil {
		return nil, err
	}
	format, _ := c.String("format", i)
	fps, _ := c.Number("fps", i)
	header, _ := c.String("header", i)
	captions, err := c.Bool("captions", i)
	if err != nil {
		captions = true
	}
	words, _ := c.Number("words", i)
	hl, _ := c.String("highlightColor", i)
	bg, _ := c.String("background", i)
	motion, err := c.Bool("motion", i)
	if err != nil {
		motion = true
	}
	gap, err := c.Number("gap", i)
	if err != nil {
		gap = 0.25
	}
	musicVol, _ := c.Number("musicVolume", i)
	p := compose.Plan{FPS: int(fps), Header: header, Captions: captions, Words: int(words), HighlightColor: hl, Background: bg,
		Motion: motion, Gap: gap, MusicVolume: musicVol, SubtitlesFile: workDir + "/subs.ass", FontsDir: workDir + "/fonts",
		Output: volMount + "/" + rel}
	switch format {
	case "landscape":
		p.Width, p.Height = 1920, 1080
	case "square":
		p.Width, p.Height = 1080, 1080
	default:
		p.Width, p.Height = 1080, 1920
	}
	if _, err := volumeDir(c, volume); err != nil {
		return nil, err
	}
	in := &mediaInput{c: c, volume: volume, files: map[string][]byte{}}
	for k, raw := range scenes {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("scene %d is not an object", k+1)
		}
		img, err := in.place(m["image"], fmt.Sprintf("scene %d picture", k+1))
		if err != nil {
			return nil, err
		}
		aud, err := in.place(m["audio"], fmt.Sprintf("scene %d audio", k+1))
		if err != nil {
			return nil, err
		}
		s := compose.Scene{Image: img, Audio: aud, Duration: num(m["duration"])}
		if aud != "" {
			if d := in.audioLength(m["audio"]); d > 0 {
				s.Duration = d
			} else if s.Duration <= 0 {
				return nil, fmt.Errorf("scene %d: the audio's length is unknown (give a WAV file or a duration)", k+1)
			}
		}
		if cap, ok := m["caption"].(string); ok {
			s.Caption = cap
		}
		if s.Overlays, err = parseOverlays(m["overlays"]); err != nil {
			return nil, fmt.Errorf("scene %d %w", k+1, err)
		}
		timing := m["words"]
		if timing == nil {
			timing = m["timing"]
		}
		if s.Words, err = parseWords(timing); err != nil {
			return nil, fmt.Errorf("scene %d %w", k+1, err)
		}
		p.Scenes = append(p.Scenes, s)
	}
	music, _ := c.String("music", i)
	if p.Music, err = in.place(music, "music"); err != nil {
		return nil, err
	}
	transition, _ := c.String("transition", i)
	if p.Transition, err = in.place(transition, "sound between scenes"); err != nil {
		return nil, err
	}
	if err := p.Check(); err != nil {
		return nil, err
	}
	_, _, total := p.Lengths()
	if c.Check() {
		return map[string]any{"volume": volume, "path": rel, "changed": true, "action": "render", "duration": total}, nil
	}
	in.files[p.SubtitlesFile] = []byte(p.ASS())
	in.files[p.FontsDir+"/font.ttf"] = compose.Font
	c.Log("rendering %d scenes, %.1f seconds", len(p.Scenes), total)
	ref, err := runFFmpeg(c, i, volume, rel, p.Args(), in.files)
	if err != nil {
		return nil, err
	}
	c.Audit("media.video.render", volume+"/"+rel, map[string]any{"scenes": len(p.Scenes), "seconds": total})
	ref["duration"] = total
	return ref, nil
}

// runFFmpeg runs the video renderer with the step's volume mounted at
// volMount and returns the reference of the file it writes at rel.
func runFFmpeg(c nodes.Context, i int, volume, rel string, args []string, files map[string][]byte) (map[string]any, error) {
	eng, err := c.Containers()
	if err != nil {
		return nil, err
	}
	dir, err := volumeDir(c, volume)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if d := path.Dir(rel); d != "." {
		if err := root.MkdirAll(d, 0o777); err != nil {
			root.Close()
			return nil, err
		}
		_ = root.Chmod(d, 0o777) // the renderer may run as another user
	}
	root.Close()
	minutes, _ := c.Number("timeout", i)
	if minutes <= 0 {
		minutes = 30
	}
	ctx, cancel := context.WithTimeout(c.Ctx(), time.Duration(minutes*float64(time.Minute)))
	defer cancel()
	c.Log("getting the video renderer image %s", FFmpegImage)
	if err := eng.EnsureImage(ctx, FFmpegImage, container.Auth{}, false, func(format string, args ...any) { c.Log(format, args...) }); err != nil {
		return nil, fmt.Errorf("video renderer image: %w", err)
	}
	mem, _ := c.Number("memoryMB", i)
	if mem <= 0 {
		mem = 2048
	}
	started := time.Now()
	res, err := eng.RunOnce(ctx, container.Spec{Image: FFmpegImage, Entrypoint: []string{"/ffmpeg"}, Cmd: args, WorkDir: workDir,
		Env: map[string]string{"HOME": "/tmp"}, MemoryMB: int64(mem), Network: container.NetworkNone, Files: files,
		Mounts: []container.Mount{{Source: volume, Target: volMount}},
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: c.WorkspaceID(), container.LabelWorkflow: c.WorkflowID(), container.LabelRole: "code"}})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("the video took longer than %.0f minutes", minutes)
	}
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("the video renderer stopped with code %d: %s", res.ExitCode, truncate(strings.TrimSpace(res.Stderr), 800))
	}
	root, err = os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fi, err := root.Stat(rel)
	if err != nil || fi.Size() == 0 {
		return nil, fmt.Errorf("the renderer finished but %s is not in volume %s", rel, volume)
	}
	c.Log("video ready in %s", time.Since(started).Round(time.Second))
	return fileRef(volume, rel, "video/mp4", fi.Size()), nil
}
