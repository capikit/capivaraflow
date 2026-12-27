package container

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	specs "github.com/opencontainers/runtime-spec/specs-go"
	"golang.org/x/sys/unix"

	"capivaraflow/internal/oci"
)

// InitArg is the hidden first argument that turns the capivaraflow binary into a
// container's init process (PID 1 inside the container).
const InitArg = "__container-init"

// initConfig is what the engine tells init (config.json in the container dir).
type initConfig struct {
	Lower string `json:"lower"` // overlay lowerdir: top first, ":"-separated
	// LowerBase, when set, is the directory relative Lower paths start from
	// (keeps the mount options short for images with many layers).
	LowerBase string   `json:"lowerBase,omitempty"`
	Upper     string   `json:"upper"`
	Work      string   `json:"work"`
	Merged    string   `json:"merged"`
	Args      []string `json:"args"`
	Env       []string `json:"env"`
	WorkDir   string   `json:"workDir"`
	Hostname  string   `json:"hostname"`
	Network   string   `json:"network"`
	Mounts    []Mount  `json:"mounts"`
	UID       int      `json:"uid"`
	GID       int      `json:"gid"`
	// MappedIDs: the engine maps a range of users after start (fd 4 tells
	// when), and the workload may set its groups.
	MappedIDs bool `json:"mappedIds,omitempty"`
	// Net configures eth0 on a named network.
	Net *netAddrs `json:"net,omitempty"`
	// LogMaxSize (bytes) and LogMaxFiles bound log.jsonl; zero means the
	// defaults.
	LogMaxSize  int64 `json:"logMaxSize,omitempty"`
	LogMaxFiles int   `json:"logMaxFiles,omitempty"`
	// ReadOnly, Tmpfs, DNS and Hosts: see Spec.
	ReadOnly bool              `json:"readOnly,omitempty"`
	Tmpfs    []Tmpfs           `json:"tmpfs,omitempty"`
	DNS      []string          `json:"dns,omitempty"`
	Hosts    map[string]string `json:"hosts,omitempty"`
	// Helpers are the pod's other containers (pod_linux.go).
	Helpers []helperConfig `json:"helpers,omitempty"`
	// Runc is the runc binary that isolates this container (runc_linux.go).
	// Containers started before there was one have none.
	Runc string `json:"runc,omitempty"`
}

// logRecord is one line of log.jsonl.
type logRecord struct {
	T time.Time `json:"t"`
	S string    `json:"s"`
	M string    `json:"m"`
}

// exit ends init. The coverage of the tests is written before it.
var exit = os.Exit

// InitMain runs inside the new namespaces. It never returns. Besides a
// container directory, dir may name a helper mode (helperProbe...), which
// waits for the engine to map users, does one thing and exits.
func InitMain(dir string) {
	if !filepath.IsAbs(dir) {
		if !remapped() {
			waitGate()
			if err := regainCaps(); err != nil {
				fmt.Fprintln(os.Stderr, "regain capabilities:", err)
				exit(1)
			}
		}
		var err error
		switch {
		case dir == helperProbe:
			err = probeMounts()
		case dir == helperIDs:
			err = probeIDs()
		case strings.HasPrefix(dir, helperRemove):
			err = removeAll(strings.TrimPrefix(dir, helperRemove))
		case strings.HasPrefix(dir, helperChown):
			err = chownTree(strings.TrimPrefix(dir, helperChown))
		case strings.HasPrefix(dir, helperSize):
			// Root of the namespace reads the folders of every container user.
			size, _ := treeBytes(context.Background(), strings.TrimPrefix(dir, helperSize))
			_, err = fmt.Fprintln(os.Stdout, size)
		case strings.HasPrefix(dir, helperPack):
			err = packTree(strings.TrimPrefix(dir, helperPack), os.Stdout, func() error {
				_, err := io.ReadFull(os.Stdin, make([]byte, 1)) // PackVolume's word
				return err
			})
		case strings.HasPrefix(dir, helperLayer):
			err = oci.PackDiff(strings.TrimPrefix(dir, helperLayer), os.Stdout)
		case strings.HasPrefix(dir, helperMove):
			src, dst, _ := strings.Cut(strings.TrimPrefix(dir, helperMove), "\n")
			err = os.Rename(src, dst)
		case strings.HasPrefix(dir, helperRestore):
			err = restoreTree(strings.TrimPrefix(dir, helperRestore), os.Stdin)
		case strings.HasPrefix(dir, helperUnpack):
			// Root of the namespace keeps every file's owner.
			err = unpackLayer(strings.TrimPrefix(dir, helperUnpack), os.Stdin)
		default:
			err = fmt.Errorf("unknown helper %q", dir)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			exit(1)
		}
		exit(0)
	}
	code, err := runInit(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "capivaraflow container init:", err)
		if code == 0 {
			code = 125
		}
	}
	exit(code)
}

