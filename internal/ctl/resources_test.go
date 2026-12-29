package ctl

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/spf13/cobra"

	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
)

// cliStdout runs fn and returns what it printed on standard output.
func cliStdout(t *testing.T, fn func()) string {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = wr
	done := make(chan string)
	go func() { b, _ := io.ReadAll(rd); done <- string(b) }()
	fn()
	wr.Close()
	os.Stdout = old
	return <-done
}

func TestResourcesRemoteRef(t *testing.T) {
	for _, c := range []struct {
		in, name, path string
		ok             bool
	}{
		{"api:/app/x", "api", "/app/x", true},
		{"api:rel", "api", "rel", true},
		{"./local", "", "", false},
		{"dir/a:b", "", "", false},
		{`c\a:b`, "", "", false},
		{":x", "", "", false},
		{"api:", "", "", false},
	} {
		n, p, ok := remoteRef(c.in)
		if n != c.name || p != c.path || ok != c.ok {
			t.Errorf("remoteRef(%q) = %q %q %v", c.in, n, p, ok)
		}
	}
}

func TestResourcesIsResourceFile(t *testing.T) {
	for in, want := range map[string]bool{
		"kind: container\nname: api\n":                  true,
		"# c\n\n---\napiVersion: v1\nkind: \"Route\"\n": true,
		"kind: 'jobs'\n":                                true,
		"kind: workflow\n":                              false,
		"workflow: Report\nkind: job\n":                 false,
		"":                                              false,
		"# only a comment\n---\n":                       false,
		"apiVersion: v1\nkind: nothing-known\nname: thing\n": false,
	} {
		if got := isResourceFile([]byte(in)); got != want {
			t.Errorf("isResourceFile(%q) = %v", in, got)
		}
	}
}

func TestResourcesOutcomes(t *testing.T) {
	for _, c := range []struct {
		o    outcome
		want string
	}{
		{outcome{Kind: "domain", Name: "a.example.com", Action: "created"}, "domain/a.example.com created"},
		{outcome{Kind: "domain", Name: "a.example.com", Action: "updated", DryRun: true}, "domain/a.example.com would be updated"},
		{outcome{Kind: "domain", Name: "a.example.com", Action: "unchanged", DryRun: true}, "domain/a.example.com unchanged"},
	} {
		if got := c.o.line(); got != c.want {
			t.Errorf("line = %q, want %q", got, c.want)
		}
	}
	list := []outcome{
		{Kind: "container", Name: "api", Action: "updated", Changes: []resource.Change{{Field: "replicas", Before: 1, After: 3}}},
		{Kind: "volume", Name: "v", Action: "created", Changes: []resource.Change{{Field: "sizeMb", After: 1}}},
	}
	out := cliStdout(t, func() {
		if err := printOutcomes(list, ""); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "container/api updated\n  ") || !strings.Contains(out, "replicas") || strings.Contains(out, "sizeMb") {
		t.Fatalf("outcomes:\n%s", out)
	}
	out = cliStdout(t, func() { _ = printOutcomes(list, "json") })
	if !strings.Contains(out, `"action": "updated"`) {
		t.Fatalf("json:\n%s", out)
	}
}

func TestResourcesPrintAction(t *testing.T) {
	for _, c := range []struct {
		action string
		out    any
		output string
		want   string
	}{
		{"exec", map[string]any{"output": "hi", "run": "r1"}, "", "hi\n"},
		{"exec", map[string]any{"output": "hi\n"}, "", "hi\n"},
		{"exec", map[string]any{"output": ""}, "", ""},
		{"restart", map[string]any{"message": "restarting"}, "", "restarting\n"},
		{"check", map[string]any{"url": "http://a/", "status": 200, "body": "ok", "note": "a note"}, "", "GET http://a/\na note\nHTTP 200\nok\n"},
		{"request", map[string]any{"status": 404, "body": "nope", "headers": map[string]any{}, "x": 1}, "", "HTTP 404\nnope\n"},
		{"read", map[string]any{"content": "file", "size": 4, "a": 1, "b": 2}, "", "file"},
		{"runs", []any{map[string]any{"id": "r1"}}, "", "- id: r1\n"},
		{"files", map[string]any{"content": "x", "a": 1, "b": 2, "c": 3}, "", "content: x"},
		{"runs", map[string]any{"message": "m"}, "json", `"message": "m"`},
		{"logs", []any{map[string]any{"at": "2026-12-19T04:21:41Z", "ip": "203.0.113.4", "method": "GET", "host": "a.localhost", "path": "/x",
			"status": 404.0, "bytes": 2048.0, "durationMs": 3.0, "service": "web"}}, "", "203.0.113.4 GET a.localhost/x 404 2.0KB 3ms → web\n"},
		{"logs", []any{}, "", "nobody yet\n"},
		{"usage", []any{}, "", "no requests in that time\n"},
		{"usage", []any{map[string]any{"route": "a.example.com", "requests": 5.0, "errors": 1.0, "clientErrors": 2.0, "bytes": 3.0 * (1 << 20), "avgMs": 4.0, "maxMs": 9.0, "last": "bad"}},
			"", "a.example.com  5         1    2    3.0MB  4ms  9ms  bad"},
		{"logs", []any{map[string]any{"line": "x"}}, "", "- line: x\n"},
		{"logs", []any{"x"}, "", "- x\n"},
	} {
		got := cliStdout(t, func() {
			if err := printAction(c.action, c.out, c.output); err != nil {
				t.Error(err)
			}
		})
		if !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("printAction(%s, %v) = %q, want %q", c.action, c.out, got, c.want)
		}
	}
}

