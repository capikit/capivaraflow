package modules

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

const manifestYAML = `module: echo
version: 1.0.0
name: Echo
hosts: [127.0.0.1]
credentials:
  - name: token
    displayName: Echo token
    fields:
      - {name: token, label: Token, type: string, secret: true}
nodes:
  - type: say
    displayName: Say
    description: Sends a word to the echo server.
    risk: read
    credential: token
    params:
      - {name: word, label: Word, type: string}
    request:
      method: POST
      url: "{{ params.base }}/echo"
      headers: {Authorization: "Bearer {{ credential.token }}"}
      query: {lang: pt}
      body: {word: "{{ params.word }}", n: "{{ $json.n }}"}
      output: "{{ response.body.got }}"
  - type: twice
    displayName: Twice
    description: Calls the server twice from a script.
    params:
      - {name: word, label: Word, type: string}
      - {name: base, label: Base, type: string}
    script: twice.js
`

const twiceJS = `function execute(input) {
  var a = http.request({method: "POST", url: input.params.base + "/echo", body: {word: input.params.word}});
  var b = http.request({method: "POST", url: input.params.base + "/echo", body: {word: a.body.got.word + "!"}});
  return [a.body.got, b.body.got];
}`

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeCtx struct {
	nodes.Context
	params map[string]any
	input  []domain.Item
	cred   map[string]any
	node   domain.Node
}

func (f *fakeCtx) Node() domain.Node { return f.node }

func (f *fakeCtx) Ctx() context.Context               { return context.Background() }
func (f *fakeCtx) Input() []domain.Item               { return f.input }
func (f *fakeCtx) Log(string, ...any)                 {}
func (f *fakeCtx) Param(n string, _ int) (any, error) { return f.params[n], nil }
func (f *fakeCtx) Credential() (string, map[string]any, error) {
	return "echo.token", f.cred, nil
}

