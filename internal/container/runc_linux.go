package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	specs "github.com/opencontainers/runtime-spec/specs-go"
	"golang.org/x/sys/unix"
)

// runc isolates every container: it builds the root file system's view
// (mounts, devices, hidden and read-only paths), keeps the usual
// capabilities, installs the system call filter and starts the program. Init
// calls it from inside the namespaces the engine made (user, PID, network,
// UTS and IPC, which a pod's containers share), so each container gets a
// mount namespace of its own from runc and everything else from its pod.
// Init stays outside the containers' files: it mounts the image's layers,
// keeps the log and the exit code, and reaps what ends.

// mainContainer is the name of the pod's main container; helpers go by
// helperPrefix and their name.
const (
	mainContainer = "main"
	helperPrefix  = "helper-"
)

// id is the name runc knows a container by, its own on the whole server.
func (r *runner) id(name string) string { return filepath.Base(r.dir) + "-" + name }

// ociMount is a mount as runc reads it.
func ociMount(kind, source, target string, options ...string) specs.Mount {
	return specs.Mount{Type: kind, Source: source, Destination: target, Options: options}
}

// ociSpec describes a container to runc. root is its mounted file system and
// etc the /etc files the engine writes for it.
func ociSpec(cfg initConfig, root string, etc []specs.Mount) *specs.Spec {
	mounts := []specs.Mount{
		ociMount("proc", "proc", "/proc", "nosuid", "noexec", "nodev"),
		ociMount("tmpfs", "tmpfs", "/dev", "nosuid", "strictatime", "mode=755", "size=65536k"),
		ociMount("devpts", "devpts", "/dev/pts", "nosuid", "noexec", "newinstance", "ptmxmode=0666", "mode=0620"),
		ociMount("tmpfs", "shm", "/dev/shm", "nosuid", "noexec", "nodev", "mode=1777", "size=65536k"),
		ociMount("mqueue", "mqueue", "/dev/mqueue", "nosuid", "noexec", "nodev"),
	}
	if cfg.Network != NetworkHost {
		mounts = append(mounts, ociMount("sysfs", "sysfs", "/sys", "nosuid", "noexec", "nodev", "ro"))
	} else {
		// A new sysfs needs a network namespace of our own: the host's,
		// read-only, is shown instead.
		mounts = append(mounts, ociMount("bind", "/sys", "/sys", "rbind", "nosuid", "noexec", "nodev", "ro"))
	}
	for _, m := range cfg.Mounts {
		opts := []string{"rbind"}
		if m.ReadOnly {
			opts = append(opts, "ro")
		}
		mounts = append(mounts, ociMount("bind", m.Source, filepath.Join("/", m.Target), opts...))
	}
	for _, t := range cfg.Tmpfs {
		size := t.SizeMB
		if size <= 0 {
			size = TmpfsDefaultMB
		}
		mounts = append(mounts, ociMount("tmpfs", "tmpfs", filepath.Join("/", t.Target), "nosuid", "nodev", "mode=1777", fmt.Sprintf("size=%dm", size)))
	}
	mounts = append(mounts, etc...)
	return &specs.Spec{
		Version: specs.Version,
		Process: ociProcess(cfg, cfg.Args, cfg.Env, cfg.WorkDir, cfg.UID, cfg.GID),
		Root:    &specs.Root{Path: root, Readonly: cfg.ReadOnly},
		Mounts:  mounts,
		Linux: &specs.Linux{
			Namespaces:    []specs.LinuxNamespace{{Type: specs.MountNamespace}},
			MaskedPaths:   maskedPaths,
			ReadonlyPaths: readonlyPaths,
			Seccomp:       seccompRules(),
		},
	}
}

// ociProcess is a program of a container: its own, or one exec starts.
func ociProcess(cfg initConfig, args, env []string, dir string, uid, gid int) *specs.Process {
	if dir == "" {
		dir = "/"
	}
	return &specs.Process{
		Args: args, Env: env, Cwd: filepath.Join("/", dir),
		User:         specs.User{UID: uint32(uid), GID: uint32(gid)},
		Capabilities: &specs.LinuxCapabilities{Bounding: keptCaps, Effective: keptCaps, Permitted: keptCaps},
	}
}

