package ctl

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/coder/websocket"
)

func TestHumanBytesCov(t *testing.T) {
	for n, want := range map[int64]string{12: "12B", 2048: "2.0KB", 3 << 20: "3.0MB", 5 << 30: "5.0GB"} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func covServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(srv.Close)
	scratch(t)
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", testWorkspace)
	return srv
}

// inContainer is a command of a container as the server joins it to capi: it
// is told to start, reads its input and writes, and ends with a code or, on
// an error, without one.
type inContainer func(start map[string]any, in io.Reader, out, errOut io.Writer) (int, error)

// joinedServer runs the command each path (after the workspace's) has.
func joinedServer(t *testing.T, commands map[string]inContainer) {
	t.Helper()
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		run := commands[strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/"+testWorkspace+"/")]
		if run == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"message":"no such copy"}}`)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		var start map[string]any
		if _, first, err := conn.Read(r.Context()); err != nil || json.Unmarshal(first, &start) != nil {
			t.Errorf("the first message: %q %v", first, err)
			return
		}
		pr, pw := io.Pipe()
		go func() {
			for {
				typ, data, err := conn.Read(r.Context())
				if err != nil {
					pw.CloseWithError(io.ErrUnexpectedEOF)
					return
				}
				if typ == websocket.MessageText && strings.Contains(string(data), "eof") {
					pw.Close()
				} else if typ == websocket.MessageBinary {
					_, _ = pw.Write(data)
				}
			}
		}()
		writer := func(mark byte) io.Writer {
			return writerFunc(func(p []byte) (int, error) {
				return len(p), conn.Write(r.Context(), websocket.MessageBinary, append([]byte{mark}, p...))
			})
		}
		code, err := run(start, pr, writer(1), writer(2))
		pr.Close()
		if err == errCut {
			return
		}
		end := map[string]any{"type": "exit", "code": code}
		if err != nil {
			end = map[string]any{"type": "error", "message": err.Error()}
		}
		raw, _ := json.Marshal(end)
		_ = conn.Write(r.Context(), websocket.MessageText, raw)
		conn.Close(websocket.StatusNormalClosure, "")
	})
}

// errCut ends a command by ending its connection.
var errCut = errors.New("cut")

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestCommandInAContainer(t *testing.T) {
	joinedServer(t, map[string]inContainer{
		"broken": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			io.WriteString(out, "half")
			return 0, errCut
		},
		"failed": func(map[string]any, io.Reader, io.Writer, io.Writer) (int, error) {
			return 0, errors.New("the container is gone")
		},
		"repeat": func(_ map[string]any, in io.Reader, out, errOut io.Writer) (int, error) {
			b, err := io.ReadAll(in)
			if err != nil {
				return 0, err
			}
			io.WriteString(errOut, "warn")
			_, err = out.Write(b)
			return 3, err
		},
		// It ends without reading what comes in.
		"deaf": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			io.WriteString(out, "done")
			return 0, nil
		},
	})
	c, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	try := func(what string, in io.Reader) (int, string, string, error) {
		var out, errOut bytes.Buffer
		code, err := c.command(ctx, "/"+what, nil, in, &out, &errOut)
		return code, out.String(), errOut.String(), err
	}
	if code, _, _, err := try("broken", nil); code != -1 || err == nil || !strings.Contains(err.Error(), "ended before") {
		t.Errorf("broken: %d %v", code, err)
	}
	if code, _, _, err := try("failed", nil); code != -1 || err == nil || err.Error() != "the container is gone" {
		t.Errorf("failed: %d %v", code, err)
	}
	if _, _, _, err := try("missing", nil); err == nil || err.Error() != "no such copy" {
		t.Errorf("missing: %v", err)
	}
	if code, out, errOut, err := try("repeat", strings.NewReader("a\x00\xffz")); code != 3 || out != "a\x00\xffz" || errOut != "warn" || err != nil {
		t.Errorf("repeat: %d %q %q %v", code, out, errOut, err)
	}
	if code, out, _, err := try("repeat", nil); code != 3 || out != "" || err != nil {
		t.Errorf("with nothing to read: %d %q %v", code, out, err)
	}
	// Whoever gave the input never says that it ended.
	silent, open := io.Pipe()
	defer open.Close()
	if code, out, _, err := try("deaf", silent); code != 0 || out != "done" || err != nil {
		t.Errorf("deaf: %d %q %v", code, out, err)
	}
	// Half of the input is not taken for all of it, nor half of the output.
	if _, _, _, err := try("repeat", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("bad disk")))); err == nil || !strings.Contains(err.Error(), "bad disk") {
		t.Errorf("an input that fails: %v", err)
	}
	if _, err := c.command(ctx, "/repeat", nil, strings.NewReader("x"), &failAfter{}, io.Discard); err == nil || strings.Contains(err.Error(), "ended before") {
		t.Errorf("an output that fails: %v", err)
	}
}

// A server that has no such way in yet is older than this capi.
func TestCommandOnAnOlderServer(t *testing.T) {
	covServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) })
	if _, _, err := run(t, "container", "exec", "api", "--", "ls"); err == nil || !strings.Contains(err.Error(), "capi admin update") {
		t.Fatalf("on an older server: %v", err)
	}
}

func TestContainerExecCommandCov(t *testing.T) {
	var got map[string]any
	joinedServer(t, map[string]inContainer{"containers/web-1/exec": func(start map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
		got = start
		_, err := io.WriteString(out, "hello\n")
		return 0, err
	}})
	out, _, err := run(t, "infra", "running", "exec", "web-1", "-e", "A=1", "--", "echo", "hello")
	if err != nil || out != "hello\n" {
		t.Fatalf("exec: %q %v", out, err)
	}
	if env, _ := got["env"].(map[string]any); env["A"] != "1" {
		t.Fatalf("start: %v", got)
	}
	if _, _, err := run(t, "infra", "running", "exec", "missing", "--", "true"); err == nil {
		t.Fatal("an unknown container")
	}
}

func TestContainerCpCov(t *testing.T) {
	// A tar of pack/a.txt, padded as tar pads it.
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	tw.WriteHeader(&tar.Header{Name: "pack/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "pack/a.txt", Mode: 0o644, Size: 2})
	tw.Write([]byte("hi"))
	tw.Close()
	archive.Write(make([]byte, 300<<10))

	var sent bytes.Buffer
	joinedServer(t, map[string]inContainer{
		"infra/container/api/exec": func(start map[string]any, in io.Reader, out, _ io.Writer) (int, error) {
			cmd, _ := json.Marshal(start["cmd"])
			var err error
			if strings.Contains(string(cmd), "tar xf") {
				sent.Reset()
				_, err = sent.ReadFrom(in)
			} else {
				_, err = out.Write(archive.Bytes())
			}
			return 0, err
		},
		"infra/container/garbled/exec": func(_ map[string]any, _ io.Reader, out, _ io.Writer) (int, error) {
			_, _ = io.WriteString(out, strings.Repeat("not an archive ", 100))
			return 0, nil
		},
		"infra/container/bare/exec": func(_ map[string]any, _ io.Reader, _, errOut io.Writer) (int, error) {
			_, err := io.WriteString(errOut, "tar: not found\n")
			return 127, err
		},
	})

	dst := t.TempDir()
	if _, _, err := run(t, "container", "cp", "api:/app/pack", dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "pack", "a.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("copied out: %q %v", b, err)
	}
	src := filepath.Join(t.TempDir(), "conf.txt")
	big := bytes.Repeat([]byte("value"), 5<<20)
	os.WriteFile(src, big, 0o644)
	if _, _, err := run(t, "container", "cp", src, "api:/etc/app"); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&sent)
	if h, err := tr.Next(); err != nil || h.Name != "conf.txt" {
		t.Fatalf("sent archive: %v %v", h, err)
	}
	if b, _ := io.ReadAll(tr); !bytes.Equal(b, big) {
		t.Fatalf("%d bytes arrived of %d", len(b), len(big))
	}
	for name, want := range map[string]string{"garbled": "tar", "bare": "copy failed: tar: not found", "gone": "no such copy"} {
		if _, _, err := run(t, "container", "cp", name+":/x", dst); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("out of %s: %v", name, err)
		}
		if _, _, err := run(t, "container", "cp", src, name+":/x"); name != "garbled" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("into %s: %v", name, err)
		}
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