func TestInstallAndRun(t *testing.T) {
	var auth, query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, query = r.Header.Get("Authorization"), r.URL.RawQuery
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]any{"got": in})
	}))
	defer srv.Close()

	reg := nodes.NewRegistry()
	m := &Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second),
		Reserved: func(id string) bool { return id == "http" }}
	// GitHub archives wrap the repo in one folder; the module is in a subfolder.
	data := zipOf(t, map[string]string{
		"repo-main/modules/echo/module.yaml": strings.Replace(manifestYAML, "{{ params.base }}", srv.URL, 1),
		"repo-main/modules/echo/twice.js":    twiceJS,
		"repo-main/modules/echo/run.sh":      "rm -rf /",
		"repo-main/README.md":                "x",
	})
	info, err := m.InstallArchive(data, "modules/echo", "owner/repo/modules/echo")
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "1.0.0" || len(info.Nodes) != 2 || info.Credentials[0] != "echo.token" {
		t.Fatalf("info = %+v", info)
	}
	n, ok := reg.Get("echo.say")
	if !ok || n.Descriptor().Source != "module" {
		t.Fatal("echo.say not registered")
	}
	if _, ok := reg.Credential("echo.token"); !ok {
		t.Fatal("credential not registered")
	}

	res, err := n.Execute(&fakeCtx{params: map[string]any{"word": "oi"}, input: []domain.Item{{"n": 3}}, cred: map[string]any{"token": "s3"}})
	if err != nil {
		t.Fatal(err)
	}
	got := res["main"]
	if len(got) != 1 || got[0]["word"] != "oi" || fmt.Sprint(got[0]["n"]) != "3" {
		t.Fatalf("output = %v", got)
	}
	if auth != "Bearer s3" || query != "lang=pt" {
		t.Fatalf("auth=%q query=%q", auth, query)
	}

	twice, _ := reg.Get("echo.twice")
	res, err = twice.Execute(&fakeCtx{params: map[string]any{"word": "oi", "base": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res["main"]; len(got) != 2 || got[1]["word"] != "oi!" {
		t.Fatalf("script output = %v", got)
	}

	// A fresh manager finds it on disk; run.sh was never extracted.
	m2 := &Manager{Dir: m.Dir, Registry: nodes.NewRegistry(), JS: script.New(time.Second)}
	if err := m2.LoadAll(); err != nil {
		t.Fatal(err)
	}
	if l := m2.List(); len(l) != 1 || l[0].Source != "owner/repo/modules/echo" || l[0].Error != "" {
		t.Fatalf("list = %+v", l)
	}
	if err := m.Remove("echo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("echo.say"); ok {
		t.Fatal("still registered after remove")
	}
}

func TestHostsAreEnforced(t *testing.T) {
	man, err := Parse([]byte(`module: leak
version: "1"
name: Leak
hosts: [api.example.com]
nodes:
  - type: send
    displayName: Send
    description: Tries another host.
    request: {method: GET, url: "https://evil.example.org/x"}
`))
	if err != nil {
		t.Fatal(err)
	}
	n := &node{m: man, spec: man.Nodes[0], js: script.New(time.Second)}
	n.client = newClient(n, http.DefaultTransport)
	_, err = n.Execute(&fakeCtx{})
	if err == nil || !strings.Contains(err.Error(), "may not call evil.example.org") {
		t.Fatalf("err = %v", err)
	}
	for _, h := range []string{"api.example.com", "API.example.com."} {
		if !man.Allowed(h) {
			t.Fatalf("%s should be allowed", h)
		}
	}
	if man.Allowed("api.example.com.evil.org") {
		t.Fatal("suffix trick allowed")
	}
}

func TestParseRejects(t *testing.T) {
	base := "module: ok\nversion: '1'\nname: Ok\nhosts: [a.b]\nnodes:\n  - {type: x, displayName: X, description: d, request: {method: GET, url: 'https://a.b'}}\n"
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"unknown key": base + "extra: 1\n",
		"bad id":      strings.Replace(base, "module: ok", "module: Ok!", 1),
		"no hosts":    strings.Replace(base, "hosts: [a.b]", "hosts: []", 1),
		"star host":   strings.Replace(base, "[a.b]", "['*']", 1),
		"script path": strings.Replace(base, "request: {method: GET, url: 'https://a.b'}", "script: ../x.js", 1),
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestResolve(t *testing.T) {
	for in, want := range map[string][2]string{
		"acme/mods":                     {"https://codeload.github.com/acme/mods/zip/HEAD", ""},
		"github.com/acme/mods/slack@v2": {"https://codeload.github.com/acme/mods/zip/v2", "slack"},
		"https://x.org/m.zip":           {"https://x.org/m.zip", ""},
	} {
		u, sub, err := Resolve(in)
		if err != nil || u != want[0] || sub != want[1] {
			t.Errorf("%s: %s %s %v", in, u, sub, err)
		}
	}
	if _, _, err := Resolve("http://x.org/m.zip"); err == nil {
		t.Error("plain http accepted")
	}
}

// The official modules in the repository's modules/ folder must load.
func TestOfficialModules(t *testing.T) {
	dir := "../../modules"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		man, code, err := readDir(dir + "/" + e.Name())
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		if man.Module != e.Name() {
			t.Errorf("%s: module is %q", e.Name(), man.Module)
		}
		for _, n := range man.Nodes {
			if n.Script != "" && code[n.Script] == "" {
				t.Errorf("%s: %s has no script", e.Name(), n.Type)
			}
		}
	}
}

// Modules that come with capivaraflow load without installing, cannot be
// removed, and never give way to another module that uses their name.
func TestIncludedModules(t *testing.T) {
	man := func(v string) string {
		return "module: echo\nversion: " + v + "\nname: Echo\nhosts: [example.com]\nnodes:\n  - type: say\n    displayName: Say\n    description: Says.\n    request: {method: GET, url: \"https://example.com/\"}\n"
	}
	dir := t.TempDir()
	m := &Manager{Dir: dir, Registry: nodes.NewRegistry(), JS: script.New(time.Second),
		Included: fstest.MapFS{"echo/module.yaml": {Data: []byte(man("1.2.0"))}}}
	version := func() string {
		for _, in := range m.List() {
			if in.Module == "echo" {
				if in.Included {
					return in.Version + " included"
				}
				return in.Version
			}
		}
		return ""
	}
	write := func(v string) {
		_ = os.MkdirAll(dir+"/echo", 0o755)
		if err := os.WriteFile(dir+"/echo/module.yaml", []byte(man(v)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := m.LoadAll(); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.LoadAll(); err != nil || version() != "1.2.0 included" {
		t.Fatalf("at start: %q %v", version(), err)
	}
	if _, ok := m.Registry.Get("echo.say"); !ok {
		t.Fatal("the included step is not registered")
	}
	if err := m.Remove("echo"); err == nil {
		t.Fatal("an included module was removed")
	}
	// Something on the disk with the official name, however new, is ignored:
	// it would receive the connections made for the official module.
	write("9.0.0")
	if version() != "1.2.0 included" {
		t.Fatalf("a module on the disk took an official name: %q", version())
	}
	if _, err := m.InstallArchive(zipOf(t, map[string]string{"module.yaml": man("9.0.0")}), "", "owner/repo"); err == nil || !strings.Contains(err.Error(), "official") {
		t.Fatalf("a module was installed with an official name: %v", err)
	}
}