// children keeps account of init's child processes. Init is PID 1: whatever
// loses its parent becomes its child, and runc leaves the programs it starts
// to init the same way.
type children struct {
	mu      sync.Mutex
	waiters map[int]chan syscall.WaitStatus
	// While runc is starting a program its pid is not known yet, and the
	// program may already have ended: what ends meanwhile is remembered.
	starting int
	early    map[int]syscall.WaitStatus
}

var procs = &children{waiters: map[int]chan syscall.WaitStatus{}, early: map[int]syscall.WaitStatus{}}

// watch reaps for as long as init runs. It also looks every second, like
// tini: a SIGCHLD the runtime could not hand over (its channel full) never
// leaves a zombie behind or the container running after its workload ended.
func (p *children) watch() {
	ended := make(chan os.Signal, 16)
	signal.Notify(ended, syscall.SIGCHLD)
	go func() {
		tick := time.NewTicker(time.Second)
		for {
			select {
			case <-ended:
			case <-tick.C:
			}
			p.reap()
		}
	}()
}

// reap collects every ended child and says whether none is left.
func (p *children) reap() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
		if err == syscall.EINTR {
			continue
		}
		if pid <= 0 || err != nil {
			return err == syscall.ECHILD
		}
		if ch := p.waiters[pid]; ch != nil {
			delete(p.waiters, pid)
			ch <- ws
		} else if p.starting > 0 {
			p.early[pid] = ws
		}
	}
}

// start runs a program and returns the channel that tells how it ended.
func (p *children) start(prog string, args []string, attr *os.ProcAttr) (int, chan syscall.WaitStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	proc, err := os.StartProcess(prog, args, attr)
	if err != nil {
		return 0, nil, err
	}
	ch := make(chan syscall.WaitStatus, 1)
	p.waiters[proc.Pid] = ch
	return proc.Pid, ch, nil
}

// begin and end surround a start by runc; end returns the channel of the
// program runc left behind (none when pid is 0).
func (p *children) begin() {
	p.mu.Lock()
	p.starting++
	p.mu.Unlock()
}

func (p *children) end(pid int) chan syscall.WaitStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ch chan syscall.WaitStatus
	if pid > 0 {
		ch = make(chan syscall.WaitStatus, 1)
		if ws, ok := p.early[pid]; ok {
			ch <- ws
		} else {
			p.waiters[pid] = ch
		}
	}
	if p.starting--; p.starting == 0 {
		clear(p.early)
	}
	return ch
}

// runner calls runc for the containers of one pod.
type runner struct {
	bin string // the runc binary
	dir string // the container's directory: bundles, runc's state
	seq struct {
		sync.Mutex
		n int
	}
	started chan struct{} // closed once the main container runs, or cannot
}

// program is something runc started: its pid and how it ends.
type program struct {
	pid  int
	done chan syscall.WaitStatus
}

// startError is runc refusing to start a program, with the exit code a shell
// gives in that case.
type startError struct {
	msg  string
	code int
}

func (e *startError) Error() string { return e.msg }

// call runs a runc command that starts a program in the background, with
// files as the program's stdin, stdout and stderr.
func (r *runner) call(files []*os.File, args ...string) (program, error) {
	r.seq.Lock()
	r.seq.n++
	base := filepath.Join(r.dir, "runc-"+strconv.Itoa(r.seq.n))
	r.seq.Unlock()
	pidFile, logFile := base+".pid", base+".log"
	defer os.Remove(pidFile)
	defer os.Remove(logFile)
	// args[0] is the runc command; its own options follow it.
	full := append([]string{"runc", "--root", filepath.Join(r.dir, "runc"), "--log", logFile, "--log-format", "json", args[0], "--detach", "--pid-file", pidFile}, args[1:]...)
	// Its own complaints go to its log, not into the container's output.
	procs.begin()
	_, ended, err := procs.start(r.bin, full, &os.ProcAttr{Dir: r.dir, Files: files, Env: []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "XDG_RUNTIME_DIR=" + r.dir}})
	if err != nil {
		procs.end(0)
		return program{}, fmt.Errorf("runc: %w", err)
	}
	if ws := <-ended; waitCode(ws) != 0 {
		procs.end(0)
		return program{}, runcError(logFile, waitCode(ws))
	}
	raw, err := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		procs.end(0)
		return program{}, errors.New("runc did not say which process it started")
	}
	return program{pid: pid, done: procs.end(pid)}, nil
}