func TestResourcesDescribe(t *testing.T) {
	o := resource.Object{Kind: "container", Name: "api", Spec: map[string]any{"image": "x:1"},
		Status: &resource.Status{State: "failed", Summary: "0/1 ready", Reason: "CrashLoop", Message: "it ends", Details: map[string]any{"restarts": 3}},
		Meta:   &resource.Meta{UpdatedAt: time.Now(), Owner: "container/x", ManagedBy: &resource.Managed{WorkflowName: "Deploy"}}}
	out := cliStdout(t, func() { describe(o) })
	for _, w := range []string{"container/api", "State:    failed, 0/1 ready", "Reason:   CrashLoop: it ends", `by the workflow "Deploy"`,
		"Owner:    container/x", "Changed:", "image: x:1", "restarts: 3"} {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in:\n%s", w, out)
		}
	}
	// A summary that says no more than the state is not said again.
	out = cliStdout(t, func() {
		describe(resource.Object{Kind: "build", Name: "site", Status: &resource.Status{State: "failed", Summary: "failed", Reason: "BuildFailed", Message: "no such file"}})
	})
	if !strings.Contains(out, "State:    failed\nReason:   BuildFailed: no such file\n") {
		t.Fatalf("a build that failed:\n%s", out)
	}
	// A reason that says all there is to say has nothing after it.
	out = cliStdout(t, func() {
		describe(resource.Object{Kind: "firewall", Name: "staff", Status: &resource.Status{State: "idle", Reason: "Observing"}})
	})
	if !strings.Contains(out, "Reason:   Observing\n") {
		t.Fatalf("a reason alone:\n%s", out)
	}
	out = cliStdout(t, func() { describe(resource.Object{Kind: "network", Name: "n", Spec: map[string]any{}}) })
	if !strings.Contains(out, "network/n") || strings.Contains(out, "State:") {
		t.Fatalf("bare:\n%s", out)
	}
}