func runInit(dir string) (int, error) {
	catchSignals()
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return 125, err
	}
	var cfg initConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return 125, err
	}
	if cfg.MappedIDs && !remapped() {
		if gate := os.NewFile(4, "ids"); gate != nil {
			b := make([]byte, 1)
			if n, _ := gate.Read(b); n == 0 {
				return 125, fmt.Errorf("users were not mapped")
			}
			gate.Close()
		}
		if err := regainCaps(); err != nil {
			return 125, fmt.Errorf("regain capabilities: %w", err)
		}
	}
	procs.watch()
	// The log is rotated through dirf.
	exitf, err := os.OpenFile(filepath.Join(dir, "exit"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 125, err
	}
	dirf, err := os.Open(dir)
	if err != nil {
		return 125, err
	}
	logf, err := openLogWriter(dirf, cfg.LogMaxSize, cfg.LogMaxFiles)
	if err != nil {
		return 125, err
	}
	sock := fmt.Sprintf("/proc/self/fd/%d/ctl.sock", dirf.Fd())
	_ = os.Remove(sock)
	ctl, err := net.Listen("unix", sock)
	if err != nil {
		return 125, fmt.Errorf("control socket: %w", err)
	}
	if cfg.Network != NetworkHost {
		if err := loopbackUp(); err != nil {
			return 125, fmt.Errorf("loopback: %w", err)
		}
	}
	if cfg.Net != nil {
		if err := setupEth0(*cfg.Net); err != nil {
			return 125, fmt.Errorf("network: %w", err)
		}
	}
	if err := ownView(); err != nil {
		return 125, err
	}
	if cfg.Hostname != "" {
		_ = syscall.Sethostname([]byte(cfg.Hostname))
	}
	// What runc kept of an earlier start names processes long gone.
	_ = os.RemoveAll(filepath.Join(dir, "runc"))
	_ = os.RemoveAll(filepath.Join(dir, "bundle"))
	pod := &runner{bin: cfg.Runc, dir: dir, started: make(chan struct{})}
	spec, err := prepareRoot(cfg)
	if err != nil {
		return 125, err
	}
	helpers, err := prepareHelperRoots(cfg)
	if err != nil {
		return 125, err
	}
	// The engine takes eth0 through ctl.sock before letting the workload go.
	go serveControl(ctl, cfg, pod)
	// Wait for the engine (network, cgroup placement) before starting the workload.
	if gate := os.NewFile(3, "gate"); gate != nil {
		b := make([]byte, 1)
		_, _ = gate.Read(b)
		gate.Close()
	}
	if code, name := runOnce(pod, helpers, logf); code != 0 {
		logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s ended with exit code %d; the main container does not start", name, code))
		fmt.Fprintf(exitf, "%d", code)
		return code, nil
	}
	return supervise(cfg, spec, pod, logf, exitf, helpers)
}

