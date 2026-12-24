package ctl

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestHumanBytesCov(t *testing.T) {
	for n, want := range map[int64]string{12: "12B", 2048: "2.0KB", 3 << 20: "3.0MB", 5 << 30: "5.0GB"} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// covServer answers exec calls with the events events(path, body) returns.
func covServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(srv.Close)
	scratch(t)
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "w")
	return srv
}

func sendEvents(w http.ResponseWriter, evs ...map[string]any) {
	enc := json.NewEncoder(w)
	for _, ev := range evs {
		enc.Encode(ev)
	}
}

func TestExecStreamErrorsCov(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/broken"):
			sendEvents(w, map[string]any{"stream": "stdout", "text": "half"})
		case strings.HasSuffix(r.URL.Path, "/failed"):
			sendEvents(w, map[string]any{"error": "the container is gone"})
		default:
			sendEvents(w, map[string]any{"stream": "stderr", "text": "warn"}, map[string]any{"stream": "stdout", "text": "out"}, map[string]any{"exitCode": 3})
		}
	}))
	defer srv.Close()
	c, err := NewClient(Settings{Server: srv.URL, Token: "tok", Workspace: "w"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var out, errOut bytes.Buffer
	if code, err := c.exec(ctx, "/broken", nil, &out, &errOut); err == nil || code != -1 || !strings.Contains(err.Error(), "ended before") {
		t.Fatalf("broken: %d %v", code, err)
	}
	if code, err := c.exec(ctx, "/failed", nil, &out, &errOut); err == nil || code != -1 || err.Error() != "the container is gone" {
		t.Fatalf("failed: %d %v", code, err)
	}
	out.Reset()
	errOut.Reset()
	if code, err := c.exec(ctx, "/ok", nil, &out, &errOut); err != nil || code != 3 || out.String() != "out" || errOut.String() != "warn" {
		t.Fatalf("ok: %d %v %q %q", code, err, out.String(), errOut.String())
	}
}

func TestContainerExecCommandCov(t *testing.T) {
	var mu sync.Mutex
	var got map[string]any
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/workspaces/w/containers/web-1/exec" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		json.NewDecoder(r.Body).Decode(&got)
		mu.Unlock()
		sendEvents(w, map[string]any{"stream": "stdout", "text": "hello\n"}, map[string]any{"exitCode": 0})
	})
	out, _, err := run(t, "infra", "running", "exec", "web-1", "-e", "A=1", "--", "echo", "hello")
	if err != nil || out != "hello\n" {
		t.Fatalf("exec: %q %v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if env, _ := got["env"].(map[string]any); env["A"] != "1" {
		t.Fatalf("body: %v", got)
	}
	if _, _, err := run(t, "infra", "running", "exec", "missing", "--", "true"); err == nil {
		t.Fatal("an unknown container")
	}
}

func TestPodCpCov(t *testing.T) {
	// A tar of pack/a.txt, as the copy would send it.
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	tw.WriteHeader(&tar.Header{Name: "pack/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "pack/a.txt", Mode: 0o644, Size: 2})
	tw.Write([]byte("hi"))
	tw.Close()
	encoded := base64.StdEncoding.EncodeToString(archive.Bytes())

	var mu sync.Mutex
	var bodies []map[string]any
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/workspaces/w/infra/container/api/exec":
			if _, ok := body["stdin"]; ok {
				sendEvents(w, map[string]any{"exitCode": 0})
				return
			}
			// Split in lines, as base64 prints it.
			sendEvents(w, map[string]any{"stream": "stdout", "text": encoded[:10] + "\n" + encoded[10:] + "\n"}, map[string]any{"exitCode": 0})
		case "/api/v1/workspaces/w/infra/container/garbled/exec":
			sendEvents(w, map[string]any{"stream": "stdout", "text": "not base64 !!"}, map[string]any{"exitCode": 0})
		default:
			sendEvents(w, map[string]any{"error": "no such copy"})
		}
	})

	dst := t.TempDir()
	if _, _, err := run(t, "infra", "container", "cp", "api:/app/pack", dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "pack", "a.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("copied out: %q %v", b, err)
	}
	if _, _, err := run(t, "infra", "container", "cp", "garbled:/x", dst); err == nil || !strings.Contains(err.Error(), "not readable") {
		t.Fatalf("garbled: %v", err)
	}
	if _, _, err := run(t, "infra", "container", "cp", "gone:/x", dst); err == nil || err.Error() != "no such copy" {
		t.Fatalf("out of a missing copy: %v", err)
	}

	src := filepath.Join(t.TempDir(), "conf.txt")
	os.WriteFile(src, []byte("value"), 0o644)
	if _, _, err := run(t, "infra", "container", "cp", src, "api:/etc/app"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	last := bodies[len(bodies)-1]
	mu.Unlock()
	raw, err := base64.StdEncoding.DecodeString(last["stdin"].(string))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	h, err := tr.Next()
	if err != nil || h.Name != "conf.txt" {
		t.Fatalf("sent archive: %v %v", h, err)
	}
	if b, _ := io.ReadAll(tr); string(b) != "value" {
		t.Fatalf("sent content: %q", b)
	}
	if _, _, err := run(t, "infra", "container", "cp", src, "gone:/etc/app"); err == nil || err.Error() != "no such copy" {
		t.Fatalf("into a missing copy: %v", err)
	}
}

// A refused infrastructure file still reports what each resource would do.
func TestApplyInfraRefusedCov(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":{"message":"domain/a.example.com: already used"},"results":[{"kind":"domain","name":"a.example.com","action":"created"}]}`)
	}))
	defer srv.Close()
	c, err := NewClient(Settings{Server: srv.URL, Token: "tok", Workspace: "w"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply(context.Background(), c, []byte("kind: domain\nname: a.example.com\n"), false, false)
	if err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("error: %v", err)
	}
	if res.Kind != "infra" || res.Message != "domain/a.example.com created" {
		t.Fatalf("result: %+v", res)
	}
}

func TestOrphansErrorsCov(t *testing.T) {
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"message":"not a member"}}`)
	})
	if _, _, err := run(t, "infra", "orphans"); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Fatalf("refused: %v", err)
	}
	scratch(t)
	if _, _, err := run(t, "infra", "orphans"); err == nil {
		t.Fatal("no server to connect to")
	}
}

// failAfter accepts n bytes, then fails.
type failAfter struct{ n int }

func (f *failAfter) Write(b []byte) (int, error) {
	if len(b) > f.n {
		return 0, io.ErrShortWrite
	}
	f.n -= len(b)
	return len(b), nil
}

// A socket cannot go in an archive and is left out; a writer that fails
// in the middle of a file stops the archive.
func TestTarPathSocketAndShortWriteCov(t *testing.T) {
	dir, err := os.MkdirTemp("", "cov")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("content"), 0o644)
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Skip("no unix sockets:", err)
	}
	defer ln.Close()
	var b bytes.Buffer
	if err := tarPath(dir, &b); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	tr := tar.NewReader(&b)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		names[filepath.Base(h.Name)] = true
	}
	if !names["a.txt"] || names["s.sock"] {
		t.Fatalf("archive: %v", names)
	}
	if err := tarPath(filepath.Join(dir, "a.txt"), &failAfter{n: 512}); err == nil {
		t.Fatal("a writer that fails in the middle of a file")
	}
}
