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