// ownView gives init a mount tree of its own, with the /proc of the
// container's processes, which runc needs. Nothing in a container may look
// into init, which sees the server's files as the engine's user does.
func ownView() error {
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make / private: %w", err)
	}
	if err := syscall.Mount("proc", "/proc", "proc", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}
	// The engine keeps the pod's cgroup and its limits: runc must not move a
	// container into one of its own, outside them.
	if _, err := os.Stat(cgroupRoot); err == nil {
		if err := bindAtReadonly(cgroupRoot, cgroupRoot); err != nil {
			return fmt.Errorf("cgroups: %w", err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("close init to the container: %w", err)
	}
	return nil
}

// probeMounts does what ownView needs first: make the mount tree private
// and mount a file system. Some kernels let unprivileged users create user
// namespaces but refuse mounts in them (Ubuntu 23.10+ without an AppArmor
// profile for the binary).
func probeMounts() error {
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make / private: %w", err)
	}
	if err := syscall.Mount("tmpfs", os.TempDir(), "tmpfs", 0, "size=64k"); err != nil {
		return fmt.Errorf("mount tmpfs: %w", err)
	}
	return nil
}

// bindAtReadonly binds src read-only at target. In a user namespace the
// remount must keep nosuid, nodev and noexec where the kernel locked them, so
// they are read back first.
func bindAtReadonly(src, target string) error {
	if err := unix.Mount(src, target, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return err
	}
	var s unix.Statfs_t
	if err := unix.Statfs(target, &s); err != nil {
		return err
	}
	keep := uintptr(s.Flags) & (unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC)
	return unix.Mount("", target, "", keep|unix.MS_BIND|unix.MS_REMOUNT|unix.MS_RDONLY, "")
}

// prepareRoot mounts the image's layers and returns the container as runc
// is to make it.
func prepareRoot(cfg initConfig) (*specs.Spec, error) {
	// runc wants the root's real path; the data directory may sit behind a link.
	root, err := filepath.EvalSymlinks(cfg.Merged)
	if err != nil {
		return nil, err
	}
	if cfg.LowerBase != "" {
		if err := os.Chdir(cfg.LowerBase); err != nil {
			return nil, fmt.Errorf("layers: %w", err)
		}
		defer func() { _ = os.Chdir("/") }()
	}
	opts := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", cfg.Lower, cfg.Upper, cfg.Work)
	if err := syscall.Mount("overlay", root, "overlay", 0, opts+",userxattr"); err != nil {
		if err2 := syscall.Mount("overlay", root, "overlay", 0, opts); err2 != nil {
			return nil, fmt.Errorf("overlay mount: %w", err)
		}
	}
	// The image is not trusted, and init sees the server's files: a link in
	// the image (/tmp -> /home/user) must never lead a mkdir or a chmod
	// out of the container's root. Every path is resolved inside it.
	tmp, err := rootDir(root, "/tmp")
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(tmp, 0o777|os.ModeSticky) // Go keeps the sticky bit apart from the permission bits
	return ociSpec(cfg, root, writeEtc(root, cfg)), nil
}

