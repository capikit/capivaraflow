package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/nodes"
)

func TestNvidiaPicture(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/black-forest-labs/flux.2-klein-4b" || r.Header.Get("Authorization") != "Bearer key" {
			http.Error(w, "bad", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		_ = json.NewEncoder(w).Encode(map[string]any{"artifacts": []any{map[string]any{"base64": base64.StdEncoding.EncodeToString(png), "finishReason": "SUCCESS"}}})
	}))
	defer srv.Close()
	old := NvidiaGenAIURL
	NvidiaGenAIURL = srv.URL
	defer func() { NvidiaGenAIURL = old }()
	p := NewOpenAICompat("nvidia", NvidiaBaseURL, "key", "")
	pic, err := p.Picture(context.Background(), nodes.PictureRequest{Prompt: "a cat", Width: 768, Height: 1344, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if pic.MimeType != "image/png" || pic.Model != "black-forest-labs/flux.2-klein-4b" || string(pic.Data) != string(png) {
		t.Fatalf("picture = %+v", pic)
	}
	if body["prompt"] != "a cat" || body["width"] != 768.0 || body["seed"] != 7.0 {
		t.Fatalf("body = %v", body)
	}
}

func TestOpenAIPicture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/images/generations") {
			http.Error(w, "bad", 404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0jpeg"))}}})
	}))
	defer srv.Close()
	p := NewOpenAICompat("openai_compat", srv.URL+"/v1", "", "")
	if _, err := p.Picture(context.Background(), nodes.PictureRequest{Prompt: "x"}); err == nil {
		t.Fatal("a picture without a model was made on a server with no default")
	}
	pic, err := p.Picture(context.Background(), nodes.PictureRequest{Prompt: "x", Model: "m"})
	if err != nil || pic.MimeType != "image/jpeg" {
		t.Fatalf("%+v %v", pic, err)
	}
}
