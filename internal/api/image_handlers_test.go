package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	// Here, not in the test that needs it: a connection an earlier test left
	// may still read it.
	pingEvery = 50 * time.Millisecond
	os.Exit(m.Run())
}

// The terminal sends a folder and a Dockerfile; the server builds it on
// the built-in engine and streams the output back.
func TestBuildUploadFromTerminal(t *testing.T) {
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := New(Deps{Store: st, Containers: eng, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := chi.NewRouter()
	r.Post("/api/v1/workspaces/{ws}/images/build", s.buildUpload)
	srv := httptest.NewServer(r)
	defer srv.Close()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi from the context"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.env"), []byte("nope"), 0o644)
	os.WriteFile(filepath.Join(dir, ".dockerignore"), []byte("*.env\n"), 0o644)
	c, err := ctl.NewClient(ctl.Settings{Server: srv.URL, Token: "t", Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	dockerfile := "FROM " + containertest.Image + "\nCOPY . /ctx/\nRUN [\"/bin/app\", \"cat\", \"/ctx/hello.txt\"]\n"
	var out bytes.Buffer
	if err := c.Build(context.Background(), dir, true, map[string]string{"name": "from-cli", "dockerfile": dockerfile}, &out); err != nil {
		t.Fatalf("build: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "hi from the context") || !strings.Contains(out.String(), "built local/from-cli:latest") || strings.Count(out.String(), "built ") != 1 {
		t.Fatalf("output:\n%s", out.String())
	}
	imgs, _ := eng.Images(context.Background())
	found := false
	for _, im := range imgs {
		for _, tag := range im.Tags {
			found = found || tag == "local/from-cli:latest"
		}
	}
	if !found {
		t.Fatalf("image not tagged: %+v", imgs)
	}
	// .dockerignore kept the secret out.
	bad := "FROM " + containertest.Image + "\nCOPY . /ctx/\nRUN [\"/bin/app\", \"cat\", \"/ctx/secret.env\"]\n"
	out.Reset()
	if err := c.Build(context.Background(), dir, true, map[string]string{"name": "from-cli", "dockerfile": bad}, &out); err != nil || !strings.Contains(out.String(), "secret.env: missing") {
		t.Fatalf("an ignored file reached the build (%v):\n%s", err, out.String())
	}
}

func TestExecContainer(t *testing.T) {
	eng := containertest.Engine(t)
	ctx := context.Background()
	if _, err := eng.Run(ctx, container.Spec{Name: "box", Image: containertest.Image,
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: "ws"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Run(ctx, container.Spec{Name: "theirs", Image: containertest.Image,
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: "other"}}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.Migrate(ctx)
	s := New(Deps{Store: st, Containers: eng, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := chi.NewRouter()
	r.Post("/w/{ws}/c/{cid}/exec", s.execContainer)
	srv := httptest.NewServer(r)
	defer srv.Close()
	post := func(cid, body string) string {
		resp, err := http.Post(srv.URL+"/w/ws/c/"+cid+"/exec", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	out := post("box", `{"cmd":["/bin/app","echo","a","b"]}`)
	if !strings.Contains(out, `{"stream":"stdout","text":"out: a b\n"}`) || !strings.Contains(out, `"stream":"stderr"`) || !strings.HasSuffix(out, "{\"exitCode\":0}\n") {
		t.Fatalf("exec answer:\n%s", out)
	}
	// What is not text comes as base64, and a letter is never cut in two.
	if out := post("box", `{"cmd":["/bin/app","flood","0"]}`); !strings.Contains(out, `{"stream":"stdout","text":"z"}`) {
		t.Fatalf("one letter:\n%s", out)
	}
	rec := httptest.NewRecorder()
	nd := &ndjsonWriter{mu: new(sync.Mutex), w: rec, stream: "stdout"}
	for _, part := range []string{"ação", "\xc3", "\xa3o", "\xff\x00", "fim\xe2\x82"} {
		if n, err := io.WriteString(nd, part); err != nil || n != len(part) {
			t.Fatalf("%q: %d %v", part, n, err)
		}
	}
	_ = nd.send(nd.rest)
	want := `{"stream":"stdout","text":"ação"}
{"stream":"stdout","text":"ão"}
{"base64":"/wA=","stream":"stdout"}
{"stream":"stdout","text":"fim"}
{"base64":"4oI=","stream":"stdout"}
`
	if rec.Body.String() != want {
		t.Fatalf("lines:\n%s", rec.Body)
	}
	if out := post("box", `{"cmd":["/bin/app","exit"]}`); !strings.HasSuffix(out, "{\"exitCode\":7}\n") {
		t.Fatalf("exit code:\n%s", out)
	}
	if out := post("theirs", `{"cmd":["/bin/app","echo"]}`); strings.Contains(out, "exitCode") {
		t.Fatalf("ran in another workspace's container:\n%s", out)
	}
}