// runcError reads why runc refused from its log.
func runcError(logFile string, code int) error {
	msg := fmt.Sprintf("runc ended with exit code %d", code)
	raw, _ := os.ReadFile(logFile)
	for _, l := range strings.Split(string(raw), "\n") {
		var rec struct{ Level, Msg string }
		if json.Unmarshal([]byte(l), &rec) == nil && (rec.Level == "error" || rec.Level == "fatal") && rec.Msg != "" {
			msg = rec.Msg
		}
	}
	e := &startError{msg: msg, code: 126}
	if _, after, ok := strings.Cut(msg, "unable to start container process: "); ok {
		e.msg = after
	}
	if strings.Contains(msg, "executable file not found") || strings.Contains(msg, "no such file or directory") {
		e.code = 127
	}
	return e
}

// run starts a container of the pod described by spec.
func (r *runner) run(name string, spec *specs.Spec, files []*os.File) (program, error) {
	bundle := filepath.Join(r.dir, "bundle", name)
	if err := os.MkdirAll(bundle, 0o700); err != nil {
		return program{}, err
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return program{}, err
	}
	if err := os.WriteFile(filepath.Join(bundle, "config.json"), raw, 0o600); err != nil {
		return program{}, err
	}
	return r.call(files, "run", "--bundle", bundle, r.id(name))
}

// exec starts another program in a container. With a terminal, runc makes
// one inside the container and tty is its other end; files are then not used.
func (r *runner) exec(name string, p *specs.Process, files []*os.File) (prog program, tty *os.File, err error) {
	f, err := os.CreateTemp(r.dir, "exec-*.json")
	if err != nil {
		return prog, nil, err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	f.Close()
	if err != nil {
		return prog, nil, err
	}
	args := []string{"exec", "--process", f.Name()}
	if !p.Terminal {
		prog, err = r.call(files, append(args, r.id(name))...)
		return prog, nil, err
	}
	// The path of a socket is short by law of the kernel: it is given
	// relative to the container's directory, where runc runs.
	sock := strings.TrimSuffix(filepath.Base(f.Name()), ".json") + ".sock"
	d, err := os.Open(r.dir)
	if err != nil {
		return prog, nil, err
	}
	defer d.Close()
	l, err := net.Listen("unix", fmt.Sprintf("/proc/self/fd/%d/%s", d.Fd(), sock))
	if err != nil {
		return prog, nil, err
	}
	defer l.Close()
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return prog, nil, err
	}
	defer null.Close()
	got := make(chan *os.File, 1)
	go func() { got <- receiveTTY(l) }()
	prog, err = r.call([]*os.File{null, null, null}, append(args, "--console-socket", sock, r.id(name))...)
	if err != nil {
		l.Close()
		if t := <-got; t != nil {
			t.Close()
		}
		return prog, nil, err
	}
	if tty = <-got; tty == nil {
		_ = syscall.Kill(prog.pid, syscall.SIGKILL)
		return prog, nil, errors.New("runc made no terminal")
	}
	return prog, tty, nil
}

// receiveTTY takes the terminal runc hands over.
func receiveTTY(l net.Listener) *os.File {
	c, err := l.Accept()
	if err != nil {
		return nil
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	buf, oob := make([]byte, 4096), make([]byte, syscall.CmsgSpace(4))
	_, noob, _, _, err := c.(*net.UnixConn).ReadMsgUnix(buf, oob)
	if err != nil {
		return nil
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:noob])
	if err != nil || len(msgs) == 0 {
		return nil
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return nil
	}
	unix.CloseOnExec(fds[0])
	return os.NewFile(uintptr(fds[0]), "terminal")
}
