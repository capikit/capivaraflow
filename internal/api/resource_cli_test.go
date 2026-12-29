package api

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/events"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/jobs"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/runconfig"
)

// cliInfraServer is ctlServer with everything the infrastructure needs:
// secrets, configs, domains, events and, with engine, the built-in engine
// with an orchestrator and a job runner.
func cliInfraServer(t *testing.T, engine bool) *ctlFixture {
	t.Helper()
	f := ctlServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	vault, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), f.st)
	if err != nil {
		t.Fatal(err)
	}
	im := f.api.Infra
	im.Vault = vault
	im.Config = runconfig.New(f.st, vault)
	im.Config.UseSources(im.Workloads())
	rec := events.New(f.st, log)
	rec.Start(ctx)
	im.Recorder = rec
	var dialer routing.Dialer = routing.NoServices{}
	if engine {
		eng := containertest.Engine(t)
		old := orchestrator.MinReady
		orchestrator.MinReady = time.Second
		t.Cleanup(func() { orchestrator.MinReady = old })
		orch := orchestrator.New(f.st, eng, log)
		orch.UseConfig(im.Config)
		orch.UseEvents(rec)
		runner := jobs.New(f.st, eng, log)
		runner.UseConfig(im.Config)
		runner.UseEvents(rec)
		orch.Start(ctx)
		runner.Start(ctx)
		im.Orch, im.Jobs, im.Engine = orch, runner, eng
		f.api.Containers, f.api.Orchestrator = eng, orch
		dialer = orch
	} else {
		im.Engine = folderVolumes{dir: t.TempDir()}
	}
	im.Routes = routing.New(im.WaysIn(), dialer, log)
	im.Routes.UseEvents(rec)
	return f
}

// cliRun runs `capi ARGS...` with ctx and stdin as standard input; it
// returns what was printed on standard output and standard error.
func cliRun(t *testing.T, ctx context.Context, stdin *os.File, args ...string) (string, error) {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	erd, ewr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr, oldIn := os.Stdout, os.Stderr, os.Stdin
	os.Stdout, os.Stderr, os.Stdin = wr, ewr, stdin
	done := make(chan string, 2)
	go func() { b, _ := io.ReadAll(rd); done <- string(b) }()
	go func() { b, _ := io.ReadAll(erd); done <- string(b) }()
	root := &cobra.Command{Use: "capi", SilenceUsage: true}
	root.AddGroup(ctl.HelpGroups()...)
	root.AddCommand(ctl.Commands(nil)...)
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	runErr := root.ExecuteContext(ctx)
	wr.Close()
	ewr.Close()
	os.Stdout, os.Stderr, os.Stdin = oldOut, oldErr, oldIn
	out := <-done + <-done
	return out, runErr
}

// cliRunCtx runs capi with ctx and an empty standard input.
func cliRunCtx(t *testing.T, ctx context.Context, args ...string) (string, error) {
	t.Helper()
	ird, iwr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	iwr.Close()
	defer ird.Close()
	return cliRun(t, ctx, ird, args...)
}

// cliPTY opens a pseudo-terminal: what is written to master is read from
// slave, which is a terminal.
func cliPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals: %v", err)
	}
	master = os.NewFile(uintptr(fd), "ptmx")
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("pseudo-terminal: %v", err)
	}
	num, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Skipf("pseudo-terminal: %v", err)
	}
	sfd, err := unix.Open(fmt.Sprintf("/dev/pts/%d", num), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skipf("pseudo-terminal: %v", err)
	}
	slave = os.NewFile(uintptr(sfd), "pts")
	// Drain what the terminal echoes, so it never fills up.
	go func() { _, _ = io.Copy(io.Discard, master) }()
	t.Cleanup(func() { slave.Close(); master.Close() })
	return master, slave
}

// cliTTY runs capi with a terminal as standard input, typing input into it.
func cliTTY(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	master, slave := cliPTY(t)
	if input != "" {
		if _, err := master.Write([]byte(input)); err != nil {
			t.Fatal(err)
		}
	}
	return cliRun(t, context.Background(), slave, args...)
}

