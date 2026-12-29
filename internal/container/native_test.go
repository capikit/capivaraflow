//go:build linux

package container

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"capivaraflow/internal/build"

	"capivaraflow/internal/netguard"
)

// The test binary doubles as the container init, like capivaraflow's main.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == InitArg {
		if dir := os.Getenv("CAPIVARAFLOW_INIT_COVER"); dir != "" && filepath.IsAbs(os.Args[2]) && testing.CoverMode() != "" {
			coveredInit(m, dir)
		}
		InitMain(os.Args[2])
	}
	os.Exit(m.Run())
}

// coveredInit runs init as if it were a test, so what it ran is counted: init
// has processes of its own, which the cover profile of the tests does not see.
// Each leaves a profile in dir (make cover joins them).
func coveredInit(m *testing.M, dir string) {
	type ended struct{}
	code := 0
	exit = func(c int) { code = c; panic(ended{}) }
	asInit = func() {
		defer func() {
			// What the test framework has to say is not init's output.
			os.Stdout, _ = os.OpenFile(os.DevNull, os.O_WRONLY, 0)
			if r := recover(); r != (ended{}) {
				panic(r)
			}
		}()
		InitMain(os.Args[2])
	}
	_ = flag.CommandLine.Parse([]string{"-test.run=^TestAsInit$", "-test.timeout=0", "-test.coverprofile=" + filepath.Join(dir, rand.Text()+".out")})
	m.Run()
	os.Exit(code)
}

var asInit func()

func TestAsInit(t *testing.T) {
	if asInit == nil {
		t.Skip("only for init's own processes")
	}
	asInit()
}

// skipOrFail skips what this machine cannot run, unless the environment says
// it must (CAPIVARAFLOW_TEST_REQUIRE="engine limits", as in CI).
func skipOrFail(t *testing.T, what, why string) {
	t.Helper()
	if strings.Contains(os.Getenv("CAPIVARAFLOW_TEST_REQUIRE"), what) {
		t.Fatal(why)
	}
	t.Skip(why)
}

// engine builds a static test program, packs it as a "docker save" archive
// with the image name "test/app:1" and imports it. Nothing is downloaded.
func engine(t *testing.T) *Native {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "app")
	build := exec.Command("go", "build", "-o", bin, "./testdata/app")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build test app: %v\n%s", err, out)
	}
	n, err := NewNative(filepath.Join(dir, "containers"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		skipOrFail(t, "engine", fmt.Sprintf("built-in engine unavailable here: %v", err))
	}
	// Nothing a test started outlives it.
	t.Cleanup(func() {
		all, _ := n.List(context.Background(), nil, true)
		for _, c := range all {
			_ = n.Remove(context.Background(), c.ID, true)
		}
	})
	appBytes, _ := os.ReadFile(bin)
	var layer bytes.Buffer
	tw := tar.NewWriter(&layer)
	for _, d := range []string{"bin/", "etc/", "data/"} {
		tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755})
	}
	tw.WriteHeader(&tar.Header{Name: "bin/app", Mode: 0o755, Size: int64(len(appBytes))})
	tw.Write(appBytes)
	passwd := []byte("root:x:0:0::/root:/bin/sh\napp:x:1000:1000::/home/app:/bin/sh\n")
	tw.WriteHeader(&tar.Header{Name: "etc/passwd", Mode: 0o644, Size: int64(len(passwd))})
	tw.Write(passwd)
	tw.Close()
	diffID := sha256.Sum256(layer.Bytes())
	cfg := []byte(`{"os":"linux","architecture":"amd64","config":{"Env":["GREETING=hi"],"Cmd":["/bin/app","echo","default"]},` +
		`"rootfs":{"type":"layers","diff_ids":["sha256:` + hex.EncodeToString(diffID[:]) + `"]}}`)
	sum := sha256.Sum256(cfg)
	cfgName := hex.EncodeToString(sum[:]) + ".json"
	manifest, _ := json.Marshal([]map[string]any{{"Config": cfgName, "RepoTags": []string{"test/app:1"}, "Layers": []string{"layer.tar"}}})
	archive := filepath.Join(dir, "img.tar")
	f, _ := os.Create(archive)
	aw := tar.NewWriter(f)
	for name, body := range map[string][]byte{"manifest.json": manifest, cfgName: cfg, "layer.tar": layer.Bytes()} {
		aw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))})
		aw.Write(body)
	}
	aw.Close()
	f.Close()
	if _, err := n.ImageStore().Import(archive, ""); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRunOnceIsolated(t *testing.T) {
	n := engine(t)
	os.WriteFile("/tmp/capivaraflow-test-host-only", nil, 0o600)
	defer os.Remove("/tmp/capivaraflow-test-host-only")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || res.Stdout != "out: default\n" || !strings.Contains(res.Stderr, "err line") {
		t.Fatalf("default cmd: %+v", res)
	}

	res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "facts"}, Hostname: "box",
		Files: map[string][]byte{"/data/in.txt": []byte("file-ok")}})
	if err != nil {
		t.Fatal(err)
	}
	// Own PID namespace: low PIDs (init's Go threads take the first few).
	pid, _ := strconv.Atoi(strings.TrimPrefix(strings.Fields(res.Stdout + " x")[0], "pid="))
	want := "uid=0 host=box hostfs=false in=file-ok net=false env=hi\n"
	if pid < 2 || pid > 64 || !strings.HasSuffix(res.Stdout, want) {
		t.Fatalf("facts = %q (stderr %q), want %q", res.Stdout, res.Stderr, want)
	}

	res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "exit"}})
	if err != nil || res.ExitCode != 7 {
		t.Fatalf("exit code: %+v %v", res, err)
	}
	res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"nope"}})
	if res.ExitCode != 127 {
		t.Fatalf("missing command: %+v", res)
	}
	if list, _ := n.List(ctx, nil, true); len(list) != 0 {
		t.Fatalf("run-once containers left behind: %+v", list)
	}
}