// The help of a kind names its own verbs, and of a flag what to write.
func TestHelpSaysWhatToWrite(t *testing.T) {
	kinds := map[string]*cobra.Command{}
	for _, c := range KindCommands() {
		kinds[c.Name()] = c
	}
	if l := kinds["image"].Long; strings.Contains(l, "edit,") || !strings.Contains(l, "list, show, create, delete (an image is not edited") {
		t.Errorf("image: %s", l)
	}
	if l := kinds["container"].Long; !strings.Contains(l, "The same verbs as every kind: list, show, create, edit, delete;") {
		t.Errorf("container: %s", l)
	}
	usage := func(path ...string) string {
		cmd, _, err := kinds[path[0]].Find(path[1:])
		if err != nil {
			t.Fatal(err)
		}
		return cmd.Flags().FlagUsages()
	}
	for _, c := range []struct {
		usage string
		want  []string
	}{
		{usage("container", "exec"), []string{"--env KEY=value "}},
		{usage("container", "edit"), []string{"--set PATH=value ", "--label KEY=value ", "--copies int ", "--cpus number ", "--port strings ", "--env KEY=value ", "--health path|JSON ",
			"--strategy rolling|recreate ", "--image string ", "--stopped  "}},
		{usage("domain", "create"), []string{"--to name ", "--redirect string ", "--allow strings "}},
		{usage("container", "visits"), []string{"--limit int ", "--since string "}},
		{usage("build", "create"), []string{"--folder JSON "}},
	} {
		for _, w := range c.want {
			if !strings.Contains(c.usage, w) {
				t.Errorf("no %q in:\n%s", w, c.usage)
			}
		}
		if strings.Contains(c.usage, "stringArray") {
			t.Errorf("a type nobody writes in:\n%s", c.usage)
		}
	}
}

func TestResourcesCreateExamples(t *testing.T) {
	for _, k := range resource.Kinds() {
		ex := createExample(k)
		if k.Create && !strings.Contains(ex, resource.Command(k.Name)+" "+makes(k.Name)) {
			t.Errorf("%s: example %q", k.Name, ex)
		}
	}
	if createExample(resource.Kind{Name: "nothing"}) != "" {
		t.Fatal("an example for an unknown kind")
	}
	// Every kind's commands are built, and help works for them.
	for _, cmd := range KindCommands() {
		if cmd.Short == "" || len(cmd.Commands()) < 2 {
			t.Errorf("%s: %q %d", cmd.Name(), cmd.Short, len(cmd.Commands()))
		}
	}
}

// cliTar builds an archive from entries name -> content ("/" at the end of
// a name: a folder).
func cliTar(t *testing.T, entries ...string) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		name, body, _ := strings.Cut(e, "=")
		if strings.HasSuffix(name, "/") {
			tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755})
			continue
		}
		if strings.HasPrefix(body, "->") {
			tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: body[2:]})
			continue
		}
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	tw.Close()
	return &b
}

