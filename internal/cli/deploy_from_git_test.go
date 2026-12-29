package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/orchestrator"
)

// gitHost is a made-up git host with one private repository, harbor/shop:
// the files of each commit, for whoever sends the token.
type gitHost struct {
	*httptest.Server
	mu      sync.Mutex
	commits map[string]map[string]string
}

const gitToken = "made-up-token"

func newGitHost(t *testing.T) *gitHost {
	h := &gitHost{commits: map[string]map[string]string{}}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		commit, ok := strings.CutPrefix(r.URL.Path, "/api/v3/repos/harbor/shop/tarball/")
		h.mu.Lock()
		files := h.commits[commit]
		h.mu.Unlock()
		if !ok || files == nil || r.Header.Get("Authorization") != "Bearer "+gitToken {
			http.NotFound(w, r)
			return
		}
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		for name, text := range files {
			_ = tw.WriteHeader(&tar.Header{Name: "shop/" + name, Mode: 0o644, Size: int64(len(text)), Typeflag: tar.TypeReg})
			_, _ = tw.Write([]byte(text))
		}
		_ = tw.Close()
		_ = gz.Close()
	}))
	t.Cleanup(h.Close)
	return h
}

// push puts a commit in the repository and tells the server of it, as the
// host's webhook does. It answers how the run it started ended.
func (h *gitHost) push(m *machine, ws, commit string, files map[string]string) map[string]any {
	m.t.Helper()
	h.mu.Lock()
	h.commits[commit] = files
	h.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"ref": "refs/heads/main", "after": commit, "repository": map[string]any{
		"full_name": "harbor/shop", "html_url": h.URL + "/harbor/shop", "clone_url": h.URL + "/harbor/shop.git"}})
	mac := hmac.New(sha256.New, []byte("made-up-secret"))
	mac.Write(body)
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+m.port+"/webhook/shop-code", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	id := str(out, "executionId")
	if id == "" {
		m.t.Fatalf("the push started no run: %d %v", res.StatusCode, out)
	}
	for range 600 {
		run := m.call("GET", "/workspaces/"+ws+"/executions/"+id, nil)
		if s := str(run, "status"); s != "queued" && s != "running" {
			return run
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.t.Fatal("the run did not end")
	return nil
}

// told is what each step of a run passed on, by its name.
func told(run map[string]any) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	steps, _ := run["nodeRuns"].([]any)
	for _, s := range steps {
		s := s.(map[string]any)
		ports, _ := s["output"].(map[string]any)
		items, _ := ports["main"].([]any)
		for _, it := range items {
			out[str(s, "nodeName")] = append(out[str(s, "nodeName")], it.(map[string]any))
		}
	}
	return out
}

func whatHappened(run map[string]any) string {
	b, _ := json.MarshalIndent(run["nodeRuns"], "", "  ")
	return fmt.Sprintf("%s %s\n%s", str(run, "status"), str(run, "error"), b)
}

// The workflow that puts a repository on the air, as the guide writes it and
// with what a person fills in: a push to main gets the code, applies what its
// files say, builds the image and restarts the container.
const (
	getCode = `workflow: Update the shop
steps:
  - name: When the code changes
    type: trigger.git
    with: {provider: github, path: shop-code, branches: main, secret: made-up-secret}
  - name: Get the code
    type: git.fetch
    connection: GitHub
    with: {volume: shop-code, provider: github}
`
	// The build's own file first, so that the image is of this push before
	// the container is told to be what this push says.
	applyBuild = `  - name: How the image is made
    type: infra.apply
    with: {volume: shop-code, folder: src/deploy/build.yaml}
`
	buildImage = `  - name: Build image
    type: image.build
    with: {image: shop}
`
	applyFolder = `  - name: What the repository says
    type: infra.apply
    with: {volume: shop-code, folder: src/deploy}
`
	restart = `  - name: Put it to work
    type: infra.action
    with: {kind: container, name: shop, action: restart}
`
)