// writeEtc gives the container a hostname, hosts and DNS configuration.
// The files live in the container's directory and are bind-mounted over
// /etc, as Docker does, so they never land in the container's own layer
// (nor in an image built from it).
func writeEtc(root string, cfg initConfig) []specs.Mount {
	host := cfg.Hostname
	if host == "" {
		host = "container"
	}
	files := map[string][]byte{"hostname": []byte(host + "\n")}
	if cfg.Network == NetworkHost {
		if b, err := os.ReadFile("/etc/hosts"); err == nil {
			files["hosts"] = b
		}
	} else {
		files["hosts"] = []byte("127.0.0.1\tlocalhost " + host + "\n::1\tlocalhost ip6-localhost ip6-loopback\n")
	}
	// systemd-resolved points at a loopback stub the container cannot reach
	// from its own network; use the real upstream list when there is one.
	resolv := "/etc/resolv.conf"
	if _, err := os.Stat("/run/systemd/resolve/resolv.conf"); err == nil {
		if b, _ := os.ReadFile(resolv); strings.Contains(string(b), "127.0.0.53") && cfg.Network != NetworkHost {
			resolv = "/run/systemd/resolve/resolv.conf"
		}
	}
	if b, err := os.ReadFile(resolv); err == nil {
		files["resolv.conf"] = b
	}
	if cfg.Net != nil {
		// The network's gateway answers for its containers' names and asks
		// the server's resolvers for the rest.
		files["resolv.conf"] = []byte("nameserver " + cfg.Net.Gateway + "\noptions ndots:0\n")
		if p, err := netip.ParsePrefix(cfg.Net.Address); err == nil {
			files["hosts"] = append(files["hosts"], []byte(p.Addr().String()+"\t"+host+"\n")...)
		}
	}
	if len(cfg.Hosts) > 0 {
		names := make([]string, 0, len(cfg.Hosts))
		for n := range cfg.Hosts {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			files["hosts"] = append(files["hosts"], []byte(cfg.Hosts[n]+"\t"+n+"\n")...)
		}
	}
	if len(cfg.DNS) > 0 {
		var b strings.Builder
		for _, ns := range cfg.DNS {
			b.WriteString("nameserver " + ns + "\n")
		}
		files["resolv.conf"] = []byte(b.String())
	}
	src := filepath.Join(filepath.Dir(cfg.Merged), "etc")
	_ = os.MkdirAll(src, 0o755)
	etc, err := rootDir(root, "/etc") // the image's /etc may be a link
	if err != nil {
		return nil
	}
	var mounts []specs.Mount
	for name, body := range files {
		from := filepath.Join(src, name)
		if err := os.WriteFile(from, body, 0o644); err != nil {
			continue
		}
		target := filepath.Join(etc, name)
		if fi, err := os.Lstat(target); err != nil || !fi.Mode().IsRegular() {
			_ = os.Remove(target)
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
			if err != nil {
				continue
			}
			f.Close()
		}
		mounts = append(mounts, ociMount("bind", from, "/etc/"+name, "bind"))
	}
	return mounts
}

