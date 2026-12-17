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

func TestCaptionsTimedByWords(t *testing.T) {
	p := Plan{Captions: true, Words: 2, Scenes: []Scene{{Audio: "/a.wav", Duration: 3, Caption: "one two three",
		Words: []Word{{"one", 0.2, 0.5}, {"two", 1.4, 1.8}, {"three", 2.0, 2.6}}}}}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	a := p.ASS()
	for _, want := range []string{
		"Dialogue: 2,0:00:00.00,0:00:01.40,Caption,", // the first word from the scene's start to the next word
		"Dialogue: 2,0:00:01.40,0:00:02.00,Caption,", // "two" until "three" begins
		"Dialogue: 2,0:00:02.00,0:00:03.00,Caption,", // the last word stays until the scene ends
	} {
		if !strings.Contains(a, want) {
			t.Errorf("ASS lacks %q:\n%s", want, a)
		}
	}
}

func TestCaptionTimes(t *testing.T) {
	timed := []Word{{"Na", 0, 0.2}, {"conta", 0.2, 0.6}, {"trinta", 1, 1.4}, {"potes.", 1.4, 2}}
	// Same words: one to one.
	if at := captionTimes(strings.Fields("Na conta trinta potes."), timed, 9); at[2] != 1 || at[4] != 2 {
		t.Errorf("one to one: %v", at)
	}
	// A caption written differently ("30" for "trinta") follows the timed
	// words by position.
	at := captionTimes(strings.Fields("Na conta 30 potes."), timed, 9)
	if len(at) != 5 || at[0] != 0 || at[1] < 0.15 || at[1] > 0.4 || at[2] < 0.6 || at[2] > 1.2 || at[3] < at[2] || at[4] != 2 {
		t.Errorf("by position: %v", at)
	}
	// Without timed words the time is shared out by length.
	if at := captionTimes([]string{"ab", "ab"}, nil, 2); at[1] != 1 || at[2] != 2 {
		t.Errorf("estimate: %v", at)
	}
}

func TestFramesPlan(t *testing.T) {
	p := Plan{Captions: true, Upper: true, Phrases: true, CaptionScale: 1.4, Words: 3,
		Frames: "/work/vol/.tmp/%05d.jpg", SubtitlesFile: "/work/subs.ass", FontsDir: "/work/fonts", Output: "/work/vol/out.mp4",
		Scenes: []Scene{{Audio: "/work/vol/v.wav", Duration: 4, Caption: "one two, three four five six seven eight nine ten",
			Words: []Word{{"one", 0, 0.3}, {"two,", 0.4, 0.7}, {"three", 1, 1.2}, {"four", 1.3, 1.5}, {"five", 1.6, 1.8},
				{"six", 1.9, 2}, {"seven", 2.1, 2.2}, {"eight", 2.3, 2.4}, {"nine", 2.5, 2.6}, {"ten", 2.7, 2.8}}}},
		Sounds: []Sound{{At: 1.25, File: "/work/vol/pop.wav", Volume: 0.5}},
		Texts:  []Text{{Overlay: Overlay{Lines: []string{"BOARD"}}, Start: 1, End: 2}},
	}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(p.Args(), " ")
	for _, want := range []string{
		"-framerate 30 -start_number 0 -i /work/vol/.tmp/%05d.jpg", "[0:v]setsar=1", "[vcat]subtitles=",
		"-i /work/vol/v.wav", "-i /work/vol/pop.wav", "volume=0.500,adelay=1250|1250[s0]", "amix=inputs=2",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(args, "concat=n=1:v=1") || strings.Contains(args, "color=c=") {
		t.Errorf("a frames plan still makes its own picture:\n%s", args)
	}
	a := p.ASS()
	for _, want := range []string{
		"Style: Caption,Montserrat ExtraBold,126,", // 1920*0.047*1.4
		"ONE{\\c&HFFFFFF&} TWO\\N", "BOARD",
	} {
		if !strings.Contains(strings.ReplaceAll(a, "\n", "\\N"), want) {
			t.Errorf("ASS lacks %q:\n%s", want, a)
		}
	}
	// A phrase ends at the comma, which is not shown; a long group is shrunk.
	if strings.Contains(a, "TWO,") || !strings.Contains(a, "THREE{\\c&HFFFFFF&} FOUR FIVE") || !strings.Contains(a, "\\fscx") {
		t.Errorf("phrases:\n%s", a)
	}
	bad := p
	bad.Sounds = []Sound{{At: 1}}
	if bad.Check() == nil {
		t.Error("a sound without a file was accepted")
	}
}