// cliEditor makes an editor script that runs body with the file as $1.
func cliEditor(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func cliWrite(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func cliHas(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in:\n%s", w, out)
		}
	}
}

func cliLacks(t *testing.T, out string, nots ...string) {
	t.Helper()
	for _, n := range nots {
		if strings.Contains(out, n) {
			t.Fatalf("unexpected %q in:\n%s", n, out)
		}
	}
}

// cliWait runs check until it holds or the time is up.
func cliWait(t *testing.T, what string, d time.Duration, check func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !check() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// The kinds that need no containers: list, show, create from typed flags,
// --set, labels, projects, files, dry runs, edit, delete and their actions.
func TestResourceCLIStoreKinds(t *testing.T) {
	cliInfraServer(t, false)
	dir := t.TempDir()

	// Secrets and configs: map flags; a secret's values are never shown.
	cliHas(t, capiOK(t, "secret", "create", "db", "--data", "password=s3cret", "--data", "user=app"), "secret/db created")
	sec := capiOK(t, "secret", "show", "db")
	cliHas(t, sec, "secret/db", "password")
	cliLacks(t, sec, "s3cret")
	cliHas(t, capiOK(t, "secret", "list"), "NAME", "db")
	cliHas(t, capiOK(t, "secret", "list", "-o", "json"), `"name": "db"`)
	cliHas(t, capiOK(t, "secret", "list", "-o", "yaml"), "kind: secret", "name: db")
	cliHas(t, capiOK(t, "secret", "edit", "db", "--data", "password=other"), "secret/db")
	cliHas(t, capiOK(t, "infra", "config", "create", "site", "--data", "greeting=hi", "--label", "team=web", "--project", "General"), "config/site created")
	cliHas(t, capiOK(t, "infra", "config", "show", "site", "-o", "yaml"), "greeting: hi", "team: web")
	cliHas(t, capiOK(t, "infra", "config", "show", "site", "-o", "json"), `"greeting": "hi"`)
	cliHas(t, capiOK(t, "infra", "config", "list", "--project", "General"), "site", "General")
	// --set, a dry run, labels added and removed, and what changed.
	cliHas(t, capiOK(t, "infra", "config", "edit", "site", "--set", "data.greeting=hello", "--dry-run"), "config/site would be updated", "data.greeting")
	cliHas(t, capiOK(t, "infra", "config", "show", "site", "-o", "yaml"), "greeting: hi")
	cliHas(t, capiOK(t, "infra", "config", "edit", "site", "--set", "data.greeting=hello", "--label", "tier=front", "--label", "team-"), "config/site updated", "data.greeting")
	got := capiOK(t, "infra", "config", "show", "site", "-o", "yaml")
	cliHas(t, got, "greeting: hello", "tier: front")
	cliLacks(t, got, "team: web")
	cliHas(t, capiOK(t, "infra", "config", "edit", "site", "--set", "data.greeting=hello", "-o", "json"), `"action": "unchanged"`)
	capiFails(t, "write KEY=value", "infra", "config", "edit", "site", "--label", "nope")
	capiFails(t, "KEY=value", "infra", "config", "create", "bad", "--data", "novalue")
	capiFails(t, "", "infra", "config", "edit", "site", "--set", "nodots")

	// Volumes: an int flag, and the actions with their flags.
	cliHas(t, capiOK(t, "volume", "create", "assets", "--size-mb", "64"), "volume/assets created")
	capiFails(t, "whole number", "volume", "create", "bad", "--size-mb", "lots")
	cliHas(t, capiOK(t, "volume", "show", "assets"), "volume/assets", "sizeMb: 64")
	cliHas(t, capiOK(t, "volume", "file", "write", "assets", "notes.txt", "--content", "hello", "--dry-run"), "")
	capiOK(t, "volume", "file", "write", "assets", "notes.txt", "--content", "hello")
	if out := capiOK(t, "volume", "file", "show", "assets", "notes.txt"); out != "hello" {
		t.Fatalf("read: %q", out)
	}
	cliHas(t, capiOK(t, "volume", "file", "list", "assets"), "notes.txt")
	cliHas(t, capiOK(t, "volume", "file", "list", "assets", "-o", "json"), `"notes.txt"`)
	capiOK(t, "volume", "file", "delete", "assets", "notes.txt", "--yes")
	capiFails(t, "", "volume", "file", "show", "assets", "notes.txt")
	capiFails(t, "", "volume", "file", "delete", "assets", "x", "--yes", "--recursive=maybe")

	// Domains: where one leads (a name, a path for each, JSON), an enum, and check.
	capiOK(t, "apply", "-f", cliWrite(t, dir, "app.yaml", "app: Shop\nslug: shop\naccess: public\npages:\n  - title: Home\n    blocks: []\n"))
	cliHas(t, capiOK(t, "domain", "create", "shop.example.com", "--to", "shop", "--tls", "off"), "domain/shop.example.com created")
	capiFails(t, "JSON", "domain", "create", "bad.example.com", "--to", "{nope")
	capiFails(t, "/PATH=name", "domain", "create", "bad.example.com", "--to", "/api")
	capiFails(t, "use one of", "domain", "create", "bad.example.com", "--to", "shop", "--tls", "sometimes")
	cliHas(t, capiOK(t, "domain", "check", "shop.example.com", "--path", "/x"), "GET http://shop.example.com/x", "serves the app shop", "HTTP 200")
	cliHas(t, capiOK(t, "domain", "check", "shop.example.com", "-o", "json"), `"status": 200`)
	cliHas(t, capiOK(t, "domain", "events", "shop.example.com"), "")
	cliHas(t, capiOK(t, "domain", "list"), "shop.example.com", "app shop")
	cliHas(t, capiOK(t, "domain", "show", "shop.example.com"), "domain/shop.example.com", "to: app/shop")

	// -f merges a file with the flags; - reads standard input.
	const d = "a.example.com"
	file := cliWrite(t, dir, "domain.yaml", "kind: domain\nname: ignored.example.com\nto: shop\ntls: manual\nlabels:\n  from: file\n")
	cliHas(t, capiOK(t, "domain", "create", d, "-f", file, "--to", "/b=shop", "--project", "General", "--label", "from=flag"), "domain/"+d+" created")
	got = capiOK(t, "domain", "show", d, "-o", "yaml")
	cliHas(t, got, "name: "+d, "/b: app/shop", "tls: manual", "from: flag")
	out, err := capiCLI(t, "kind: domain\nto: {/c: shop}\n", "domain", "edit", d, "-f", "-")
	if err != nil {
		t.Fatalf("edit -f -: %v\n%s", err, out)
	}
	cliHas(t, out, "domain/"+d+" updated", "to")
	if got = capiOK(t, "domain", "show", d, "-o", "yaml"); !strings.Contains(got, "/c: app/shop") || strings.Contains(got, "/b") {
		t.Fatalf("where it leads was not replaced whole:\n%s", got)
	}
	capiFails(t, "no such file", "domain", "edit", d, "-f", filepath.Join(dir, "missing.yaml"))
	capiFails(t, "one resource", "domain", "edit", d, "-f", cliWrite(t, dir, "two.yaml", "kind: domain\ntls: off\n---\nkind: domain\ntls: auto\n"))
	capiFails(t, "", "domain", "edit", d, "-f", cliWrite(t, dir, "bad.yaml", "[1, 2"))
	// An edit with nothing to change, and no terminal to open an editor in.
	capiFails(t, "say what to change", "domain", "edit", d)
	// A file of before says how to write it now.
	capiFails(t, "write kind: domain", "apply", "-f", cliWrite(t, dir, "route.yaml", "kind: route\nname: a\nhost: a.example.com\n"))

	// Deleting asks first; -y, --dry-run and -o.
	capiFails(t, "--yes", "domain", "delete", d)
	cliHas(t, capiOK(t, "domain", "delete", d, "--dry-run"), "domain/"+d+" would be deleted")
	cliHas(t, capiOK(t, "domain", "delete", d, "-y", "-o", "yaml"), "action: deleted")
	capiFails(t, "not found", "domain", "show", d)
	capiFails(t, "", "domain", "delete", d, "-y")
	capiFails(t, "", "domain", "create", "x.example.com", "--to", "nope")

	// Networks have no fields.
	cliHas(t, capiOK(t, "infra", "network", "list"), "NAME")
	capiFails(t, "", "infra", "network", "list", "--project", "no-such-project")

	// Builds: strings, map and object flags.
	cliHas(t, capiOK(t, "infra", "build", "create", "api", "--dockerfile", "FROM scratch\n", "--args", "V=1", "--folder", `{"volume": "assets"}`), "build/api created")
	cliHas(t, capiOK(t, "infra", "build", "show", "api", "-o", "yaml"), "dockerfile:", "V: \"1\"")
	cliHas(t, capiOK(t, "infra", "build", "logs", "api"), "")
}

// Every kind lists in the three formats, and an unknown name is an error.
func TestResourceCLIListShowEveryKind(t *testing.T) {
	cliInfraServer(t, true)
	capiOK(t, "volume", "create", "data")
	capiOK(t, "infra", "network", "create", "backend")
	capiOK(t, "secret", "create", "s", "--data", "k=v")
	capiOK(t, "infra", "config", "create", "c", "--data", "k=v")
	for _, kind := range []string{"container", "service", "domain", "job", "volume", "secret", "config", "network", "image", "build"} {
		at := strings.Fields(resource.Command(kind))[1:]
		capiOK(t, append(at, "list")...)
		capiOK(t, append(at, "list", "-o", "json")...)
		capiOK(t, append(at, "list", "-o", "yaml")...)
		capiFails(t, "", append(at, "show", "no-such-thing")...)
	}
	cliHas(t, capiOK(t, "infra", "network", "show", "backend"), "network/backend")
	cliHas(t, capiOK(t, "infra", "image", "list"), "test/app:1")
	cliHas(t, capiOK(t, "infra", "image", "show", "test/app:1"), "image/test/app:1")
	cliHas(t, capiOK(t, "infra", "image", "tag", "test/app:1", "--as", "mine:stable"), "")
	cliHas(t, capiOK(t, "infra", "image", "list"), "mine:stable")
	capiFails(t, "", "infra", "image", "tag", "test/app:1")
	cliHas(t, capiOK(t, "infra", "image", "prune", "--dry-run"), "")
	capiOK(t, "infra", "network", "delete", "backend", "-y")
}

// Containers, copies, services and jobs on the built-in engine: logs,
// exec, a terminal, port-forward, cp, actions, files, diff and export.
func TestResourceCLIWorkloads(t *testing.T) {
	cliInfraServer(t, true)
	dir := t.TempDir()
	capiOK(t, "secret", "create", "db", "--data", "password=s3cret")
	capiOK(t, "infra", "config", "create", "site", "--data", "greeting=hi")

	// Typed flags of every kind: strings, map with secret: and config:
	// references, int, number, bool and object.
	created := capiOK(t, "container", "run", "web", "-d", "--image", "test/app:1", "--command", "/bin/app,serve-all,8080",
		"--port", "8080", "--env", "PASSWORD=secret:db/password", "--env", "GREETING=config:site/greeting", "--env", "PLAIN=x",
		"--copies", "1", "--cpus", "0.5", "--memory-mb", "128", "--auto-rollback", "--files", `[{"path": "/etc/hello", "content": "hi"}]`,
		"--label", "app=web")
	cliHas(t, created, "container/web created")
	shown := capiOK(t, "container", "show", "web", "-o", "yaml")
	cliHas(t, shown, "secret: db", "config: site", "cpus: 0.5", "app: web", "copies: 1")
	cliLacks(t, shown, "s3cret")
	capiFails(t, "not a number", "container", "edit", "web", "--cpus", "half")

	cliWait(t, "a ready copy", 60*time.Second, func() bool {
		out, _ := capiCLI(t, "", "container", "list")
		return strings.Contains(out, "1/1")
	})
	cliHas(t, capiOK(t, "container", "list"), "web", "1/1 ready")
	cliHas(t, capiOK(t, "container", "show", "web"), "container/web", "works", "Copies", "Changed:")
	var which string
	for _, l := range strings.Split(capiOK(t, "infra", "running"), "\n") {
		if f := strings.Fields(l); len(f) > 0 && strings.HasPrefix(f[0], "web-") {
			which = f[0]
		}
	}
	cliHas(t, capiOK(t, "infra", "service", "show", "web"), "service/web")

	// Logs, once and followed until cancelled.
	cliWait(t, "the log", 20*time.Second, func() bool {
		out, _ := capiCLI(t, "", "container", "logs", "web", "--tail", "10", "--copy", which)
		return strings.Contains(out, "listening")
	})
	cliHas(t, capiOK(t, "container", "logs", "web", "--copy", which), "listening")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(1500*time.Millisecond, cancel)
	out, err := cliRunCtx(t, ctx, "container", "logs", "web", "-f")
	if err != nil || !strings.Contains(out, "listening") {
		t.Fatalf("logs -f: %v\n%s", err, out)
	}
	capiFails(t, "", "container", "logs", "nope")

	// exec prints what the command writes; a zero exit code returns.
	cliHas(t, capiOK(t, "container", "exec", "web", "--", "/bin/app", "echo", "a", "b"), "out: a b", "err line")
	out, err = capiCLI(t, "piped", "container", "exec", "web", "--copy", which, "-e", "A=1", "-w", "/", "--", "/bin/app", "echo", "x")
	if err != nil || !strings.Contains(out, "out: x") {
		t.Fatalf("exec with stdin: %v\n%s", err, out)
	}
	// Any bytes and any size go in and come out as they are; and a command
	// that reads nothing ends though nobody says that the input did.
	dump := bytes.Repeat([]byte("\x00\xff\xc3a\r\n"), 3<<20)
	out, err = capiCLI(t, string(dump), "container", "exec", "web", "--", "/bin/app", "copy")
	if err != nil || len(out) < len(dump) || !strings.Contains(out, string(dump)) || !strings.Contains(out, strconv.Itoa(len(dump))) {
		t.Fatalf("a dump through exec: %v, %d bytes of %d", err, len(out), len(dump))
	}
	silent, open, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = silent
	cmd := &cobra.Command{Use: "capi", SilenceUsage: true}
	cmd.AddGroup(ctl.HelpGroups()...)
	cmd.AddCommand(ctl.Commands(nil)...)
	cmd.SetArgs([]string{"container", "exec", "web", "--", "/bin/app", "write", "/tmp/silent", "x"})
	ended := make(chan error, 1)
	go func() { ended <- cmd.Execute() }()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("exec waits for an input nobody ends")
	}
	os.Stdin = stdin
	open.Close()
	capiFails(t, "", "container", "exec", "nope", "--", "/bin/app", "echo")
	capiFails(t, "", "container", "exec", "web", "--copy", "nope", "--", "/bin/app", "echo")
	// With -t, and the shell: a terminal over a WebSocket.
	out, err = capiCLI(t, "", "container", "exec", "-t", "web", "--", "/bin/app", "echo", "tty")
	if err != nil || !strings.Contains(out, "out: tty") {
		t.Fatalf("exec -t: %v\n%s", err, out)
	}
	out, err = capiCLI(t, "", "container", "shell", "web", "--copy", which, "--", "/bin/app", "echo", "shell")
	if err != nil || !strings.Contains(out, "out: shell") {
		t.Fatalf("shell: %v\n%s", err, out)
	}
	capiFails(t, "", "container", "shell", "nope")

	// port-forward until cancelled; each connection reaches the copy.
	port := cliFreePort(t)
	ctx, cancel = context.WithCancel(context.Background())
	done := make(chan error, 1)
	var pfOut string
	go func() {
		var err error
		pfOut, err = cliRunCtx(t, ctx, "container", "port-forward", "web", strconv.Itoa(port)+":8080")
		done <- err
	}()
	var line string
	cliWait(t, "the forwarded port", 20*time.Second, func() bool {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return false
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, _ = bufio.NewReader(c).ReadString('\n')
		return strings.Contains(line, "hello from")
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("port-forward: %v\n%s", err, pfOut)
	}
	cliHas(t, pfOut, "Forwarding 127.0.0.1:"+strconv.Itoa(port))
	capiFails(t, "write PORT or LOCAL:PORT", "container", "port-forward", "web", "http")
	capiFails(t, "write PORT or LOCAL:PORT", "container", "port-forward", "web", "70000")
	capiFails(t, "", "container", "port-forward", "web", "1:8080", "--address", "256.0.0.1")
	// A name that is not there is told before anything listens; a tunnel that
	// the server refuses, on each connection.
	port = cliFreePort(t)
	capiFails(t, `service "nope" not found`, "infra", "service", "port-forward", "nope", strconv.Itoa(port))
	ctx, cancel = context.WithCancel(context.Background())
	go func() {
		var err error
		pfOut, err = cliRunCtx(t, ctx, "container", "port-forward", "web", strconv.Itoa(port)+":1")
		done <- err
	}()
	cliWait(t, "a refused tunnel", 20*time.Second, func() bool {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return false
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.ReadAll(c)
		c.Close()
		return true
	})
	time.Sleep(300 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("port-forward: %v", err)
	}
	cliHas(t, pfOut, "connection from")

	// cp needs sh and tar in the copy: this image has none.
	local := cliWrite(t, dir, "in.txt", "hi")
	capiFails(t, "", "container", "cp", local, "web:/tmp/in")
	capiFails(t, "", "container", "cp", "web:/etc/hello", filepath.Join(dir, "out"), "--copy", which)
	capiFails(t, "", "container", "cp", "web:hello", dir)
	capiFails(t, "one side is NAME:PATH", "container", "cp", local, dir)
	capiFails(t, "", "container", "cp", filepath.Join(dir, "missing"), "web:/tmp")

	// Actions: call actions answer YAML, JSON or their message.
	cliHas(t, capiOK(t, "container", "revisions", "web"), "")
	cliHas(t, capiOK(t, "container", "events", "web", "-o", "json"), "")
	capiFails(t, "", "container", "request", "web", "--port", "8080", "--path", "/") // the app does not speak HTTP
	cliHas(t, capiOK(t, "container", "restart", "web", "--dry-run"), "")
	capiFails(t, "whole number", "container", "rollback", "web", "--revision", "x")

	// Editing keeps the other fields; edit without a change and without a
	// terminal is refused.
	cliHas(t, capiOK(t, "container", "edit", "web", "--env", "PLAIN=y", "--stopped=false"), "container/web updated", "env")
	cliHas(t, capiOK(t, "container", "show", "web", "-o", "yaml"), "PLAIN: \"y\"", "secret: db", "image: test/app:1")
	capiFails(t, "say what to change", "container", "edit", "web")

	// Files: diff, apply twice (unchanged the second time) and export.
	kinds := cliWrite(t, dir, "infra.yaml", `kind: volume
name: cache
sizeMb: 10
---
kind: config
name: extra
data:
  a: "1"
---
kind: job
name: hello
image: test/app:1
command: [/bin/app, echo, from-job]
`)
	cliHas(t, capiOK(t, "diff", "-f", kinds), "volume/cache would be created", "job/hello would be created")
	cliHas(t, capiOK(t, "diff", "-f", kinds, "-o", "json"), `"dryRun": true`)
	capiFails(t, "name a file with -f", "diff")
	capiFails(t, "no such file", "diff", "-f", filepath.Join(dir, "missing.yaml"))
	cliHas(t, capiOK(t, "apply", "-f", kinds), "volume/cache created", "job/hello created")
	cliHas(t, capiOK(t, "apply", "-f", kinds), "volume/cache unchanged", "config/extra unchanged", "job/hello unchanged")
	cliHas(t, capiOK(t, "diff", "-f", kinds), "unchanged")
	bad := cliWrite(t, dir, "bad.yaml", "kind: job\nname: broken\n")
	capiFails(t, "", "diff", "-f", bad)
	cliHas(t, capiOK(t, "export", "--kind", "container", "web"), "kind: container", "name: web", "image: test/app:1")
	all := capiOK(t, "export", "--kind", "infra")
	cliHas(t, all, "name: web", "name: cache", "name: hello", "kind: secret")
	cliHas(t, capiOK(t, "export", "--kind", "job"), "name: hello")

	// Jobs: run, runs, logs with their flags, and stop.
	cliHas(t, capiOK(t, "job", "run", "hello"), "")
	cliWait(t, "the job's run", 30*time.Second, func() bool {
		out, _ := capiCLI(t, "", "job", "logs", "hello")
		return strings.Contains(out, "out: from-job")
	})
	runs := capiOK(t, "job", "runs", "hello", "-o", "json")
	cliHas(t, runs, `"status"`)
	cliHas(t, capiOK(t, "job", "runs", "hello"), "status")
	cliHas(t, capiOK(t, "job", "logs", "hello", "--tail", "5"), "from-job")
	cliHas(t, capiOK(t, "job", "logs", "hello", "--follow"), "from-job")
	cliHas(t, capiOK(t, "job", "logs", "hello", "-o", "json"), `"status": "success"`, "from-job")
	capiFails(t, `job hello has no run "zzz"`, "job", "logs", "hello", "--run", "zzz")
	capiFails(t, "not found", "job", "stop", "hello", "--run", "nope")
	cliHas(t, capiOK(t, "job", "show", "hello"), "job/hello", "last")
	capiFails(t, "", "job", "run", "nope")

	// capi infra has what is running, events and top.
	cliHas(t, capiOK(t, "infra", "running"), "web-")
	capiOK(t, "infra", "events")
	if out, err := capiCLI(t, "", "infra", "top"); err != nil && !strings.Contains(err.Error(), "not available") {
		t.Fatalf("infra top: %v\n%s", err, out)
	}

	// A copy by itself, then everything deleted.
	cliHas(t, capiOK(t, "container", "create", "solo", "--image", "test/app:1", "--restart", "never", "--command", "/bin/app", "--command", "echo,solo"), "container/solo created")
	// Several are turned off at once; one that is not there does not keep the
	// others from it.
	cliHas(t, capiFails(t, `container "nope" not found in this workspace`, "container", "stop", "nope", "solo", "web"),
		"container/solo turned off", "container/web turned off")
	cliHas(t, capiOK(t, "container", "show", "solo"), "turned off")
	capiFails(t, "job/hello: run: no run of this job is in progress", "job", "stop", "hello", "nope")
	capiOK(t, "container", "delete", "web", "-y")
	capiOK(t, "container", "delete", "solo", "-y")
	capiOK(t, "job", "delete", "hello", "-y")
}

// edit with no change opens $EDITOR in a terminal; delete asks for the name.
func TestResourceCLIEditorAndConfirm(t *testing.T) {
	cliInfraServer(t, false)
	dir := t.TempDir()
	capiOK(t, "infra", "config", "create", "site", "--data", "greeting=hi", "--label", "team=web")
	t.Setenv("VISUAL", "")

	// The editor changes a value: it is saved.
	t.Setenv("EDITOR", cliEditor(t, dir, "ed1", `sed -i 's/greeting: hi/greeting: changed/' "$1"`))
	out, err := cliTTY(t, "", "infra", "config", "edit", "site")
	if err != nil {
		t.Fatalf("edit in the editor: %v\n%s", err, out)
	}
	cliHas(t, out, "config/site updated")
	cliHas(t, capiOK(t, "infra", "config", "show", "site", "-o", "yaml"), "greeting: changed")

	// $VISUAL comes first; a field taken out of the file is removed.
	capiOK(t, "volume", "create", "v", "--size-mb", "5")
	t.Setenv("VISUAL", cliEditor(t, dir, "vis", `sed -i '/sizeMb/d' "$1"`))
	out, err = cliTTY(t, "", "volume", "edit", "v")
	if err != nil {
		t.Fatalf("edit with VISUAL: %v\n%s", err, out)
	}
	cliLacks(t, capiOK(t, "volume", "show", "v", "-o", "yaml"), "sizeMb: 5")
	t.Setenv("VISUAL", "")

	// Without either, vi (here a stand-in on the PATH).
	bin := t.TempDir()
	cliEditor(t, bin, "vi", `sed -i 's/greeting: changed/greeting: from-vi/' "$1"`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EDITOR", "")
	if out, err := cliTTY(t, "", "infra", "config", "edit", "site"); err != nil {
		t.Fatalf("edit with vi: %v\n%s", err, out)
	}
	cliHas(t, capiOK(t, "infra", "config", "show", "site", "-o", "yaml"), "greeting: from-vi")

	// What goes wrong in the editor is told.
	for _, c := range []struct{ body, want string }{
		{"exit 3", "the editor ended with an error"},
		{`echo '[1, 2' > "$1"`, ""},
		{`printf 'kind: config\nname: a\n---\nkind: config\nname: b\n' > "$1"`, "one resource"},
		{`rm "$1"`, "no such file"},
	} {
		t.Setenv("EDITOR", cliEditor(t, dir, "bad", c.body))
		if out, err := cliTTY(t, "", "infra", "config", "edit", "site"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("editor %q: want %q, got %v\n%s", c.body, c.want, err, out)
		}
	}
	t.Setenv("TMPDIR", filepath.Join(dir, "no-such-dir"))
	if _, err := cliTTY(t, "", "infra", "config", "edit", "site"); err == nil {
		t.Fatal("an editor without a temporary folder")
	}
	t.Setenv("TMPDIR", "")
	if _, err := cliTTY(t, "", "infra", "config", "edit", "nope"); err == nil {
		t.Fatal("editing a missing config opened an editor")
	}

	// delete in a terminal asks for the name.
	if out, err := cliTTY(t, "wrong\n", "infra", "config", "delete", "site"); err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("wrong name: %v\n%s", err, out)
	}
	out, err = cliTTY(t, "site\n", "infra", "config", "delete", "site")
	if err != nil {
		t.Fatalf("confirmed delete: %v\n%s", err, out)
	}
	cliHas(t, out, "config/site deleted", "Type its name")
}

// Every command says when no workspace is chosen.
func TestResourceCLINoWorkspace(t *testing.T) {
	cliInfraServer(t, false)
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "")
	t.Setenv("CAPIVARAFLOW_TOKEN", "")
	t.Setenv("CAPIVARAFLOW_SERVER", "")
	dir := t.TempDir()
	f := cliWrite(t, dir, "v.yaml", "kind: volume\nname: v\n")
	for _, args := range [][]string{
		{"container", "list"}, {"container", "show", "x"}, {"container", "create", "x", "--image", "i"},
		{"container", "edit", "x", "--copies", "2"}, {"container", "delete", "x", "-y"}, {"container", "restart", "x"},
		{"container", "logs", "x"}, {"container", "exec", "x", "--", "true"}, {"container", "shell", "x"},
		{"container", "port-forward", "x", "8080"}, {"container", "cp", "x:/a", dir}, {"diff", "-f", f},
	} {
		capiFails(t, "", args...)
	}
}

// cliFreePort finds a local port nothing listens on.
func cliFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}
