package container

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Pause, resume and new limits write the container's cgroup files; a
// folder stands in for the cgroup so this runs where the server has none.
func TestControlsFakeGroup(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "10", "21"}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, info.ID)

	realBase, realNote := n.cg.base, n.cg.note
	n.cg.base, n.cg.note = "", "test: off"
	if err := n.Pause(ctx, info.ID); err == nil || !strings.Contains(err.Error(), "test: off") {
		t.Fatalf("pause without cgroups: %v", err)
	}
	base := t.TempDir()
	n.cg.base = base
	if err := n.SetLimits(ctx, info.ID, 64, 1); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("limits with the group gone: %v", err)
	}
	group := filepath.Join(base, "c-"+info.ID[:12])
	if err := os.MkdirAll(group, 0o755); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(group, name))
		return strings.TrimSpace(string(b))
	}

	if err := n.Pause(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, info.ID); got.State != StatePaused || read("cgroup.freeze") != "1" {
		t.Fatalf("paused: %s %q", got.State, read("cgroup.freeze"))
	}
	if err := n.Signal(ctx, info.ID, "USR1"); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("signal while paused: %v", err)
	}
	if err := n.Resume(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, info.ID); got.State != "running" || read("cgroup.freeze") != "0" {
		t.Fatalf("resumed: %s", got.State)
	}

	if err := n.SetLimits(ctx, info.ID, -1, 0); err == nil {
		t.Fatal("a negative limit was taken")
	}
	if err := n.SetLimits(ctx, info.ID, 128, 0.5); err != nil {
		t.Fatal(err)
	}
	if read("memory.max") != "134217728" || read("cpu.max") != "50000 100000" {
		t.Fatalf("limits: %q %q", read("memory.max"), read("cpu.max"))
	}
	if err := n.SetLimits(ctx, info.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
	if read("memory.max") != "max" || read("cpu.max") != "max 100000" {
		t.Fatalf("no limits: %q %q", read("memory.max"), read("cpu.max"))
	}
	// With a server default, "no limit" means the default.
	n.SetDefaultMemory(256)
	if err := n.SetLimits(ctx, info.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
	if read("memory.max") != "268435456" || n.DefaultMemoryMB() != 256 {
		t.Fatalf("default limit: %q", read("memory.max"))
	}
	n.SetDefaultMemory(0)
	// A limits file that cannot be written says which.
	for _, f := range []string{"memory.max", "cpu.max"} {
		os.Remove(filepath.Join(group, f))
		if err := os.Mkdir(filepath.Join(group, f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := n.SetLimits(ctx, info.ID, 32, 0); err == nil {
			t.Fatalf("%s unwritable, no error", f)
		}
		os.Remove(filepath.Join(group, f))
	}
	os.Remove(filepath.Join(group, "cgroup.freeze"))
	if err := os.Mkdir(filepath.Join(group, "cgroup.freeze"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := n.Pause(ctx, info.ID); err == nil || !strings.Contains(err.Error(), "freeze") {
		t.Fatalf("freeze unwritable: %v", err)
	}
	os.Remove(filepath.Join(group, "cgroup.freeze"))

	// SIGUSR1 reaches the workload, which ends with 21; then it is not running.
	if err := n.Signal(ctx, info.ID, "usr1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		got, _ := n.Inspect(ctx, info.ID)
		if got.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the signal did not end it")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, f := range []func() error{
		func() error { return n.Pause(ctx, info.ID) },
		func() error { return n.SetLimits(ctx, info.ID, 1, 0) },
		func() error { return n.Signal(ctx, info.ID, "hup") },
	} {
		if err := f(); !errors.Is(err, ErrNotRunning) {
			t.Fatalf("on a stopped container: %v", err)
		}
	}
	if err := n.Signal(ctx, "nope-nope", "hup"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown container: %v", err)
	}

	// SIGKILL ends the whole container.
	n.cg.base, n.cg.note = realBase, realNote
	killed, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "10", "0"}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, killed.ID)
	if err := n.Signal(ctx, killed.ID, "KILL"); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Inspect(ctx, killed.ID); got.State == "running" {
		t.Fatalf("killed: %s", got.State)
	}
}

// pipeGate is a helper's gate: what release writes, giveUp closes.
func pipeGate(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return r, w
}

func startProc(t *testing.T, args ...string) int {
	t.Helper()
	p, err := os.StartProcess(args[0], args, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	return p.Pid
}

type lines []string

func (l *lines) write(stream, text string) { *l = append(*l, stream+": "+text) }

// Once-helpers run one after the other; the first that fails stops the
// rest, and a signal init gets goes to the one running.
func TestRunOnceHelpers(t *testing.T) {
	sh, err := os.Stat("/bin/sh")
	if err != nil || sh.IsDir() {
		t.Skip("no /bin/sh")
	}
	saved := initSignals
	initSignals = make(chan os.Signal, 2)
	t.Cleanup(func() { initSignals = saved })

	gr1, gw1 := pipeGate(t)
	gr2, gw2 := pipeGate(t)
	_, gw3 := pipeGate(t)
	helpers := []*podHelper{
		{cfg: helperConfig{Name: "ok", Once: true}, pid: startProc(t, "/bin/sh", "-c", "exit 0"), gate: gw1},
		{cfg: helperConfig{Name: "beside"}, gate: gw3},
		{cfg: helperConfig{Name: "bad", Once: true}, pid: startProc(t, "/bin/sh", "-c", "exit 4"), gate: gw2},
	}
	code, name := runOnce(helpers)
	if code != 4 || name != "bad" {
		t.Fatalf("runOnce: %d %q", code, name)
	}
	b := make([]byte, 1)
	if n, _ := gr1.Read(b); n != 1 || b[0] != 1 {
		t.Fatal("the first helper was not let go")
	}
	if n, _ := gr2.Read(b); n != 1 {
		t.Fatal("the second helper was not let go")
	}
	if helpers[0].pid != 0 || helpers[1].pid != 0 {
		t.Fatal("ended helpers keep their pid")
	}

	// A signal goes to the running helper (SIGCHLD is not passed on).
	_, gw4 := pipeGate(t)
	slow := &podHelper{cfg: helperConfig{Name: "slow", Once: true}, pid: startProc(t, "/bin/sh", "-c", "sleep 30"), gate: gw4}
	initSignals <- syscall.SIGCHLD
	initSignals <- syscall.SIGTERM
	code, name = runOnce([]*podHelper{slow})
	if code == 0 || name != "slow" {
		t.Fatalf("signalled helper: %d %q", code, name)
	}
	// One whose process is not this one's child ends as 125.
	_, gw5 := pipeGate(t)
	if code, _ := runOnce([]*podHelper{{cfg: helperConfig{Name: "x", Once: true}, pid: 1 << 22, gate: gw5}}); code != 125 {
		t.Fatalf("not a child: %d", code)
	}
	if code, name := runOnce(nil); code != 0 || name != "" {
		t.Fatalf("no helpers: %d %q", code, name)
	}

	// giveUp closes the gates of those still waiting: they read nothing.
	gr6, gw6 := pipeGate(t)
	giveUp([]*podHelper{{gate: gw6}})
	if n, _ := gr6.Read(b); n != 0 {
		t.Fatal("a helper given up on read a byte")
	}

	var l lines
	prefixed{&l, "[side] "}.write("stdout", "hello")
	if code := helperEnded("side", 0, &l); code != 1 {
		t.Fatalf("a helper that ended well stops the pod with 1, got %d", code)
	}
	if code := helperEnded("side", 3, &l); code != 3 {
		t.Fatalf("helper code: %d", code)
	}
	if len(l) != 3 || l[0] != "stdout: [side] hello" || !strings.Contains(l[1], "helper side ended (exit code 0)") {
		t.Fatalf("log: %q", l)
	}
}

// A helper's start checks its argument and the pod's configuration before
// it builds its root.
func TestRunPodHelperArgs(t *testing.T) {
	dir := t.TempDir()
	if err := runPodHelper("x|" + dir); err == nil || !strings.Contains(err.Error(), "bad helper argument") {
		t.Fatalf("bad index: %v", err)
	}
	if err := runPodHelper("0"); err == nil {
		t.Fatal("no folder accepted")
	}
	if err := runPodHelper("0|" + dir); err == nil {
		t.Fatal("no configuration accepted")
	}
	os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600)
	if err := runPodHelper("0|" + dir); err == nil {
		t.Fatal("broken configuration accepted")
	}
	raw, _ := json.Marshal(initConfig{Helpers: []helperConfig{{Name: "h", Args: []string{"/bin/true"},
		Lower: filepath.Join(dir, "missing"), Upper: filepath.Join(dir, "u"), Work: filepath.Join(dir, "w"), Merged: filepath.Join(dir, "m")}}})
	os.WriteFile(filepath.Join(dir, "config.json"), raw, 0o600)
	if err := runPodHelper("3|" + dir); err == nil || !strings.Contains(err.Error(), "no helper 3") {
		t.Fatalf("index out of range: %v", err)
	}
	if os.Geteuid() != 0 {
		// Building the helper's root needs the container's namespaces.
		if err := runPodHelper("0|" + dir); err == nil {
			t.Fatal("a root was built outside a container")
		}
	}
}

// startHelpers starts nothing for a pod without helpers; with one it
// starts a process per helper, or says which could not start.
func TestStartHelpers(t *testing.T) {
	if hs, err := startHelpers(t.TempDir(), initConfig{}, nil); hs != nil || err != nil {
		t.Fatalf("no helpers: %v %v", hs, err)
	}
	dir := t.TempDir()
	lw := &logWriter{}
	hs, err := startHelpers(dir, initConfig{Helpers: []helperConfig{{Name: "h"}}}, lw)
	if err != nil {
		if !strings.Contains(err.Error(), "helper h") {
			t.Fatalf("error names the helper: %v", err)
		}
		return
	}
	// It started (the machine allows a new mount namespace): it finds no
	// configuration and ends; giving up closes its gate.
	giveUp(hs)
	var ws syscall.WaitStatus
	_, _ = syscall.Wait4(hs[0].pid, &ws, 0, nil)
}

// The container's /etc gets more hosts and its own name servers.
func TestWriteEtcHostsAndDNS(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "merged")
	os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	writeEtc(root, initConfig{Merged: root, Hostname: "web", Net: &netAddrs{Address: "10.88.0.5/24"},
		Hosts: map[string]string{"db.example.com": "203.0.113.7", "api.example.com": "203.0.113.8"}, DNS: []string{"203.0.113.53"}})
	hosts, _ := os.ReadFile(filepath.Join(dir, "etc", "hosts"))
	if !strings.Contains(string(hosts), "203.0.113.8\tapi.example.com\n203.0.113.7\tdb.example.com\n") || !strings.Contains(string(hosts), "10.88.0.5\tweb") {
		t.Fatalf("hosts: %q", hosts)
	}
	resolv, _ := os.ReadFile(filepath.Join(dir, "etc", "resolv.conf"))
	if string(resolv) != "nameserver 203.0.113.53\n" {
		t.Fatalf("resolv.conf: %q", resolv)
	}
}