// rootDir resolves p inside root, with the image's links followed as the
// container will see them (never out of root), and creates the directory.
func rootDir(root, p string) (string, error) {
	dir, err := oci.SecureJoin(root, p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// initSignals receives every signal init gets, from its first moment, so a
// stop that comes while the container is being set up reaches the workload
// once it runs instead of ending init.
var initSignals chan os.Signal

func catchSignals() {
	initSignals = make(chan os.Signal, 128)
	signal.Notify(initSignals) // all of them; the kernel only delivers to a PID 1 that handles a signal
}

// forwarded says whether init passes a signal on to the workload. The rest
// are the Go runtime's own (SIGURG preempts goroutines, SIGPIPE comes from
// init's sockets, SIGPROF from profiling) or terminal stops meant for a
// background job, which init has no use for. SIGCHLD is init's.
func forwarded(sig syscall.Signal) bool {
	switch sig {
	case syscall.SIGCHLD, syscall.SIGURG, syscall.SIGPIPE, syscall.SIGPROF, syscall.SIGTTIN, syscall.SIGTTOU:
		return false
	}
	return true
}

// waitCode is a process's exit status as a shell reports it: its exit code,
// or 128 plus the signal that ended it.
func waitCode(ws syscall.WaitStatus) int {
	switch {
	case ws.Exited():
		return ws.ExitStatus()
	case ws.Signaled():
		return 128 + int(ws.Signal())
	}
	return 1
}

// drainWait is how long processes the workload left behind get after a
// signal init passed on ended it (the engine's stop timeout still applies).
const drainWait = 10 * time.Second

// drain sends sig to every process left in the container (kill(-1) from
// the namespace's init reaches all but init) and reaps them until none is
// left or deadline passes. Signals that arrive meanwhile go to all of them.
func drain(sig syscall.Signal, deadline time.Time, reap func() bool) {
	if err := syscall.Kill(-1, sig); err == syscall.ESRCH {
		return // nobody left
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for time.Now().Before(deadline) {
		select {
		case s := <-initSignals:
			if sig := s.(syscall.Signal); sig != syscall.SIGCHLD && forwarded(sig) {
				_ = syscall.Kill(-1, sig)
			}
		case <-tick.C:
		}
		if reap() {
			return
		}
	}
}

// supervise starts the workload, forwards signals, copies output to the log
// and exits with the workload's status.
func supervise(cfg initConfig, spec *specs.Spec, pod *runner, logf *logWriter, exitf *os.File, helpers []podHelper) (int, error) {
	if len(cfg.Args) == 0 {
		return 125, fmt.Errorf("no command to run (the image has no CMD; give one)")
	}
	var copying sync.WaitGroup
	main, err := pod.logged(mainContainer, spec, logf, &copying)
	close(pod.started)
	if err != nil {
		return notStarted(cfg.Args[0], err, logf, exitf)
	}
	beside := 0
	helperCode := make(chan int, len(helpers)) // helpers beside the workload, as they end
	for _, h := range helpers {
		if h.cfg.Once {
			continue
		}
		p, err := h.start(pod, logf, &copying)
		if err != nil {
			logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s: %v", h.cfg.Name, err))
			helperCode <- helperEnded(h.cfg.Name, startCode(err), logf)
			continue
		}
		beside++
		go func() { helperCode <- helperEnded(h.cfg.Name, waitCode(<-p.done), logf) }()
	}
	code, stopped := -1, 0
	var endSig syscall.Signal    // the signal that ended the workload, if one did
	var tooLong <-chan time.Time // then the workload is killed
	forwardedSigs := map[syscall.Signal]bool{}
	for code < 0 {
		select {
		case s := <-initSignals:
			if sig := s.(syscall.Signal); forwarded(sig) {
				// To the workload alone, as docker --init (tini) and
				// podman --init (catatonit) do by default: a daemon's
				// master decides what its workers get (nginx's SIGHUP,
				// PostgreSQL's smart shutdown).
				_ = syscall.Kill(main.pid, sig)
				forwardedSigs[sig] = true
			}
		case c := <-helperCode:
			if stopped == 0 {
				stopped = c
				_ = syscall.Kill(main.pid, syscall.SIGTERM)
				tooLong = time.After(helperStopWait)
			}
		case <-tooLong:
			_ = syscall.Kill(main.pid, syscall.SIGKILL)
		case ws := <-main.done:
			code = waitCode(ws)
			if ws.Signaled() {
				endSig = ws.Signal()
			}
		}
	}
	if stopped != 0 {
		code = stopped
	}
	switch {
	case beside > 0:
		// Helpers still running get the stop signal and a moment to end.
		drain(syscall.SIGTERM, time.Now().Add(drainWait), procs.reap)
	case endSig != 0 && forwardedSigs[endSig]:
		// A workload that a forwarded signal ended may leave processes behind
		// (a shell script's command, which never saw the signal). They get the
		// same signal and a moment to finish before the PID namespace ends and
		// the kernel kills whatever is left.
		drain(endSig, time.Now().Add(drainWait), procs.reap)
	}
	// Give the log copiers a moment: daemons may still hold the pipes.
	done := make(chan struct{})
	go func() { copying.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	fmt.Fprintf(exitf, "%d", code)
	exitf.Sync()
	return code, nil
}

// notStarted records that the workload could not be started.
func notStarted(prog string, err error, logf lineWriter, exitf *os.File) (int, error) {
	code := startCode(err)
	logf.write("stderr", fmt.Sprintf("capivaraflow: start %s: %v", prog, err))
	fmt.Fprintf(exitf, "%d", code)
	return code, nil
}

// startCode is the exit code of a program that did not start.
func startCode(err error) int {
	var refused *startError
	if errors.As(err, &refused) {
		return refused.code
	}
	return 126
}

// logged runs a container with its output going to w.
func (r *runner) logged(id string, spec *specs.Spec, w lineWriter, copying *sync.WaitGroup) (program, error) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		return program{}, err
	}
	defer null.Close()
	files := []*os.File{null}
	for _, stream := range []string{"stdout", "stderr"} {
		rd, wr, err := os.Pipe()
		if err != nil {
			return program{}, err
		}
		defer wr.Close()
		files = append(files, wr)
		copying.Add(1)
		go func() {
			defer copying.Done()
			defer rd.Close()
			copyLines(w, stream, rd)
		}()
	}
	return r.run(id, spec, files)
}

// lineWriter takes the lines of a stream (the log, or a helper's prefix).
type lineWriter interface{ write(stream, text string) }

func copyLines(w lineWriter, stream string, r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadSlice('\n')
		if len(line) > 0 {
			text := strings.TrimRight(string(line), "\r\n")
			w.write(stream, text)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return
		}
	}
}

// serveControl answers the engine's requests through ctl.sock. Today it
// dials ports inside the container's network and hands the connected socket
// back, which is how published ports work without root.
func serveControl(l net.Listener, cfg initConfig, pod *runner) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(10 * time.Second))
			uc := c.(*net.UnixConn)
			buf := make([]byte, 256<<10)
			oob := make([]byte, syscall.CmsgSpace(3*4))
			nb, noob, _, _, err := uc.ReadMsgUnix(buf, oob)
			if err != nil {
				return
			}
			var fds []int
			if noob > 0 {
				if msgs, err := syscall.ParseSocketControlMessage(oob[:noob]); err == nil && len(msgs) > 0 {
					fds, _ = syscall.ParseUnixRights(&msgs[0])
				}
			}
			line := string(buf[:nb])
			if rest, ok := strings.CutPrefix(line, "exec "); ok {
				_ = c.SetDeadline(time.Time{})
				serveExec(uc, cfg, pod, rest, fds)
				return
			}
			for _, fd := range fds {
				_ = syscall.Close(fd)
			}
			f := strings.Fields(line)
			if len(f) == 1 && f[0] == "tun" && tunFile != nil {
				uc := c.(*net.UnixConn)
				_, _, _ = uc.WriteMsgUnix([]byte("k"), syscall.UnixRights(int(tunFile.Fd())), nil)
				return
			}
			if len(f) != 3 || f[0] != "dial" || f[1] != "tcp" {
				fmt.Fprintf(c, "error bad request\n")
				return
			}
			port, err := strconv.Atoi(f[2])
			if err != nil || port <= 0 || port > 65535 {
				fmt.Fprintf(c, "error bad port\n")
				return
			}
			tc, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", f[2]), 5*time.Second)
			if err != nil {
				fmt.Fprintf(c, "error %s\n", err)
				return
			}
			defer tc.Close()
			tf, err := tc.(*net.TCPConn).File()
			if err != nil {
				fmt.Fprintf(c, "error %s\n", err)
				return
			}
			defer tf.Close()
			_, _, _ = uc.WriteMsgUnix([]byte("k"), syscall.UnixRights(int(tf.Fd())), nil)
		}(c)
	}
}

// loopbackUp brings "lo" up in a fresh network namespace.
func loopbackUp() error {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	var ifr struct {
		name  [16]byte
		flags uint16
		_     [22]byte
	}
	copy(ifr.name[:], "lo")
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.SIOCGIFFLAGS, uintptr(unsafe.Pointer(&ifr))); e != 0 {
		return e
	}
	ifr.flags |= syscall.IFF_UP | syscall.IFF_RUNNING
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.SIOCSIFFLAGS, uintptr(unsafe.Pointer(&ifr))); e != 0 {
		return e
	}
	return nil
}