func TestServicePortsAndStop(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	info, err := n.Run(ctx, Spec{Name: "web", Image: "test/app:1", Cmd: []string{"/bin/app", "serve", "8080"},
		Ports: []Port{{Host: port, Container: 8080}}, Labels: map[string]string{"app": "web"}})
	if err != nil {
		t.Fatal(err)
	}
	if !info.Running() || info.Engine != "built-in" {
		t.Fatalf("info = %+v", info)
	}
	if _, err := n.Run(ctx, Spec{Name: "web", Image: "test/app:1"}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	var line string
	for i := 0; i < 50; i++ {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err == nil {
			line, _ = bufio.NewReader(c).ReadString('\n')
			c.Close()
			if line != "" {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if line != "hello from web\n" {
		t.Fatalf("published port answered %q", line)
	}
	if list, _ := n.List(ctx, map[string]string{"app": "web"}, false); len(list) != 1 {
		t.Fatalf("list by label = %d", len(list))
	}
	logs, _ := n.Logs(ctx, "web", 10)
	if len(logs) == 0 || logs[0].Text != "listening" {
		t.Fatalf("logs = %+v", logs)
	}
	if err := n.Stop(ctx, "web", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	got, _ := n.Inspect(ctx, "web")
	if got.Running() || got.ExitCode != 128+15 {
		t.Fatalf("after stop: %+v", got)
	}
	if err := n.Start(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, "web"); !got.Running() {
		t.Fatal("restart failed")
	}
	if err := n.Remove(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Inspect(ctx, "web"); err != ErrNotFound {
		t.Fatalf("still there: %v", err)
	}
}

// With a range of users (newuidmap and /etc/subuid), an image user runs as
// itself, and what it leaves behind is still removed.
func TestImageUser(t *testing.T) {
	n := engine(t)
	if !n.ids.Multi() {
		t.Skipf("containers have a single user here: %s", n.idNote)
	}
	ctx := context.Background()
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "facts"}, User: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Stdout, "uid=1000 ") {
		t.Fatalf("facts = %q (stderr %q), want uid=1000", res.Stdout, res.Stderr)
	}
	if _, err := n.RunOnce(ctx, Spec{Image: "test/app:1", User: "nobody-here"}); err == nil {
		t.Fatal("unknown user accepted")
	}
}

// A build runs RUN in a container, copies context files, heredocs and
// files of another stage, and is fully cached the second time.
func TestBuild(t *testing.T) {
	n := engine(t)
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "a.txt"), []byte("from context"), 0o644)
	os.WriteFile(filepath.Join(dir, "src", "sub", "b.txt"), []byte("nested"), 0o644)
	plan, err := build.ParseDockerfile([]byte(`FROM test/app:1 AS first
RUN ["/bin/app", "write", "/made.txt", "made by run"]
FROM test/app:1
ARG WHO=world
ENV GREETING=hello-${WHO}
COPY src/ /data/
COPY --from=first /made.txt /data/
COPY <<EOF /data/inline.txt
inline body
EOF
CMD ["/bin/app", "cat", "/data/a.txt", "/data/sub/b.txt", "/data/made.txt", "/data/inline.txt"]
`))
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	req := BuildRequest{Plan: plan, Context: dir, Tag: "test/built:1", Args: map[string]string{"WHO": "capivaraflow"},
		Log: func(l string) { logs = append(logs, l) }}
	res, err := n.Build(ctx, req)
	if err != nil {
		t.Fatalf("build: %v\n%s", err, strings.Join(logs, "\n"))
	}
	if !strings.Contains(strings.Join(logs, "\n"), "wrote /made.txt") {
		t.Fatalf("RUN output not streamed:\n%s", strings.Join(logs, "\n"))
	}
	out, err := n.RunOnce(ctx, Spec{Image: "test/built:1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/data/a.txt: from context", "/data/sub/b.txt: nested", "/data/made.txt: made by run", "/data/inline.txt: inline body"} {
		if !strings.Contains(out.Stdout, want) {
			t.Fatalf("missing %q in:\n%s%s", want, out.Stdout, out.Stderr)
		}
	}
	envOut, _ := n.RunOnce(ctx, Spec{Image: "test/built:1", Cmd: []string{"/bin/app", "facts"}})
	if !strings.Contains(envOut.Stdout, "env=hello-capivaraflow") {
		t.Fatalf("env not set: %s", envOut.Stdout)
	}
	// The runtime's files never land in a layer.
	for _, l := range res.Image.Lowers {
		for _, p := range []string{"etc/hosts", "etc/resolv.conf", "proc", "dev"} {
			if _, err := os.Lstat(filepath.Join(l, p)); err == nil && !strings.Contains(l, res.Image.Lowers[len(res.Image.Lowers)-1]) {
				t.Fatalf("%s leaked into layer %s", p, l)
			}
		}
	}
	again, err := n.Build(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if again.Cached != 4 || again.Image.ID != res.Image.ID {
		t.Fatalf("second build: %d cached (want 4), same image %v", again.Cached, again.Image.ID == res.Image.ID)
	}
	os.WriteFile(filepath.Join(dir, "src", "a.txt"), []byte("changed"), 0o644)
	third, err := n.Build(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if third.Cached != 1 || third.Image.ID == res.Image.ID {
		t.Fatalf("after a change: %d cached (want only the first stage's RUN)", third.Cached)
	}
}

// Containers of a named network reach each other by name, and the internet
// through the engine's network stack, with no root and no host ports.
func TestPrivateNetwork(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := n.Run(ctx, Spec{Name: "api-1", Image: "test/app:1", Cmd: []string{"/bin/app", "serve-all", "8080"},
		Network: "team", Aliases: []string{"api"}, Hostname: "api-1"}); err != nil {
		t.Fatal(err)
	}
	info, _ := n.Inspect(ctx, "api-1")
	if !strings.HasPrefix(info.IP, "10.89.") {
		t.Fatalf("address = %q", info.IP)
	}
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "get", "api:8080"}, Network: "team"})
	if err != nil || res.Stdout != "hello from api-1\n" {
		t.Fatalf("by alias: %+v %v", res, err)
	}
	res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "resolve", "api-1"}, Network: "team"})
	if strings.TrimSpace(res.Stdout) != info.IP {
		t.Fatalf("resolve api-1 = %q, want %s", res.Stdout, info.IP)
	}
	// Another network does not see it.
	res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "resolve", "api"}, Network: "other"})
	if res.ExitCode == 0 {
		t.Fatalf("another network resolved api: %+v", res)
	}
	// The internet, when this machine has it.
	if c, err := net.DialTimeout("tcp", "1.1.1.1:53", 2*time.Second); err == nil {
		c.Close()
		res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "facts"}, Network: "team"})
		if !strings.Contains(res.Stdout, "net=true") {
			t.Fatalf("no internet on the network: %+v", res)
		}
		res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "resolve", "one.one.one.one"}, Network: "team"})
		if !strings.Contains(res.Stdout, "1.1.1.1") {
			t.Fatalf("outside names: %+v", res)
		}
	}
	// Published ports still work.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if _, err := n.Run(ctx, Spec{Name: "web", Image: "test/app:1", Cmd: []string{"/bin/app", "serve", "8080"}, Hostname: "web",
		Network: "team", Ports: []Port{{Host: port, Container: 8080}}}); err != nil {
		t.Fatal(err)
	}
	var line string
	for range 50 {
		if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			line, _ = bufio.NewReader(c).ReadString('\n')
			c.Close()
			if line != "" {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if line != "hello from web\n" {
		t.Fatalf("published port answered %q", line)
	}
	// UDP between containers, by name and by address, with the sender's
	// address kept and a reply; another network cannot reach it.
	if _, err := n.Run(ctx, Spec{Name: "dns-1", Image: "test/app:1", Cmd: []string{"/bin/app", "udp-serve", "5353"},
		Network: "team", Hostname: "dns-1"}); err != nil {
		t.Fatal(err)
	}
	udpInfo, _ := n.Inspect(ctx, "dns-1")
	for _, target := range []string{"dns-1:5353", udpInfo.IP + ":5353"} {
		res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "udp-send", target, "ping"}, Network: "team"})
		me, _, _ := strings.Cut(strings.TrimPrefix(res.Stdout, "me="), " ")
		if !strings.HasPrefix(me, "10.89.") ||
			!strings.Contains(res.Stdout, "reply=dns-1 saw "+me+": ping") {
			t.Fatalf("udp to %s: %+v", target, res)
		}
	}
	res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "udp-send", udpInfo.IP + ":5353", "ping"}, Network: "other"})
	if res.ExitCode == 0 {
		t.Fatalf("another network reached a container over UDP: %+v", res)
	}
	// A stopped container leaves the network.
	if err := n.Stop(ctx, "api-1", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	res, _ = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "resolve", "api"}, Network: "team"})
	if res.ExitCode == 0 {
		t.Fatalf("a stopped container still resolves: %+v", res)
	}
}

