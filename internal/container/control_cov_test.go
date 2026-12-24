package container

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

type lines []string

func (l *lines) write(stream, text string) { *l = append(*l, stream+": "+text) }

// The copy's log names the helper, and one that ends stops the copy.
func TestHelperLog(t *testing.T) {
	var l lines
	prefixed{&l, "[side] "}.write("stdout", "hello")
	if code := helperEnded("side", 0, &l); code != 1 {
		t.Fatalf("a helper that ended well stops the copy with 1, got %d", code)
	}
	if code := helperEnded("side", 3, &l); code != 3 {
		t.Fatalf("helper code: %d", code)
	}
	if len(l) != 3 || l[0] != "stdout: [side] hello" || !strings.Contains(l[1], "helper side ended (exit code 0)") {
		t.Fatalf("log: %q", l)
	}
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