// shopCode is a commit: a program that serves, with a greeting in its
// image, and the files that say what runs. Its health check asks for a file
// of the image.
func shopCode(greeting, setting, needs string) map[string]string {
	return map[string]string{
		"Dockerfile":   "FROM " + containertest.Image + "\nCOPY greeting.txt /greeting.txt\nCOPY " + needs + " /" + needs + "\n",
		"greeting.txt": greeting,
		needs:          "here",
		"deploy/build.yaml": `kind: build
name: shop
context: {volume: shop-code, path: src, dockerfile: Dockerfile}
`,
		"deploy/shop.yaml": `kind: container
name: shop
image: local/shop
port: 8080
progressDeadlineSec: 5
stopTimeoutSec: 1
health:
  readiness: {command: [/bin/app, exists, /` + needs + `], periodSec: 1}
env:
  GREETING: ` + setting + `
---
kind: domain
name: shop.example.com
to: shop
`,
	}
}

// A push to a private repository updates the program and everything the
// repository's files say of it: the first one makes it all, the next
// changes the code and its definition, and one that changes neither says so.
func TestDeployFromGit(t *testing.T) {
	ready := orchestrator.MinReady
	orchestrator.MinReady = 500 * time.Millisecond
	t.Cleanup(func() { orchestrator.MinReady = ready })
	host := newGitHost(t)
	m := newMachine(t)
	containertest.EngineAt(t, filepath.Join(m.data, "containers")) // removes the containers when the test ends
	t.Setenv("CAPIVARAFLOW_OUTBOUND_ALLOW", "127.0.0.1/32")
	m.start(crypto.GenerateKey())
	const email, password = "ana@example.com", "a long enough password"
	m.call("POST", "/setup", map[string]any{"name": "Ana Lima", "email": email, "password": password})
	m.call("POST", "/auth/login", map[string]any{"email": email, "password": password})
	ws := str(m.call("GET", "/workspaces", nil)["items"].([]any)[0].(map[string]any), "id")
	m.call("POST", "/workspaces/"+ws+"/credentials", map[string]any{"type": "httpBearer", "name": "GitHub", "data": map[string]any{"token": gitToken}})
	t.Setenv("CAPIVARAFLOW_SERVER", "http://127.0.0.1:"+m.port)
	t.Setenv("CAPIVARAFLOW_TOKEN", str(m.call("POST", "/api-keys", map[string]any{"name": "laptop"}), "token"))
	t.Setenv("CAPIVARAFLOW_WORKSPACE", ws)

	publish := func(steps ...string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "deploy.yaml")
		if err := os.WriteFile(file, []byte(strings.Join(steps, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := capi(context.Background(), "apply", "-f", file, "--publish"); err != nil {
			t.Fatal(err)
		}
	}
	// deployed checks that a push went well and that the program is the one
	// it brought, and answers what each step passed on.
	deployed := func(run map[string]any, greeting, setting string) map[string][]map[string]any {
		t.Helper()
		if str(run, "status") != "success" {
			t.Fatalf("the run: %s", whatHappened(run))
		}
		c := m.call("GET", "/workspaces/"+ws+"/infra/container/shop", nil)
		if state := c["status"].(map[string]any)["state"]; state != "ready" || c["env"].(map[string]any)["GREETING"] != setting {
			t.Fatalf("the container is %v with %v, want %s", state, c["env"], setting)
		}
		out := m.call("POST", "/workspaces/"+ws+"/infra/container/shop/actions/exec", map[string]any{"args": map[string]any{"command": []string{"/bin/app", "cat", "/greeting.txt"}}})
		if !strings.Contains(fmt.Sprint(out), greeting) {
			t.Fatalf("the program answers %v, want the code of %q", out, greeting)
		}
		return told(run)
	}
	did := func(items []map[string]any) string {
		var out []string
		for _, it := range items {
			out = append(out, fmt.Sprintf("%v/%v %v", it["kind"], it["name"], it["action"]))
		}
		return strings.Join(out, ", ")
	}

	const all = "build/shop %[1]s, container/shop %[2]s, domain/shop.example.com %[1]s"
	publish(getCode, applyBuild, buildImage, applyFolder, restart)
	got := deployed(host.push(m, ws, "c1", shopCode("one", "first", "one.txt")), "one", "first")
	if a, b := did(got["How the image is made"]), did(got["What the repository says"]); a != "build/shop created" || b != "build/shop unchanged, container/shop created, domain/shop.example.com created" {
		t.Errorf("the first push: %s; %s", a, b)
	}
	// Three things applied lead to one restart.
	if r := got["Put it to work"]; len(r) != 1 || r[0]["state"] != "ready" {
		t.Errorf("after the files: %v", r)
	}

	// The program and its definition, which the image before could not run.
	got = deployed(host.push(m, ws, "c2", shopCode("two", "second", "two.txt")), "two", "second")
	if d := did(got["What the repository says"]); d != fmt.Sprintf(all, "unchanged", "updated") {
		t.Errorf("a push that changes the program and its definition: %s", d)
	}
	if it := got["What the repository says"][1]; !strings.Contains(fmt.Sprint(it["detail"]), "~ env.GREETING: \"first\" -> \"second\"") || it["state"] != "ready" || it["file"] != "shop.yaml" {
		t.Errorf("what it says of the container: %v", it)
	}

	got = deployed(host.push(m, ws, "c3", shopCode("two", "second", "two.txt")), "two", "second")
	if d := did(got["What the repository says"]); d != fmt.Sprintf(all, "unchanged", "unchanged") {
		t.Errorf("a push that changes nothing: %s", d)
	}

	// The changes are in the activity as the workflow's, on behalf of who
	// published it.
	var changes []string
	for _, e := range m.call("GET", "/workspaces/"+ws+"/audit?action=infra.container.updated", nil)["items"].([]any) {
		e := e.(map[string]any)
		changes = append(changes, fmt.Sprintf("%v %v for %v: %v", e["actor"], e["details"].(map[string]any)["node"], e["userName"], e["targetName"]))
	}
	if strings.Join(changes, ", ") != "workflow What the repository says for Ana Lima: shop" {
		t.Errorf("the activity: %q", changes)
	}

	// A file with a mistake stops the run before anything changed, and says
	// where the mistake is.
	broken := shopCode("three", "third", "two.txt")
	broken["deploy/shop.yaml"] = strings.Replace(broken["deploy/shop.yaml"], "port: 8080", "port: many", 1)
	run := host.push(m, ws, "c4", broken)
	if e := fmt.Sprint(run["nodeRuns"]); str(run, "status") != "error" || !strings.Contains(e, "shop.yaml, document 1 (container/shop): ") {
		t.Errorf("a file with a mistake: %s", whatHappened(run))
	}

	// One step fewer, from nothing again: the container is made before its
	// image, and starts once it is built.
	for _, ref := range []string{"domain/shop.example.com", "container/shop", "build/shop"} {
		m.call("DELETE", "/workspaces/"+ws+"/infra/"+ref, nil)
	}
	publish(getCode, applyFolder, buildImage, restart)
	got = deployed(host.push(m, ws, "c5", shopCode("five", "fifth", "five.txt")), "five", "fifth")
	if d := did(got["What the repository says"]); d != fmt.Sprintf(all, "created", "created") || len(got["Build image"]) != 1 || len(got["Put it to work"]) != 1 {
		t.Errorf("the first push, applied before the build: %s; %v; %v", d, got["Build image"], got["Put it to work"])
	}
	// Then a definition that needs the code of its own push stops there: the
	// version before stays, and the step says what to do.
	run = host.push(m, ws, "c6", shopCode("six", "sixth", "six.txt"))
	if e := fmt.Sprint(run["nodeRuns"]); str(run, "status") != "error" || !strings.Contains(e, "Put the step Build image before this one") {
		t.Errorf("a definition the old image cannot run: %s", whatHappened(run))
	}
}
