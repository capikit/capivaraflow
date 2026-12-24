package container

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	specs "github.com/opencontainers/runtime-spec/specs-go"
)

// What a copy asks for reaches runc: files, folders in memory, users, limits
// of what the program may do.
func TestOCISpec(t *testing.T) {
	cfg := initConfig{Args: []string{"/app"}, Env: []string{"A=b"}, WorkDir: "srv", UID: 7, GID: 8, ReadOnly: true,
		Mounts: []Mount{{Source: "/vol", Target: "data", ReadOnly: true}, {Source: "/other", Target: "/more"}}, Tmpfs: []Tmpfs{{Target: "/scratch"}}}
	s := ociSpec(cfg, "/root", []specs.Mount{ociMount("bind", "/c/etc/hosts", "/etc/hosts", "bind")})
	at := func(target string) specs.Mount {
		i := slices.IndexFunc(s.Mounts, func(m specs.Mount) bool { return m.Destination == target })
		if i < 0 {
			t.Fatalf("nothing mounted at %s", target)
		}
		return s.Mounts[i]
	}
	if m := at("/data"); m.Source != "/vol" || !slices.Contains(m.Options, "ro") {
		t.Errorf("read-only volume: %+v", m)
	}
	if m := at("/more"); slices.Contains(m.Options, "ro") {
		t.Errorf("volume: %+v", m)
	}
	if m := at("/scratch"); !slices.Contains(m.Options, "size=64m") && TmpfsDefaultMB == 64 {
		t.Errorf("folder in memory: %+v", m)
	}
	at("/etc/hosts")
	if m := at("/sys"); m.Type != "sysfs" {
		t.Errorf("/sys: %+v", m)
	}
	if p := s.Process; p.Cwd != "/srv" || p.User.UID != 7 || p.User.GID != 8 || p.Terminal || !s.Root.Readonly {
		t.Errorf("program: %+v", p)
	}
	if n := s.Linux.Namespaces; len(n) != 1 || n[0].Type != specs.MountNamespace {
		t.Errorf("namespaces: %+v", n)
	}
	cfg.Network = NetworkHost
	s = ociSpec(cfg, "/root", nil)
	if m := at("/sys"); m.Type != "bind" || !slices.Contains(m.Options, "ro") {
		t.Errorf("/sys on the server's network: %+v", m)
	}
}

func TestRuncError(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	for _, c := range []struct {
		log, msg string
		code     int
	}{
		{`{"level":"warning","msg":"never mind"}` + "\n" + `{"level":"error","msg":"runc run failed: unable to start container process: exec: \"nope\": executable file not found in $PATH"}`, `exec: "nope": executable file not found in $PATH`, 127},
		{`{"level":"error","msg":"runc run failed: something else"}`, "runc run failed: something else", 126},
		{"not json", "runc ended with exit code 9", 126},
	} {
		if err := os.WriteFile(log, []byte(c.log), 0o600); err != nil {
			t.Fatal(err)
		}
		err := runcError(log, 9)
		if err.Error() != c.msg || startCode(err) != c.code {
			t.Errorf("%q, code %d; want %q, %d", err, startCode(err), c.msg, c.code)
		}
	}
	if startCode(errors.New("other")) != 126 {
		t.Error("the code of any other error")
	}
}

// runc missing or gone is said, not waited for.
func TestRunnerWithoutRunc(t *testing.T) {
	r := &runner{bin: filepath.Join(t.TempDir(), "runc"), dir: t.TempDir()}
	null, _ := os.Open(os.DevNull)
	defer null.Close()
	files := []*os.File{null, null, null}
	if _, err := r.run("main", &specs.Spec{}, files); err == nil || !strings.Contains(err.Error(), "runc") {
		t.Errorf("run: %v", err)
	}
	if _, _, err := r.exec("main", &specs.Process{}, files); err == nil {
		t.Error("exec went through")
	}
	if _, tty, err := r.exec("main", &specs.Process{Terminal: true}, nil); err == nil || tty != nil {
		t.Error("exec with a terminal went through")
	}
	if left, _ := filepath.Glob(filepath.Join(r.dir, "exec-*")); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
	gone := &runner{bin: r.bin, dir: filepath.Join(r.dir, "gone")}
	if err := os.WriteFile(gone.dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := gone.run("main", &specs.Spec{}, files); err == nil {
		t.Error("run without a folder")
	}
	if _, _, err := gone.exec("main", &specs.Process{}, files); err == nil {
		t.Error("exec without a folder")
	}
}

// Only a message that carries a terminal gives one.
func TestReceiveTTY(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s")
	for name, send := range map[string]func(c *net.UnixConn){
		"nothing": func(*net.UnixConn) {},
		"text":    func(c *net.UnixConn) { _, _ = c.Write([]byte("hello")) },
		"a file": func(c *net.UnixConn) {
			null, _ := os.Open(os.DevNull)
			defer null.Close()
			_, _, _ = c.WriteMsgUnix([]byte("t"), syscall.UnixRights(int(null.Fd())), nil)
		},
	} {
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			c, err := net.Dial("unix", sock)
			if err == nil {
				send(c.(*net.UnixConn))
				c.Close()
			}
		}()
		f := receiveTTY(l)
		if (f != nil) != (name == "a file") {
			t.Errorf("%s: %v", name, f)
		}
		if f != nil {
			f.Close()
		}
		l.Close()
		if receiveTTY(l) != nil {
			t.Error("a terminal from a closed socket")
		}
	}
}