func TestResourcesUntar(t *testing.T) {
	dir := t.TempDir()
	// Into a folder that exists: the entries go inside it.
	if err := untar(cliTar(t, "app/", "app/a.txt=A", "app/sub/b.txt=B", "app/link=->a.txt"), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "app", "sub", "b.txt")); string(b) != "B" {
		t.Fatalf("into: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "app", "link")); err == nil {
		t.Fatal("a link was written")
	}
	// A new name: the copied folder or file takes it.
	renamed := filepath.Join(dir, "renamed")
	if err := untar(cliTar(t, "app/", "app/a.txt=A"), renamed); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(renamed, "a.txt")); string(b) != "A" {
		t.Fatalf("renamed folder: %q", b)
	}
	file := filepath.Join(dir, "one.txt")
	if err := untar(cliTar(t, "x.txt=X"), file); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "X" {
		t.Fatalf("renamed file: %q", b)
	}
	// Unsafe paths are refused.
	for _, bad := range []string{"../x=1", "/etc/x=1", "a/../../x=1", "..=1"} {
		if err := untar(cliTar(t, bad), filepath.Join(dir, "safe")); err == nil || !strings.Contains(err.Error(), "unsafe path") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// A broken archive, and places that cannot be written.
	if err := untar(strings.NewReader(strings.Repeat("x", 1024)), dir); err == nil {
		t.Fatal("a broken archive was read")
	}
	blocker := filepath.Join(dir, "blocker")
	os.WriteFile(blocker, []byte("x"), 0o600)
	if err := untar(cliTar(t, "d/", "d/x/"), filepath.Join(blocker, "in")); err == nil {
		t.Fatal("a folder under a file")
	}
	if err := untar(cliTar(t, "d/sub/f=1"), filepath.Join(blocker, "in")); err == nil {
		t.Fatal("a file's folder under a file")
	}
	if err := untar(cliTar(t, "d/", "d/f=1"), filepath.Join(dir, "app")); err != nil {
		t.Fatal(err)
	}
	if err := untar(cliTar(t, "d=x", "d/f=1"), filepath.Join(dir, "fileasdir")); err == nil {
		t.Fatal("a file where a folder is")
	}
	if err := untar(cliTar(t, "d/", "d/x/", "d/x=1"), filepath.Join(dir, "dirasfile")); err == nil {
		t.Fatal("a file where a folder is")
	}
	// The body is shorter than the header says.
	var short bytes.Buffer
	tw := tar.NewWriter(&short)
	tw.WriteHeader(&tar.Header{Name: "f", Typeflag: tar.TypeReg, Mode: 0o644, Size: 10000})
	tw.Write([]byte("abc"))
	if err := untar(bytes.NewReader(short.Bytes()), filepath.Join(dir, "short")); err == nil {
		t.Fatal("a cut archive")
	}
}

func TestResourcesTarPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "pack")
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("A"), 0o644)
	os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("B"), 0o644)
	os.Symlink("a.txt", filepath.Join(src, "link"))
	var b bytes.Buffer
	if err := tarPath(src, &b); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	tr := tar.NewReader(&b)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		body, _ := io.ReadAll(tr)
		names[h.Name] = string(body) + h.Linkname
	}
	if names["pack/a.txt"] != "A" || names["pack/sub/b.txt"] != "B" || names["pack/link"] != "a.txt" {
		t.Fatalf("archive: %v", names)
	}
	// Round trip.
	out := t.TempDir()
	b.Reset()
	tarPath(src, &b)
	if err := untar(&b, out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "pack", "sub", "b.txt")); string(got) != "B" {
		t.Fatalf("round trip: %q", got)
	}
	// One file.
	b.Reset()
	if err := tarPath(filepath.Join(src, "a.txt"), &b); err != nil {
		t.Fatal(err)
	}
	if h, err := tar.NewReader(&b).Next(); err != nil || h.Name != "a.txt" {
		t.Fatalf("one file: %v %v", h, err)
	}
	if err := tarPath(filepath.Join(dir, "missing"), &b); err == nil {
		t.Fatal("a missing path")
	}
	// A file that cannot be read.
	if os.Getuid() != 0 {
		locked := filepath.Join(dir, "locked")
		os.MkdirAll(filepath.Join(locked, "inner"), 0o755)
		os.WriteFile(filepath.Join(locked, "secret"), []byte("x"), 0o000)
		if err := tarPath(filepath.Join(locked, "secret"), io.Discard); err == nil {
			t.Fatal("an unreadable file")
		}
		os.Chmod(filepath.Join(locked, "inner"), 0o000)
		defer os.Chmod(filepath.Join(locked, "inner"), 0o755)
		if err := tarPath(locked, io.Discard); err == nil {
			t.Fatal("an unreadable folder")
		}
	}
	// A writer that fails.
	if err := tarPath(src, cliFailWriter{}); err == nil {
		t.Fatal("a failing writer")
	}
}

type cliFailWriter struct{}