// From a private network a container reaches the network's own containers and
// the outside, not what else listens on this machine or another network.
func TestPrivateNetworkStaysOutOfTheServer(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("the server\n"))
			c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	var own string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && !ip.IP.IsLoopback() && !ip.IP.IsLinkLocalUnicast() {
			own = ip.IP.String()
			break
		}
	}
	if _, err := n.Run(ctx, Spec{Name: "near", Image: "test/app:1", Cmd: []string{"/bin/app", "serve-all", "8080"}, Network: "team"}); err != nil {
		t.Fatal(err)
	}
	near, _ := n.Inspect(ctx, "near")
	get := func(network, target string) string {
		t.Helper()
		res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "try", target}, Network: network})
		if err != nil {
			t.Fatal(err)
		}
		return res.Stdout
	}
	at := func(ip string) string { return net.JoinHostPort(ip, strconv.Itoa(port)) }
	gw := near.IP[:strings.LastIndex(near.IP, ".")] + ".1"
	// The program takes a moment to listen.
	out := get("team", near.IP+":8080")
	for ctx.Err() == nil && strings.Contains(out, "connection refused") {
		time.Sleep(200 * time.Millisecond)
		out = get("team", near.IP+":8080")
	}
	if !strings.HasPrefix(out, "hello") {
		t.Fatalf("its own network: %q", out)
	}
	for what, target := range map[string]string{"the gateway": at(gw), "loopback through the gateway": at("127.0.0.1"), "cloud metadata": "169.254.169.254:80"} {
		if out := get("team", target); !strings.HasPrefix(out, "error") {
			t.Errorf("%s answered: %q", what, out)
		}
	}
	if out := get("other", near.IP+":8080"); !strings.HasPrefix(out, "error") {
		t.Errorf("another network answered: %q", out)
	}
	if own == "" {
		t.Skip("this machine has no address besides loopback")
	}
	if out := get("team", at(own)); !strings.HasPrefix(out, "error") {
		t.Errorf("the server's own address answered: %q", out)
	}
	// A port the server serves to everyone, and an address the
	// administrator opened.
	restore := netguard.Swap(netguard.Config{Served: []netguard.Ports{{From: uint16(port), To: uint16(port)}}})
	defer restore()
	if out := get("team", at(own)); out != "the server\n" {
		t.Errorf("a served port: %q", out)
	}
	defer netguard.Swap(netguard.Config{Allow: []string{own}})()
	if out := get("team", at(own)); out != "the server\n" {
		t.Errorf("an allowed address: %q", out)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Exec runs commands inside a running container, with input, output, the
// exit code and the container's files and network.
func TestExec(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := n.Run(ctx, Spec{Name: "box", Image: "test/app:1", Cmd: []string{"/bin/app", "serve", "8080"}, Env: map[string]string{"GREETING": "hi"}}); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "write", "/tmp/x", "data"}, Stdout: &out})
	if err != nil || code != 0 || out.String() != "wrote /tmp/x\n" {
		t.Fatalf("write: %d %v %q", code, err, out.String())
	}
	out.Reset()
	if code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"app", "cat", "/tmp/x"}, Env: map[string]string{"PATH": "/bin"}, Stdout: &out}); err != nil || code != 0 || out.String() != "/tmp/x: data\n" {
		t.Fatalf("cat: %d %v %q", code, err, out.String())
	}
	out.Reset()
	// Inside the container's network: its own loopback service.
	if code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "get", "127.0.0.1:8080"}, Stdout: &out}); err != nil || code != 0 || !strings.HasPrefix(out.String(), "hello from") {
		t.Fatalf("get: %d %v %q", code, err, out.String())
	}
	if code, _ := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "exit"}}); code != 7 {
		t.Fatalf("exit code %d", code)
	}
	if code, _ := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"nope"}, Stderr: &errb}); code != 127 || !strings.Contains(errb.String(), "not found") {
		t.Fatalf("missing: %d %q", code, errb.String())
	}
	// Its output arrives whole however slowly it is taken, long after it ended;
	// a program it left behind that holds the output open is not waited for.
	outputWait = 500 * time.Millisecond
	defer func() { outputWait = 2 * time.Second }()
	last := byte(0)
	size := 0
	slow := writerFunc(func(p []byte) (int, error) {
		if size == 0 {
			time.Sleep(outputWait + 300*time.Millisecond)
		}
		size += len(p)
		last = p[len(p)-1]
		return len(p), nil
	})
	if code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "flood", "0"}, Stdout: slow}); code != 0 || err != nil || size != 1 || last != 'z' {
		t.Fatalf("a small output: %d %v, %d bytes", code, err, size)
	}
	size = 0
	if code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "flood", "1"}, Stdout: slow}); code != 0 || err != nil || size != 1<<20+1 || last != 'z' {
		t.Fatalf("an output taken slowly: %d %v, %d bytes", code, err, size)
	}
	out.Reset()
	began := time.Now()
	if code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "leave"}, Stdout: &out}); code != 0 || err != nil || !strings.HasPrefix(out.String(), "bye\n") || time.Since(began) > outputWait+5*time.Second {
		t.Fatalf("a program left behind: %d %v %q after %s", code, err, out.String(), time.Since(began))
	}
	// The container keeps running, and its workload is untouched.
	if info, _ := n.Inspect(ctx, "box"); !info.Running() {
		t.Fatal("exec stopped the container")
	}
	n.Stop(ctx, "box", 5*time.Second)
	if _, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "echo"}}); err == nil {
		t.Fatal("exec in a stopped container")
	}
}