// A program that ended before its pid was known is not lost.
func TestChildrenThatEndEarly(t *testing.T) {
	p := &children{waiters: map[int]chan syscall.WaitStatus{}, early: map[int]syscall.WaitStatus{}}
	p.begin()
	p.early[42] = syscall.WaitStatus(3 << 8)
	select {
	case ws := <-p.end(42):
		if waitCode(ws) != 3 {
			t.Errorf("code %d", waitCode(ws))
		}
	case <-time.After(time.Second):
		t.Fatal("lost")
	}
	if len(p.early) != 0 || p.starting != 0 {
		t.Errorf("kept: %+v", p)
	}
}

// A container started before runc came in keeps the init it has, which takes
// the end of a terminal made by the engine.
func TestTerminalOfAnOlderContainer(t *testing.T) {
	dir := t.TempDir()
	l, err := net.Listen("unix", filepath.Join(dir, "ctl.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { // the older init
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			uc := c.(*net.UnixConn)
			buf, oob := make([]byte, 4096), make([]byte, syscall.CmsgSpace(3*4))
			_, noob, _, _, _ := uc.ReadMsgUnix(buf, oob)
			if noob == 0 {
				_, _ = c.Write([]byte("error bad request\n"))
				c.Close()
				continue
			}
			msgs, _ := syscall.ParseSocketControlMessage(oob[:noob])
			fds, _ := syscall.ParseUnixRights(&msgs[0])
			_, _ = syscall.Write(fds[1], []byte("hello"))
			for _, fd := range fds {
				syscall.Close(fd)
			}
			_, _ = c.Write([]byte("exit 5\n"))
			c.Close()
		}
	}()
	var out bytes.Buffer
	code, err := (&Native{}).execTTY(context.Background(), &native{dir: dir}, []byte("{}"), ExecSpec{TTY: true, Rows: 24, Cols: 80, Stdout: &out})
	if err != nil || code != 5 || out.String() != "hello" {
		t.Errorf("%d %v %q", code, err, out.String())
	}
}

// A program that is not there is said the way a shell says it, wherever it
// was asked for, and what surrounds it goes on or ends as it should.
func TestProgramsThatDoNotStart(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	missing := []string{"nope"}
	says := func(name string, code, want int, text string) {
		t.Helper()
		if code != want || !strings.Contains(text, "not found") {
			t.Errorf("%s: exit code %d, want %d: %q", name, code, want, text)
		}
	}
	once := func(s Spec) Result {
		t.Helper()
		s.Image = "test/app:1"
		res, err := n.RunOnce(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := once(Spec{Cmd: missing})
	says("the main program", res.ExitCode, 127, res.Stderr)
	for _, first := range []bool{true, false} {
		res = once(Spec{Cmd: []string{"/bin/app", "trap", "30", "0"}, Helpers: []Helper{{Name: "side", Image: "test/app:1", Cmd: missing, Once: first}}})
		says("a helper", res.ExitCode, 127, res.Stderr)
	}

	c, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "30", "0"}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := n.Exec(ctx, c.ID, ExecSpec{Cmd: missing, Stderr: &out})
	if err != nil {
		t.Fatal(err)
	}
	says("a command", code, 127, out.String())
	if _, err := n.Exec(ctx, c.ID, ExecSpec{Cmd: missing, TTY: true}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a command with a terminal: %v", err)
	}
	// A command nobody waits for any more ends; the container goes on.
	for _, tty := range []bool{false, true} {
		short, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		began := time.Now()
		if _, err := n.Exec(short, c.ID, ExecSpec{Cmd: []string{"/bin/app", "trap", "30", "0"}, TTY: tty}); err == nil || time.Since(began) > 5*time.Second {
			t.Errorf("a cancelled command (terminal %v): %v after %s", tty, err, time.Since(began))
		}
		stop()
	}
	if got, _ := n.Inspect(ctx, c.ID); got.State != "running" {
		t.Errorf("the container is %s", got.State)
	}
}