func (cliFailWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// tunnel carries a local connection over a WebSocket, and says why the
// server refused one.
func TestResourcesTunnel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "refused") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":{"message":"not allowed here"}}`)
			return
		}
		if strings.Contains(r.URL.Path, "plain") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			typ, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if string(data) == "bye" {
				c.Close(websocket.StatusNormalClosure, "")
				return
			}
			c.Write(r.Context(), typ, append([]byte("echo "), data...))
		}
	}))
	defer srv.Close()
	c, err := NewClient(Settings{Server: srv.URL, Token: "tok", Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	local, remote := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- c.tunnel(ctx, "/echo", remote) }()
	local.Write([]byte("hi"))
	buf := make([]byte, 64)
	n, _ := local.Read(buf)
	if string(buf[:n]) != "echo hi" {
		t.Fatalf("tunnel: %q", buf[:n])
	}
	local.Write([]byte("bye"))
	if err := <-done; err != nil {
		t.Fatalf("closed tunnel: %v", err)
	}
	local.Close()

	// The local side goes away while an answer comes.
	local, remote = net.Pipe()
	go func() { done <- c.tunnel(ctx, "/echo", remote) }()
	local.Write([]byte("x"))
	local.Close()
	if err := <-done; err != nil {
		t.Fatalf("local side closed: %v", err)
	}

	_, remote = net.Pipe()
	if err := c.tunnel(ctx, "/refused", remote); err == nil || err.Error() != "not allowed here" {
		t.Fatalf("refused: %v", err)
	}
	if err := c.tunnel(ctx, "/plain", remote); err == nil {
		t.Fatal("a plain error")
	}
}

// makes is the verb that creates a kind: a container is run.
func makes(kind string) string {
	if kind == "container" {
		return "run"
	}
	return "create"
}

