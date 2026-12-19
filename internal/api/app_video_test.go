package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container"
)

// volumeEngine keeps named volumes as folders of a temporary directory.
type volumeEngine struct {
	container.Engine
	dir string
}

func (e *volumeEngine) OpenVolumeFile(name, path string) (*os.File, error) {
	// The engine gets the volume's disk name; the test keeps it by its plain name.
	if i := strings.LastIndex(name, "_"); i >= 0 {
		name = name[i+1:]
	}
	f, err := os.Open(filepath.Join(e.dir, name, filepath.Clean("/"+path)))
	if os.IsNotExist(err) {
		return nil, container.ErrNotFound
	}
	return f, err
}

// A video block with a list offers only the rows its filters allow, plays
// only those, and gives the file as an attachment when it offers downloads.
func TestVideoBlockRows(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	for name, body := range map[string]string{"media/a.mp4": "AAA", "media/secret.mp4": "SECRET", "media/b c.mp4": "BBB"} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.api.Containers = &volumeEngine{dir: dir}
	if _, err := f.st.EnsureVolumes(t.Context(), f.ws, []string{"media"}); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctlOK(t, "apply", "-f", write("t.yaml", "table: clips\ncolumns:\n  - { name: path, type: text }\n  - { name: kind, type: text }\n  - { name: title, type: text }\n"))
	ctlOK(t, "data", "table", "rows", "insert", "clips", "--set", "path=/out/a.mp4", "--set", "kind=pub", "--set", "title=First")
	ctlOK(t, "data", "table", "rows", "insert", "clips", "--set", "path=secret.mp4", "--set", "kind=private", "--set", "title=Hidden")
	ctlOK(t, "data", "table", "rows", "insert", "clips", "--set", "path=b c.mp4", "--set", "kind=pub", "--set", "title=Second")
	ctlOK(t, "apply", "-f", write("a.yaml", `app: Clips
slug: clips
access: public
pages:
  - title: Clips
    blocks:
      - { type: video, x: 0, y: 0, w: 6, h: 8, with: { volume: media, table: clips, column: path, titleColumn: title, list: 10, download: true, where: [{ column: kind, op: eq, value: pub }] } }
`))
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	base := f.server + "/api/v1/apps/" + apps[0].ID + "/blocks/" + apps[0].Pages[0].Sections[0].Blocks[0].ID

	get := func(path string) (*http.Response, string) {
		t.Helper()
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	var data struct {
		Caption  string `json:"caption"`
		Download bool   `json:"download"`
		Choices  []struct {
			ID, Title, Name string
		} `json:"choices"`
	}
	if res, body := get("/data"); res.StatusCode != http.StatusOK {
		t.Fatalf("data: %d %s", res.StatusCode, body)
	} else if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}
	if data.Caption != "Second" || !data.Download || len(data.Choices) != 2 || data.Choices[0].Name != "b c.mp4" || data.Choices[1].Title != "First" {
		t.Fatalf("data: %+v", data)
	}

	if res, body := get("/file?row=" + data.Choices[1].ID); res.StatusCode != http.StatusOK || body != "AAA" {
		t.Errorf("a row of the list: %d %q", res.StatusCode, body)
	}
	for _, row := range []string{"2", "abc", "0", "../secret.mp4"} {
		if res, body := get("/file?row=" + row); res.StatusCode != http.StatusNotFound || body == "SECRET" {
			t.Errorf("row %q outside the block's filters: %d %q", row, res.StatusCode, body)
		}
	}
	res, body := get("/file")
	if res.StatusCode != http.StatusOK || body != "BBB" || res.Header.Get("Content-Disposition") != "" {
		t.Errorf("newest row: %d %q %q", res.StatusCode, body, res.Header.Get("Content-Disposition"))
	}
	res, _ = get("/file?download=1")
	if got := res.Header.Get("Content-Disposition"); got != "attachment; filename=b_c.mp4" {
		t.Errorf("download header: %q", got)
	}
	if got := res.Header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("a video's type: %q", got)
	}
}

// A file that is not audio, video or a raster picture (HTML, SVG) never
// renders on capivaraflow's origin: it comes as an attachment of no type.
func TestVideoBlockServesOtherFilesAsAttachments(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	for name, body := range map[string]string{"media/x.html": "<script>alert(1)</script>", "media/y.svg": "<svg onload=alert(1)>", "media/z.png": "\x89PNG"} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.api.Containers = &volumeEngine{dir: dir}
	if _, err := f.st.EnsureVolumes(t.Context(), f.ws, []string{"media"}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(p, []byte(`app: Files
slug: files
access: public
pages:
  - title: Files
    blocks:
      - { type: video, x: 0, y: 0, w: 6, h: 8, with: { volume: media, file: x.html } }
      - { type: video, x: 6, y: 0, w: 6, h: 8, with: { volume: media, file: y.svg } }
      - { type: video, x: 0, y: 8, w: 6, h: 8, with: { volume: media, file: z.png } }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	blocks := apps[0].Pages[0].Sections[0].Blocks
	for i, want := range []struct{ ctype, disposition string }{
		{"application/octet-stream", "attachment; filename=x.html"},
		{"application/octet-stream", "attachment; filename=y.svg"},
		{"image/png", ""},
	} {
		res, err := http.Get(f.server + "/api/v1/apps/" + apps[0].ID + "/blocks/" + blocks[i].ID + "/file")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != want.ctype ||
			res.Header.Get("Content-Disposition") != want.disposition || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("block %d: %d %q %q", i, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"))
		}
	}
}

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{"clip.mp4": "clip.mp4", `a"b;c.mp4`: "a_b_c.mp4", "..": "video", "vídeo final.webm": "v_deo_final.webm"} {
		if got := safeFileName(in); got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}