// TestHardening checks what a container's root may not do: the capabilities
// left are the usual set, namespaces and mounts are refused by the seccomp
// filter, kernel files are hidden or read-only, and ordinary forks still work.
func TestHardening(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "limits"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CapBnd: 00000000a80425fb", // chown, dac_override, fowner, fsetid, kill, setgid, setuid, setpcap, net_bind_service, net_raw, sys_chroot, mknod, audit_write, setfcap
		"Seccomp: 2",
		"unshare: operation not permitted",
		"mount: operation not permitted",
		"clone3: function not implemented",
		"kcore: 0 ok",
		"sysctl: open /proc/sys/kernel/hostname: read-only file system",
		"fork: out: child ok",
	} {
		if !strings.Contains(res.Stdout, want+"\n") {
			t.Errorf("missing %q in:\n%s%s", want, res.Stdout, res.Stderr)
		}
	}
}

// waitReady waits for a container to print "ready".
func waitReady(t *testing.T, n *Native, id string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		lines, _ := n.Logs(context.Background(), id, 0)
		for _, l := range lines {
			if l.Text == "ready" {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never got ready", id)
}

// Stop sends the container's stop signal (the spec's, else the image's
// STOPSIGNAL, else SIGTERM), waits its timeout, then kills it. Init passes
// on any signal, not only the usual few.
func TestStopSignal(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// A signal of the spec, which init used not to forward (SIGWINCH).
	info, err := n.Run(ctx, Spec{Name: "winch", Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "28", "42"}, StopSignal: "winch"})
	if err != nil {
		t.Fatal(err)
	}
	if info.StopSignal != "SIGWINCH" {
		t.Fatalf("stop signal = %q", info.StopSignal)
	}
	waitReady(t, n, info.ID)
	start := time.Now()
	if err := n.Stop(ctx, info.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, info.ID); got.ExitCode != 42 || time.Since(start) > 4*time.Second {
		t.Fatalf("after stop with SIGWINCH: exit %d in %s", got.ExitCode, time.Since(start))
	}
	if _, err := n.Run(ctx, Spec{Image: "test/app:1", StopSignal: "SIGNOPE"}); err == nil {
		t.Fatal("bad stop signal accepted")
	}

	// The image's STOPSIGNAL, from a build.
	plan, err := build.ParseDockerfile([]byte("FROM test/app:1\nARG SIG=quit\nSTOPSIGNAL $SIG\nCMD [\"/bin/app\", \"trap\", \"3\", \"33\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := n.Build(ctx, BuildRequest{Plan: plan, Tag: "test/quit:1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Image.Config.Config.StopSignal != "SIGQUIT" {
		t.Fatalf("image stop signal = %q", res.Image.Config.Config.StopSignal)
	}
	info, err = n.Run(ctx, Spec{Image: "test/quit:1"})
	if err != nil {
		t.Fatal(err)
	}
	if info.StopSignal != "SIGQUIT" {
		t.Fatalf("stop signal from the image = %q", info.StopSignal)
	}
	waitReady(t, n, info.ID)
	if err := n.Stop(ctx, info.ID, -1); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, info.ID); got.ExitCode != 33 {
		t.Fatalf("after stop with the image's SIGQUIT: exit %d", got.ExitCode)
	}
	bad, _ := build.ParseDockerfile([]byte("FROM test/app:1\nARG SIG=nope\nSTOPSIGNAL $SIG\n"))
	if _, err := n.Build(ctx, BuildRequest{Plan: bad, Tag: "test/bad:1"}); err == nil {
		t.Fatal("build with a bad STOPSIGNAL succeeded")
	}

	// A workload that ignores its stop signal is killed after the spec's
	// timeout (Stop with a negative timeout).
	info, err = n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "15", "-1"}, StopTimeout: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, info.ID)
	start = time.Now()
	if err := n.Stop(ctx, info.ID, -1); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if got, _ := n.Inspect(ctx, info.ID); got.ExitCode != 128+9 || took < time.Second || took > 5*time.Second {
		t.Fatalf("ignored SIGTERM: exit %d after %s", got.ExitCode, took)
	}
}

