package compose

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func testPlan() Plan {
	return Plan{
		Header: "Series · Title", Captions: true, Motion: true, Gap: 0.25,
		Scenes: []Scene{
			{Image: "/work/vol/a.jpg", Audio: "/work/vol/a.wav", Duration: 2, Caption: "one two three four five",
				Overlays: []Overlay{{Lines: []string{"BIG {NUMBER}"}, Position: "top"}}},
			{Duration: 2, Caption: "silent scene",
				Overlays: []Overlay{{Lines: []string{"A | 1", "B | 2", "TOTAL | 3"}, Reveal: true, HighlightLast: true}}},
		},
		Music: "/work/vol/m.mp3", Transition: "/work/vol/t.wav",
		SubtitlesFile: "/work/subs.ass", FontsDir: "/work/fonts", Output: "/work/vol/out.mp4",
	}
}

func TestCheckDefaults(t *testing.T) {
	p := testPlan()
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	if p.Width != 1080 || p.Height != 1920 || p.FPS != 30 || p.Words != 3 || p.MusicVolume != 0.15 {
		t.Fatalf("defaults not filled: %+v", p)
	}
	starts, lengths, total := p.Lengths()
	if starts[1] != 2.25 || lengths[0] != 2.25 || lengths[1] != 2 || total != 4.25 {
		t.Fatalf("lengths: %v %v %v", starts, lengths, total)
	}
	bad := testPlan()
	bad.HighlightColor = "yellow"
	if bad.Check() == nil {
		t.Fatal("a colour that is not #RRGGBB was accepted")
	}
	if (&Plan{}).Check() == nil {
		t.Fatal("a plan without scenes was accepted")
	}
}

func TestASS(t *testing.T) {
	p := testPlan()
	_ = p.Check()
	a := p.ASS()
	for _, want := range []string{
		"PlayResX: 1080", "Style: Caption,Montserrat ExtraBold,", "Series · Title",
		"BIG (NUMBER)", // braces never become override codes
		"A | 1\\NB | 2\\N{\\c&H00D4FF&}TOTAL | 3", // revealed lines, the last highlighted
		"{\\c&H00D4FF&}one{\\c&HFFFFFF&} two three",
	} {
		if !strings.Contains(a, want) {
			t.Errorf("ASS lacks %q:\n%s", want, a)
		}
	}
	// One caption event per word, plus header and overlay events.
	if n := strings.Count(a, ",Caption,"); n != 7 {
		t.Errorf("caption events = %d, want 7", n)
	}
	if os.Getenv("COMPOSE_DUMP") != "" {
		args, _ := json.Marshal(p.Args())
		_ = os.WriteFile(os.Getenv("COMPOSE_DUMP")+"/subs.ass", []byte(a), 0o644)
		_ = os.WriteFile(os.Getenv("COMPOSE_DUMP")+"/args.json", args, 0o644)
	}
}

func TestArgs(t *testing.T) {
	p := testPlan()
	_ = p.Check()
	args := strings.Join(p.Args(), " ")
	for _, want := range []string{
		"-loop 1 -framerate 30 -t 2.250 -i /work/vol/a.jpg",
		"-f lavfi -t 2.000 -i color=c=0x1D2433:s=1080x1920:r=30",
		"zoompan=", "concat=n=2:v=1:a=0[vcat]", "concat=n=2:v=0:a=1[voice]",
		"subtitles=filename=/work/subs.ass:fontsdir=/work/fonts[vout]",
		"-stream_loop -1 -i /work/vol/m.mp3", "adelay=2250|2250", "amix=inputs=3",
		"-map [vout] -map [aout]", "/work/vol/out.mp4",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	p.Music, p.Transition, p.SubtitlesFile = "", "", ""
	args = strings.Join(p.Args(), " ")
	if !strings.Contains(args, "-map [vcat] -map [voice]") || strings.Contains(args, "amix") {
		t.Errorf("plain plan: %s", args)
	}
}
