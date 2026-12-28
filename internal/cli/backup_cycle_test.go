package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/app"
	"capivaraflow/internal/config"
	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/crypto"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	// The server under test starts its roles with this same program: they
	// are capi then, not the tests once more.
	if len(os.Args) > 2 && os.Args[1] == "local" && os.Args[2] == "role" {
		if err := Execute(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// machine is a data folder with the server that runs on it.
type machine struct {
	t    *testing.T
	data string
	port string
	http *http.Client
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	jar, _ := cookiejar.New(nil)
	return &machine{t: t, data: filepath.Join(t.TempDir(), "data"), port: strconv.Itoa(l.Addr().(*net.TCPAddr).Port),
		http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

// env points the command line at this machine. The server takes the key out
// of the environment when it starts, so it is set before each command.
func (m *machine) env(key string) {
	m.t.Setenv("CAPIVARAFLOW_DATA_DIR", m.data)
	m.t.Setenv("CAPIVARAFLOW_PORT", m.port)
	m.t.Setenv("CAPIVARAFLOW_MASTER_KEY", key)
}

func capi(ctx context.Context, args ...string) error {
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	return root.ExecuteContext(ctx)
}

// start runs "capi local run" until the returned function stops it.
func (m *machine) start(key string) (stop func()) {
	m.t.Helper()
	m.env(key)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- capi(ctx, "local", "run") }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				m.t.Errorf("the server ended with %v", err)
			}
		case <-time.After(30 * time.Second):
			m.t.Error("the server did not stop")
		}
	}
	m.t.Cleanup(stop)
	for range 200 {
		select {
		case err := <-done:
			done <- nil
			m.t.Fatalf("the server did not start: %v", err)
		default:
		}
		if res, err := m.http.Get("http://127.0.0.1:" + m.port + "/api/v1/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return stop
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.t.Fatal("the server does not answer")
	return nil
}

func (m *machine) call(method, path string, body any) map[string]any {
	m.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, "http://127.0.0.1:"+m.port+"/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "capivaraflow")
	res, err := m.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		m.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	var out any
	_ = json.Unmarshal(b, &out)
	if o, ok := out.(map[string]any); ok {
		return o
	}
	return map[string]any{"items": out}
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// A server's backup, put back on an empty machine with the same master key,
// is the same server: the person signs in, the connection opens, the rows
// and the app are there, a volume's files belong to the container user that
// wrote them, and so is the image that was only ever on that server.
func TestBackupBringsAServerBack(t *testing.T) {
	key := crypto.GenerateKey()
	from := newMachine(t)
	const who = "1000:1000"
	in := func(eng *container.Native, args ...string) string {
		t.Helper()
		res, err := eng.RunOnce(context.Background(), container.Spec{Image: containertest.Image, Cmd: append([]string{"/bin/app"}, args...),
			User: who, Mounts: []container.Mount{{Source: "shop", Target: "/data"}}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Stdout
	}
	// Volumes take part where container users other than root exist.
	many := container.NewVolumeRestorer() != nil
	var made *container.Native
	if many {
		eng := containertest.EngineAt(t, filepath.Join(from.data, "containers"))
		made = eng
		vol, err := eng.EnsureVolume("shop")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(vol, 0o777); err != nil {
			t.Fatal(err)
		}
		if out := in(eng, "write", "/data/kept", "the order"); !strings.Contains(out, "wrote") {
			t.Fatalf("writing in the volume: %q", out)
		}
	}

	stop := from.start(key)
	const email, password = "ana@example.com", "a long enough password"
	from.call("POST", "/setup", map[string]any{"name": "Ana", "email": email, "password": password})
	from.call("POST", "/auth/login", map[string]any{"email": email, "password": password})
	ws := str(from.call("GET", "/workspaces", nil)["items"].([]any)[0].(map[string]any), "id")
	conn := str(from.call("POST", "/workspaces/"+ws+"/credentials", map[string]any{"type": "smtp", "name": "lab",
		"data": map[string]any{"host": "mail.example.com", "username": "ana", "password": "made-up", "from": "ana@example.com"}}), "id")
	from.call("POST", "/workspaces/"+ws+"/tables", map[string]any{"name": "orders", "columns": []any{map[string]any{"name": "item", "type": "text"}}})
	from.call("POST", "/workspaces/"+ws+"/tables/orders/rows", map[string]any{"item": "coffee"})
	site := str(from.call("POST", "/workspaces/"+ws+"/apps", map[string]any{"name": "Shop", "access": "public"}), "id")
	if many {
		if err := made.ImageStore().Tag(containertest.Image, "local/shop", ws); err != nil {
			t.Fatal(err)
		}
		from.call("POST", "/workspaces/"+ws+"/infra/container", map[string]any{"kind": "container", "name": "shop", "image": "local/shop", "stopped": true})
	}
	from.call("POST", "/backups", nil)
	var file string
	for range 100 {
		b := from.call("GET", "/backups", nil)
		if e := str(b, "lastError"); e != "" {
			t.Fatal(e)
		}
		if items, _ := b["backups"].([]any); len(items) > 0 {
			file = filepath.Join(from.data, "backups", str(items[0].(map[string]any), "name"))
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if file == "" {
		t.Fatal("no backup was made")
	}

	// While the server runs, and with a damaged file, nothing is touched.
	from.env(key)
	if err := capi(context.Background(), "local", "restore", file, "--yes"); err == nil || !strings.Contains(err.Error(), "is running") {
		t.Errorf("restoring under a running server: %v", err)
	}
	stop()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), filepath.Base(file))
	if err := os.WriteFile(cut, raw[:len(raw)-20], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := capi(context.Background(), "local", "restore", cut, "--yes"); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("restoring a truncated file: %v", err)
	}
	if aside, _ := filepath.Glob(filepath.Join(from.data, "before-restore-*")); len(aside) > 0 {
		t.Errorf("a damaged backup moved the data aside: %v", aside)
	}

	to := newMachine(t)
	to.env(key)
	if err := capi(context.Background(), "local", "restore", file, "--yes"); err != nil {
		t.Fatal(err)
	}
	other := crypto.GenerateKey()
	to.env(other)
	if err := capi(context.Background(), "local", "run"); err == nil || !strings.Contains(err.Error(), "does not match the key") {
		t.Errorf("starting with another master key: %v", err)
	}

	stop = to.start(key)
	if name := str(to.call("GET", "/apps/"+site, nil), "name"); name != "Shop" {
		t.Errorf("the public app is called %q", name)
	}
	to.call("POST", "/auth/login", map[string]any{"email": email, "password": password})
	rows, _ := json.Marshal(to.call("GET", "/workspaces/"+ws+"/tables/orders/rows", nil))
	if !strings.Contains(string(rows), "coffee") {
		t.Errorf("rows: %s", rows)
	}
	stop()
	to.env(key)
	a, err := app.New(context.Background(), config.Load(config.New()))
	if err != nil {
		t.Fatal(err)
	}
	data, err := a.Engine.CredentialData(context.Background(), ws, conn)
	a.UserData.Close()
	a.Store.Close()
	if err != nil || data["password"] != "made-up" {
		t.Errorf("the connection: %v %v", data["host"], err)
	}

	if !many {
		t.Skip("containers have a single user on this machine: file owners not checked")
	}
	images, err := container.OpenImages(filepath.Join(to.data, "containers"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := images.Get("local/shop"); err != nil || !images.Allowed("local/shop", ws) || images.Allowed("local/shop", "another") {
		t.Errorf("the image made on the first server: %v", err)
	}
	eng := containertest.EngineAt(t, filepath.Join(to.data, "containers"))
	if out := in(eng, "cat", "/data/kept"); !strings.Contains(out, "the order") {
		t.Errorf("the volume after the restore: %q", out)
	}
	if out := in(eng, "write", "/data/kept", "another"); !strings.Contains(out, "wrote") {
		t.Errorf("the container user no longer owns its file: %q", out)
	}
	// A second restore moves the volume, which holds another user's files, aside.
	to.env(key)
	if err := capi(context.Background(), "local", "restore", file, "--yes"); err != nil {
		t.Fatal(err)
	}
	if out := in(eng, "cat", "/data/kept"); !strings.Contains(out, "the order") {
		t.Errorf("the volume after the second restore: %q", out)
	}
	if old, _ := filepath.Glob(filepath.Join(to.data, "before-restore-*", "volumes", "shop", "kept")); len(old) != 1 {
		t.Errorf("the replaced volume was not kept aside: %v", old)
	}
}
