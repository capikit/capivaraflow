package native

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWAVDuration(t *testing.T) {
	wav := pcmToWAV(make([]byte, 48000), 24000, 1, 16) // one second
	d, err := wavDuration(wav)
	if err != nil || math.Abs(d-1) > 1e-9 {
		t.Fatalf("duration = %v, %v", d, err)
	}
	// A streamed file with an unknown data size is measured by its bytes.
	copy(wav[40:44], []byte{0xff, 0xff, 0xff, 0xff})
	if d, err := wavDuration(wav); err != nil || math.Abs(d-1) > 1e-9 {
		t.Fatalf("streamed duration = %v, %v", d, err)
	}
	if _, err := wavDuration([]byte("ID3 not a wav")); err == nil {
		t.Fatal("an MP3 was read as WAV")
	}
}

func TestOpenAISpeech(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "bad", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = w.Write(pcmToWAV(make([]byte, 100), 8000, 1, 16))
	}))
	defer srv.Close()
	wav, err := openAISpeech(context.Background(), srv.Client(), srv.URL+"/v1/", "httpBearer", map[string]any{"token": "k"},
		"olá", "v1", "", 1.2, map[string]any{"exaggeration": jsonValue("0.9"), "language_id": jsonValue("pt")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wavDuration(wav); err != nil {
		t.Fatal(err)
	}
	if got["input"] != "olá" || got["voice"] != "v1" || got["response_format"] != "wav" || got["speed"] != 1.2 ||
		got["exaggeration"] != 0.9 || got["language_id"] != "pt" {
		t.Fatalf("body = %v", got)
	}
}

func TestCleanVolumePath(t *testing.T) {
	for in, want := range map[string]string{"a/b.wav": "a/b.wav", "/x/../y.mp4": "y.mp4", "../../etc/passwd": "etc/passwd"} {
		if got, err := cleanVolumePath(in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	if _, err := cleanVolumePath(".."); err == nil {
		t.Error("the volume root was accepted as a file")
	}
}

func TestAlignAudio(t *testing.T) {
	// 0.5 s silence, 1 s tone, 0.5 s silence at 16 kHz.
	const rate = 16000
	pcm := make([]byte, 0, 2*rate*2)
	for i := range 2 * rate {
		v := 0.0
		if i >= rate/2 && i < rate*3/2 {
			v = 0.4 * math.Sin(2*math.Pi*200*float64(i)/rate)
		}
		s := int16(v * 32767)
		pcm = append(pcm, byte(s), byte(s>>8))
	}
	out, err := alignAudio(pcmToWAV(pcm, rate, 1, 16), "Olá, 2 mundos.", "pt")
	if err != nil {
		t.Fatal(err)
	}
	words := out["words"].([]any)
	if out["duration"] != 2.0 || len(words) != 3 {
		t.Fatalf("out = %v", out)
	}
	first, last := words[0].(map[string]any), words[2].(map[string]any)
	if first["text"] != "Olá," || math.Abs(first["start"].(float64)-0.5) > 0.05 || math.Abs(last["end"].(float64)-1.5) > 0.05 {
		t.Fatalf("words = %v", words)
	}
	if _, err := alignAudio([]byte("not audio"), "x", "pt"); err == nil {
		t.Fatal("bytes that are not WAV were timed")
	}
}

func TestParseWords(t *testing.T) {
	timing := map[string]any{"duration": 2.0, "words": []any{
		map[string]any{"text": "a", "start": 0.1, "end": 0.4}, map[string]any{"text": "b", "start": 0.5, "end": 0.3}}}
	ws, err := parseWords(timing)
	if err != nil || len(ws) != 2 || ws[0].Start != 0.1 || ws[1].End != 0.5 {
		t.Fatalf("words = %+v, %v", ws, err)
	}
	b, _ := json.Marshal(timing["words"])
	if ws, err := parseWords(string(b)); err != nil || len(ws) != 2 {
		t.Fatalf("from JSON text: %+v, %v", ws, err)
	}
	for _, empty := range []any{nil, "", "  "} {
		if ws, err := parseWords(empty); err != nil || ws != nil {
			t.Fatalf("%q: %+v, %v", empty, ws, err)
		}
	}
	if _, err := parseWords(map[string]any{"words": "nope"}); err == nil {
		t.Fatal("a malformed timing was accepted")
	}
}
