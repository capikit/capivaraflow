package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/crypto"
)

// signUp makes the first administrator of a server, signs in and returns the
// workspace.
func (m *machine) signUp() (ws string) {
	m.t.Helper()
	const email, password = "ana@example.com", "a long enough password"
	m.call("POST", "/setup", map[string]any{"name": "Ana", "email": email, "password": password})
	m.signIn()
	return str(m.call("GET", "/workspaces", nil)["items"].([]any)[0].(map[string]any), "id")
}

func (m *machine) signIn() {
	m.t.Helper()
	m.call("POST", "/auth/login", map[string]any{"email": "ana@example.com", "password": "a long enough password"})
}

// backup makes one and returns its file.
func (m *machine) backup() string {
	m.t.Helper()
	m.call("POST", "/backups", nil)
	for range 100 {
		b := m.call("GET", "/backups", nil)
		if e := str(b, "lastError"); e != "" {
			m.t.Fatal(e)
		}
		if items, _ := b["backups"].([]any); len(items) > 0 {
			return filepath.Join(m.data, "backups", str(items[0].(map[string]any), "name"))
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.t.Fatal("no backup was made")
	return ""
}

// inside runs the test program in a container of the workspace, once it
// takes commands, and returns what it says.
func (m *machine) inside(ws, name string, args ...string) string {
	m.t.Helper()
	raw, _ := json.Marshal(map[string]any{"cmd": append([]string{"/bin/app"}, args...)})
	var said string
	for range 100 {
		req, _ := http.NewRequest("POST", "http://127.0.0.1:"+m.port+"/api/v1/workspaces/"+ws+"/infra/container/"+name+"/exec", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		res, err := m.http.Do(req)
		if err != nil {
			m.t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if said = string(b); res.StatusCode == http.StatusOK && strings.Contains(said, `"exitCode":0`) {
			return said
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.t.Fatalf("%s %v: %s", name, args, said)
	return ""
}

// A container goes on running while the server is stopped for a restore. When
// the backup holds its volume, the restore stops it, and capivaraflow starts it
// again on the files that came back.
func TestRestoreGivesRunningContainersTheirFilesBack(t *testing.T) {
	key := crypto.GenerateKey()
	m := newMachine(t)
	root := filepath.Join(m.data, "containers")
	eng := containertest.EngineAt(t, root)
	stop := m.start(key)
	ws := m.signUp()
	if err := eng.ImageStore().Tag(containertest.Image, "local/shop", ws); err != nil {
		t.Fatal(err)
	}
	m.call("POST", "/workspaces/"+ws+"/infra/volume", map[string]any{"kind": "volume", "name": "orders"})
	m.call("POST", "/workspaces/"+ws+"/infra/container", map[string]any{"kind": "container", "name": "shop", "image": "local/shop", "volumes": []string{"orders:/data"}})
	t.Cleanup(func() { // nothing outlives the test, whatever happened in it
		dirs, _ := filepath.Glob(filepath.Join(root, "volumes", "*_orders"))
		for _, d := range dirs {
			_, _ = container.StopUsing(root, []string{filepath.Base(d)})
		}
	})
	m.inside(ws, "shop", "write", "/data/kept", "the order")
	file := m.backup()
	m.inside(ws, "shop", "write", "/data/kept", "a later order")
	stop()

	m.env(key)
	out := runCLI(t, "local", "restore", file, "--yes")
	if !strings.Contains(out, "_orders (the containers that use them stop") || !strings.Contains(out, "Stopped meanwhile, and started again by capivaraflow: shop-") {
		t.Errorf("the restore says:\n%s", out)
	}
	stop = m.start(key)
	m.signIn()
	if got := m.inside(ws, "shop", "cat", "/data/kept"); !strings.Contains(got, "the order") {
		t.Errorf("the container has %s", got)
	}
	if out := runCLI(t, "local", "restore", file, "--yes"); strings.Contains(out, "Restored") {
		t.Errorf("restored under a running server:\n%s", out)
	}
	m.call("DELETE", "/workspaces/"+ws+"/infra/container/shop", nil)
	stop()
}

// A copy of a server opened with --paused can be looked at: its programs stay
// off, and it says so. Opened without it, they start.
func TestPausedCopy(t *testing.T) {
	key := crypto.GenerateKey()
	from := newMachine(t)
	eng := containertest.EngineAt(t, filepath.Join(from.data, "containers"))
	stop := from.start(key)
	ws := from.signUp()
	if err := eng.ImageStore().Tag(containertest.Image, "local/shop", ws); err != nil {
		t.Fatal(err)
	}
	from.call("POST", "/workspaces/"+ws+"/infra/container", map[string]any{"kind": "container", "name": "shop", "image": "local/shop"})
	from.inside(ws, "shop", "cat", "/proc/self/comm")
	if me := from.call("GET", "/auth/me", nil); me["paused"] != nil {
		t.Errorf("a server that works says it is paused: %v", me["paused"])
	}
	file := from.backup()
	from.call("DELETE", "/workspaces/"+ws+"/infra/container/shop", nil)
	stop()

	to := newMachine(t)
	to.env(key)
	if err := capi(t.Context(), "local", "restore", file, "--yes"); err != nil {
		t.Fatal(err)
	}
	stop = to.start(key, "--paused")
	to.signIn()
	if me := to.call("GET", "/auth/me", nil); me["paused"] != true {
		t.Errorf("a paused server says %v", me["paused"])
	}
	if running, _ := filepath.Glob(filepath.Join(to.data, "containers", "run", "*")); len(running) > 0 {
		t.Errorf("a paused server started %v", running)
	}
	stop()
	stop = to.start(key)
	to.signIn()
	to.inside(ws, "shop", "cat", "/proc/self/comm")
	to.call("DELETE", "/workspaces/"+ws+"/infra/container/shop", nil)
	stop()
}