// A container that was just made is followed until it works, or until it is
// clear why it does not.
func TestWaitWorks(t *testing.T) {
	every, most, failed := waitEvery, waitMost, waitFailed
	defer func() { waitEvery, waitMost, waitFailed = every, most, failed }()
	waitEvery, waitMost, waitFailed = time.Millisecond, time.Second, 5*time.Millisecond

	status := func(state, summary, message string) string {
		return fmt.Sprintf(`{"kind":"container","name":"api","spec":{"port":8080},"status":{"state":%q,"summary":%q,"message":%q}}`, state, summary, message)
	}
	undone := `{"kind":"container","name":"api","spec":{"port":8080},"status":{"state":"ready","reason":"RolledBack","summary":"1/1 ready","message":"version 2 was refused: late; version 1 is back in its place"}}`
	updating := `{"kind":"container","name":"api","spec":{"port":8080},"status":{"state":"progressing","reason":"Updating","summary":"0/1 ready, 1 of the version before","message":"copy api-2 stopped (exit code 1)"}}`
	whys := map[string]string{
		"an update that fails": `{"name":"api","works":true,"summary":"0/1 ready, 1 of the version before","path":[{"what":"copies","state":"ok","text":"api: the version before answers"}],"reason":{"text":"the program ended (exit code 1): no such table"}}`,
		"an update undone":     `{"name":"api","works":true,"summary":"1/1 ready","path":[],"refused":{"version":2,"reason":{"text":"late"},"back":1,"now":3}}`,
	}
	for name, c := range map[string]struct {
		answers  []string // the last one is repeated
		out, err string
	}{
		"an update that fails":        {[]string{updating}, "", "the change does not work yet\n\napi    works    0/1 ready, 1 of the version before\n\n  Copies     api: the version before answers  ok\n\nThe new version does not work yet, and the one before goes on answering.\nReason:    the program ended (exit code 1): no such table"},
		"an update undone":            {[]string{updating, undone}, "", "the change was undone, because it did not work\n\napi    works    1/1 ready\n\n\nVersion 2 was refused: late\nVersion 1 is back in its place, as version 3, and works."},
		"undone, and no more is told": {[]string{updating, undone}, "", "version 2 was refused: late; version 1 is back in its place\nLook further: capi container show api"},
		"one before was undone":       {[]string{undone}, "it works: 1/1 ready\ngive it an address: capi domain create shop.example.com --to api\n", ""},
		"works":                       {[]string{status("progressing", "0/1 ready", "downloading"), status("failed", "", "once"), status("ready", "1/1 ready", "")}, "waiting: 0/1 ready downloading\nit works: 1/1 ready\ngive it an address: capi domain create shop.example.com --to api\n", ""},
		"fails":                       {[]string{status("failed", "0/1 ready", "there is no image x")}, "", "Cause:     there is no image x\nTo solve:  capi container edit api --image Y"},
		"slow":                        {[]string{status("progressing", "", "starting")}, "waiting: starting\n", "still starting"},
		"off":                         {[]string{status("stopped", "turned off", "")}, "turned off\n", ""},
		"gone":                        {[]string{`{`}, "", "unexpected"},
		"no state":                    {[]string{`{"kind":"container","name":"api"}`}, "waiting: \n", "still starting"},
	} {
		t.Run(name, func(t *testing.T) {
			waitMost = time.Second
			if strings.Contains(c.err, "still") {
				waitMost = 20 * time.Millisecond
			}
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/actions/why") && whys[name] != "" {
					io.WriteString(w, whys[name])
					return
				}
				if strings.HasSuffix(r.URL.Path, "/actions/why") {
					io.WriteString(w, `{"name":"api","works":false,"summary":"0/1 ready","path":[{"what":"copies","state":"failed","text":"api: 0 of 1"}],
						"reason":{"text":"no image"},"cause":{"text":"there is no image x"},"solve":{"text":"choose another","command":"capi container edit api --image Y"}}`)
					return
				}
				io.WriteString(w, c.answers[min(n, len(c.answers)-1)])
				n++
			}))
			defer srv.Close()
			client, err := NewClient(Settings{Server: srv.URL, Token: "tok", Workspace: "w"})
			if err != nil {
				t.Fatal(err)
			}
			out := cliStdout(t, func() { err = waitWorks(context.Background(), client, "container", "api") })
			if name != "no state" && out != c.out {
				t.Errorf("said %q, want %q", out, c.out)
			}
			if (err == nil) != (c.err == "") || (err != nil && !strings.Contains(err.Error(), c.err)) {
				t.Errorf("error %v, want %q", err, c.err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client, _ := NewClient(Settings{Server: "http://127.0.0.1:1", Token: "tok", Workspace: "w"})
	if err := waitWorks(ctx, client, "container", "api"); err == nil {
		t.Error("waited with nobody asking")
	}
}

// Templates are a table that says what each asks for, and what one wrote is
// told one thing per line.
func TestTemplatesAreShownPlainly(t *testing.T) {
	list := []any{map[string]any{"template": "blog", "help": "a site", "with": map[string]any{"database": map[string]any{"help": "its database"}}}}
	out := cliStdout(t, func() {
		_ = printAction("templates", list, "")
		_ = printAction("templates", []any{}, "")
		_ = printOutcomes([]outcome{{Kind: "container", Name: "db", Action: "created", DryRun: true, Filled: []desk.Filled{{What: "image", Value: "postgres:17"}, {What: "port", Value: "5432"}}}}, "")
	})
	for _, want := range []string{"TEMPLATE", "--with database=NAME: its database", "this server has no templates",
		"container/db would be created\n  written by the template:\n  image postgres:17\n  port 5432\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// show follows the path: a mark a stop, then what is wrong and what to do.
func TestWhyIsShownPlainly(t *testing.T) {
	answer := func(raw string) string {
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		return cliStdout(t, func() { _ = printAction("why", v, "") })
	}
	got := answer(`{"name":"site","works":false,"summary":"stopped","path":[{"what":"domain","state":"ok","text":"shop.example.com"},{"what":"https","state":"note","text":"off"},{"what":"copies","state":"off","text":"site is turned off"}],
		"solve":{"text":"make it listen"},"lines":["bye"]}`)
	want := "site    OFF    stopped\n\n  Domain     shop.example.com    ok\n  HTTPS      off\n  Copies     site is turned off  OFF\n\nTo solve:  make it listen\n\nThe last lines it wrote:\n  bye\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	if got := answer(`{"name":"site","works":false,"summary":"0/1 ready","path":[{"what":"copies","state":"starting","text":"site: 0 of 1"}]}`); !strings.HasPrefix(got, "site    starting    0/1 ready\n") {
		t.Errorf("starting: %q", got)
	}
	if got := answer(`{"name":"site","works":true,"summary":"1/1","path":[]}`); got != "site    works    1/1\n\n" {
		t.Errorf("works: %q", got)
	}
	// An update that was undone is told apart from what works.
	got = answer(`{"name":"site","works":true,"summary":"1/1 ready","path":[{"what":"copies","state":"ok","text":"site: 1 of 1"}],
		"refused":{"version":5,"reason":{"text":"the program ended (exit code 1): no such table"},"lines":["starting","no such table"],"back":4,"now":6}}`)
	want = "site    works    1/1 ready\n\n  Copies     site: 1 of 1  ok\n\nVersion 5 was refused: the program ended (exit code 1): no such table\nVersion 4 is back in its place, as version 6, and works.\n\nThe last lines version 5 wrote:\n  starting\n  no such table\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	got = answer(`{"name":"site","works":false,"summary":"0/1 ready","path":[],"lines":["bye"],"refused":{"version":5,"reason":{"text":"no copy was ready within 10m0s"},"back":4,"now":6}}`)
	want = "site    NOT WORKING    0/1 ready\n\n\n\nThe last lines it wrote:\n  bye\n\nVersion 5 was refused: no copy was ready within 10m0s\nVersion 4 is back in its place, as version 6.\n"
	if got != want {
		t.Errorf("said:\n%s\nwant:\n%s", got, want)
	}
	out := cliStdout(t, func() {
		_ = printAction("stop", map[string]any{"kind": "container", "name": "db", "action": "updated"}, "")
		_ = printAction("start", map[string]any{"kind": "container", "name": "db", "action": "unchanged"}, "")
		_ = printOutcomes([]outcome{{Kind: "container", Name: "db", Action: "deleted", Domains: []string{"x.example.com"}}}, "")
	})
	if out != "container/db turned off\ncontainer/db already turned on\ncontainer/db deleted\n  x.example.com leads to it, and will answer nothing until told where to lead\n" {
		t.Errorf("said:\n%s", out)
	}
}

// In a check run a step is told as what it was: done, only planned, not
// run at all, or failed.
func TestStepOfACheckRun(t *testing.T) {
	changed := map[string][]map[string]any{"main": {{"changed": true, "action": "created"}}}
	same := map[string][]map[string]any{"main": {{"changed": false}, {"changed": false}}}
	for _, c := range []struct {
		r         nodeRun
		has, lack string
	}{
		{nodeRun{Status: "success", Output: changed}, "ok   Save", "not done"},
		{nodeRun{Status: "success", Output: changed, DurationMs: 340}, " 340ms ", "0s"},
		{nodeRun{Status: "success", Output: changed, DurationMs: 200_040}, " 3m20s ", "200040ms"},
		{nodeRun{Status: "success", Check: "planned", Output: changed}, "plan Save", "item(s)"},
		{nodeRun{Status: "success", Check: "planned", Output: same}, "2 item(s)", "plan"},
		{nodeRun{Status: "success", Check: "skipped", Output: same}, "skip Save", "item(s)"},
		{nodeRun{Status: "error", Check: "planned", Error: "no table orders"}, "no table orders", "plan"},
	} {
		c.r.NodeName = "Save"
		if got := c.r.line(); !strings.Contains(got, c.has) || strings.Contains(got, c.lack) {
			t.Errorf("%+v: %q", c.r, got)
		}
	}
}