// Init passes signals to the workload alone, as tini and catatonit do: a
// process it started does not see its reload signal. When a stop ends the
// workload (a shell that does not wait for its command to finish), the
// processes it left get the signal too before the container ends.
func TestSignalsReachWorkloadOnly(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "parent", "/out/signals"},
		Mounts: []Mount{{Source: dir, Target: "/out"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, info.ID)
	if err := syscall.Kill(info.Pid, syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := n.Stop(ctx, info.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	got, _ := n.Inspect(ctx, info.ID)
	b, _ := os.ReadFile(filepath.Join(dir, "signals"))
	if string(b) != "terminated\n" || got.ExitCode != 128+15 {
		t.Fatalf("the child saw %q; the workload ended with %d", b, got.ExitCode)
	}
}

// A command run with a terminal has one of the size asked for, leads its
// own session, gets what is typed and gives its exit code.
func TestExecWithATerminal(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := n.Run(ctx, Spec{Name: "box", Image: "test/app:1", Cmd: []string{"/bin/app", "serve", "8080"}}); err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	var out lockedBuffer
	done := make(chan int, 1)
	go func() {
		code, err := n.Exec(ctx, "box", ExecSpec{Cmd: []string{"/bin/app", "tty"}, TTY: true, Rows: 30, Cols: 100, Stdin: inR, Stdout: &out})
		if err != nil {
			t.Error(err)
		}
		done <- code
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(out.String(), "terminal:") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "terminal: true 30x100 session leader: true") {
		t.Fatalf("first line: %q", out.String())
	}
	_, _ = inW.Write([]byte("hello\r"))
	select {
	case code := <-done:
		if code != 3 || !strings.Contains(out.String(), "got: hello") {
			t.Fatalf("code %d, output %q", code, out.String())
		}
	case <-ctx.Done():
		t.Fatalf("the command did not end; output %q", out.String())
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
