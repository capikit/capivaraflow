package container

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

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
}

// logRecord is one line of log.jsonl.
type logRecord struct {
	T time.Time `json:"t"`
	S string    `json:"s"`
	M string    `json:"m"`
}

// InitMain runs inside the new namespaces. It never returns. Besides a
// container directory, dir may name a helper mode (helperProbe...), which
// waits for the engine to map users, does one thing and exits.
func InitMain(dir string) {
	if strings.HasPrefix(dir, podHelperArg) {
		// Started by a pod's init, already in its namespaces as their root.
		err := runPodHelper(strings.TrimPrefix(dir, podHelperArg))
		fmt.Fprintln(os.Stderr, "capivaraflow helper:", err)
		os.Exit(127)
	}
	if !filepath.IsAbs(dir) {
		if !remapped() {
			waitGate()
			if err := regainCaps(); err != nil {
				fmt.Fprintln(os.Stderr, "regain capabilities:", err)
				os.Exit(1)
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
			err = packTree(strings.TrimPrefix(dir, helperPack), os.Stdout)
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
			os.Exit(1)
		}
		os.Exit(0)
	}
	code, err := runInit(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "capivaraflow container init:", err)
		if code == 0 {
			code = 125
		}
	}
	os.Exit(code)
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
	// Everything that lives on the host side is opened before pivot_root.
	// The log is rotated through dirf, which stays valid after it.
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
	// The network first: /dev/net/tun is the host's, gone after pivot_root.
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
	// Helpers start before the pod's own root hides their files.
	helpers, err := startHelpers(dir, cfg, logf)
	if err != nil {
		giveUp(helpers)
		return 125, err
	}
	if err := setupRoot(cfg); err != nil {
		giveUp(helpers)
		return 125, err
	}
	if cfg.Hostname != "" {
		_ = syscall.Sethostname([]byte(cfg.Hostname))
	}
	// The engine takes eth0 through ctl.sock before letting the workload go.
	go serveControl(ctl, cfg)
	// Wait for the engine (network, cgroup placement) before starting the workload.
	if gate := os.NewFile(3, "gate"); gate != nil {
		b := make([]byte, 1)
		_, _ = gate.Read(b)
		gate.Close()
	}
	scErr, err := harden()
	if err != nil {
		giveUp(helpers)
		return 125, fmt.Errorf("harden: %w", err)
	}
	if scErr != nil {
		logf.write("stderr", "capivaraflow: running without a system call filter: "+scErr.Error())
	}
	if code, name := runOnce(helpers); code != 0 {
		giveUp(helpers)
		logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s ended with exit code %d; the main container does not start", name, code))
		fmt.Fprintf(exitf, "%d", code)
		return code, nil
	}
	return supervise(cfg, logf, exitf, helpers)
}

// probeMounts does what setupRoot needs first: make the mount tree private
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

// setupRoot builds the container's filesystem and switches into it.
func setupRoot(cfg initConfig) error {
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make / private: %w", err)
	}
	m := cfg.Merged
	if cfg.LowerBase != "" {
		if err := os.Chdir(cfg.LowerBase); err != nil {
			return fmt.Errorf("layers: %w", err)
		}
	}
	opts := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", cfg.Lower, cfg.Upper, cfg.Work)
	if err := syscall.Mount("overlay", m, "overlay", 0, opts+",userxattr"); err != nil {
		if err2 := syscall.Mount("overlay", m, "overlay", 0, opts); err2 != nil {
			return fmt.Errorf("overlay mount: %w", err)
		}
	}
	// The image is not trusted, and init still sees the server's files here:
	// a link in the image (/tmp -> /home/someone) must never lead a mkdir,
	// a chmod or a mount out of the container's root. Every path is resolved
	// inside it (rootDir), and mounts go through a checked descriptor.
	dirs := map[string]string{}
	for _, d := range []string{"proc", "dev", "sys", "tmp", "etc", "run"} {
		p, err := rootDir(m, "/"+d)
		if err != nil {
			return err
		}
		dirs[d] = p
	}
	_ = os.Chmod(dirs["tmp"], 0o777|os.ModeSticky) // Go keeps the sticky bit apart from the permission bits
	if err := syscall.Mount("proc", dirs["proc"], "proc", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}
	if cfg.Network != NetworkHost {
		if err := syscall.Mount("sysfs", dirs["sys"], "sysfs", syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, ""); err != nil {
			_ = bindAtReadonly("/sys", dirs["sys"])
		}
	} else {
		// A new sysfs needs a network namespace of our own: the host's,
		// read-only, is shown instead.
		_ = bindAtReadonly("/sys", dirs["sys"])
	}
	if err := setupDev(dirs["dev"]); err != nil {
		return err
	}
	for _, mt := range cfg.Mounts {
		fi, err := os.Stat(mt.Source)
		if err != nil {
			return fmt.Errorf("mount %s: %w", mt.Source, err)
		}
		var target string
		if fi.IsDir() {
			target, err = rootDir(m, mt.Target)
		} else {
			target, err = rootFile(m, mt.Target)
		}
		if err != nil {
			return fmt.Errorf("mount %s: %w", mt.Source, err)
		}
		err = mountInRoot(m, target, func(at string) error {
			if err := syscall.Mount(mt.Source, at, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
				return err
			}
			if mt.ReadOnly {
				return remountReadonly(at)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("mount %s: %w", mt.Source, err)
		}
	}
	for _, t := range cfg.Tmpfs {
		target, err := rootDir(m, t.Target)
		if err != nil {
			return fmt.Errorf("tmpfs %s: %w", t.Target, err)
		}
		size := t.SizeMB
		if size <= 0 {
			size = TmpfsDefaultMB
		}
		err = mountInRoot(m, target, func(at string) error {
			return syscall.Mount("tmpfs", at, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, fmt.Sprintf("mode=1777,size=%dm", size))
		})
		if err != nil {
			return fmt.Errorf("tmpfs %s: %w", t.Target, err)
		}
	}
	writeEtc(m, cfg)
	if cfg.ReadOnly {
		// The container's own files: what is mounted on them (volumes,
		// tmpfs, /proc, /dev, /etc's files) keeps its own flags.
		if err := remountReadonly(m); err != nil {
			return fmt.Errorf("read-only root: %w", err)
		}
	}
	if err := os.Chdir(m); err != nil {
		return err
	}
	// pivot_root(".", ".") stacks the old root under the new one; detaching
	// it leaves only the container's filesystem.
	if err := syscall.PivotRoot(".", "."); err != nil {
		return fmt.Errorf("pivot_root: %w", err)
	}
	if err := syscall.Unmount(".", syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("detach old root: %w", err)
	}
	return os.Chdir("/")
}

func setupDev(dev string) error {
	if err := syscall.Mount("tmpfs", dev, "tmpfs", syscall.MS_NOSUID|syscall.MS_STRICTATIME, "mode=755,size=65536k"); err != nil {
		return fmt.Errorf("mount /dev: %w", err)
	}
	for _, n := range []string{"null", "zero", "full", "random", "urandom", "tty"} {
		p := filepath.Join(dev, n)
		f, err := os.OpenFile(p, os.O_CREATE, 0o666)
		if err != nil {
			return err
		}
		f.Close()
		if err := syscall.Mount("/dev/"+n, p, "", syscall.MS_BIND, ""); err != nil {
			_ = os.Remove(p)
		}
	}
	_ = os.MkdirAll(filepath.Join(dev, "pts"), 0o755)
	if err := syscall.Mount("devpts", filepath.Join(dev, "pts"), "devpts", syscall.MS_NOSUID|syscall.MS_NOEXEC, "newinstance,ptmxmode=0666,mode=0620"); err == nil {
		_ = os.Symlink("pts/ptmx", filepath.Join(dev, "ptmx"))
	}
	_ = os.MkdirAll(filepath.Join(dev, "shm"), 0o1777)
	_ = syscall.Mount("shm", filepath.Join(dev, "shm"), "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, "mode=1777,size=65536k")
	_ = os.MkdirAll(filepath.Join(dev, "mqueue"), 0o755)
	for name, target := range map[string]string{"fd": "/proc/self/fd", "stdin": "/proc/self/fd/0", "stdout": "/proc/self/fd/1", "stderr": "/proc/self/fd/2"} {
		_ = os.Symlink(target, filepath.Join(dev, name))
	}
	return nil
}

// writeEtc gives the container a hostname, hosts and DNS configuration.
// The files live in the container's directory and are bind-mounted over
// /etc, as Docker does, so they never land in the container's own layer
// (nor in an image built from it).
func writeEtc(root string, cfg initConfig) {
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
		return
	}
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
		_ = mountInRoot(root, target, func(at string) error { return syscall.Mount(from, at, "", syscall.MS_BIND, "") })
	}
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

// rootFile is rootDir for a file: its folder is created, and an empty file
// when there is none.
func rootFile(root, p string) (string, error) {
	file, err := oci.SecureJoin(root, p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(file, os.O_CREATE|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return "", err
	}
	return file, f.Close()
}

// mountInRoot opens target without following a link, checks that what was
// opened is inside root, and calls mount with a path that names exactly
// that file. A volume shared with a running container can change between the
// resolution and the mount; the descriptor cannot be swapped.
func mountInRoot(root, target string, mount func(at string) error) error {
	fd, err := syscall.Open(target, unixOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	at := fmt.Sprintf("/proc/self/fd/%d", fd)
	real, err := os.Readlink(at)
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r // the data directory itself may sit behind a link
	}
	if real != root && !strings.HasPrefix(real, strings.TrimSuffix(root, "/")+"/") {
		return fmt.Errorf("%s leads outside the container", target)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err == nil && st.Mode&syscall.S_IFMT == syscall.S_IFLNK {
		return fmt.Errorf("%s is a link", target)
	}
	return mount(at)
}

// unixOPath is O_PATH: a descriptor that names a file without opening it.
const unixOPath = 0x200000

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

// supervise starts the workload as PID 2, forwards signals, reaps orphans,
// copies output to the log and exits with the workload's status.
func supervise(cfg initConfig, logf *logWriter, exitf *os.File, helpers []*podHelper) (int, error) {
	if len(cfg.Args) == 0 {
		return 125, fmt.Errorf("no command to run (the image has no CMD; give one)")
	}
	for _, kv := range cfg.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "PATH" {
			os.Setenv("PATH", v)
		}
	}
	prog := cfg.Args[0]
	if !strings.Contains(prog, "/") {
		p, err := exec.LookPath(prog)
		if err != nil {
			logf.write("stderr", fmt.Sprintf("capivaraflow: %s: command not found", prog))
			fmt.Fprintf(exitf, "127")
			return 127, nil
		}
		prog = p
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return 125, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		return 125, err
	}
	devnull, _ := os.Open("/dev/null")
	wd := cfg.WorkDir
	if wd == "" {
		wd = "/"
	}
	_ = os.MkdirAll(wd, 0o755)
	attr := &syscall.SysProcAttr{Setpgid: true}
	if cfg.UID != 0 || cfg.GID != 0 {
		// With a range of users the workload drops root's groups; with a
		// single user setgroups is denied and groups stay as they are.
		attr.Credential = &syscall.Credential{Uid: uint32(cfg.UID), Gid: uint32(cfg.GID), Groups: []uint32{}, NoSetGroups: !cfg.MappedIDs}
	}
	proc, err := os.StartProcess(prog, cfg.Args, &os.ProcAttr{Dir: wd, Env: cfg.Env, Files: []*os.File{devnull, outW, errW}, Sys: attr})
	outW.Close()
	errW.Close()
	if err != nil {
		logf.write("stderr", "capivaraflow: start "+cfg.Args[0]+": "+err.Error())
		fmt.Fprintf(exitf, "126")
		return 126, nil
	}
	beside := map[int]string{} // helpers running beside the workload, by pid
	for _, h := range helpers {
		if !h.cfg.Once {
			h.release()
			beside[h.pid] = h.cfg.Name
		}
	}
	helperCode := -1     // set when a helper beside the workload ended
	var stopBy time.Time // then the workload is killed after this
	var wg sync.WaitGroup
	for stream, r := range map[string]*os.File{"stdout": outR, "stderr": errR} {
		wg.Add(1)
		go func(stream string, r *os.File) {
			defer wg.Done()
			copyLines(logf, stream, r)
		}(stream, r)
	}

	code := -1
	var endSig syscall.Signal // the signal that ended the workload, if one did
	// reap collects every ended child and says whether none is left.
	reap := func() bool {
		procMu.Lock()
		defer procMu.Unlock()
		for {
			var ws syscall.WaitStatus
			pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
			if pid <= 0 || err != nil {
				return err == syscall.ECHILD
			}
			if ch := execWaiters[pid]; ch != nil {
				delete(execWaiters, pid)
				ch <- ws
				continue
			}
			if name, ok := beside[pid]; ok {
				delete(beside, pid)
				if helperCode < 0 && code < 0 {
					helperCode = helperEnded(name, waitCode(ws), logf)
					_ = syscall.Kill(proc.Pid, syscall.SIGTERM)
					stopBy = time.Now().Add(helperStopWait)
				}
				continue
			}
			if pid == proc.Pid {
				code = waitCode(ws)
				if ws.Signaled() {
					endSig = ws.Signal()
				}
			}
		}
	}
	// Reaping also runs every second, like tini: a SIGCHLD the runtime
	// could not hand over (its channel full) never leaves a zombie behind or
	// the container running after its workload ended.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	forwardedSigs := map[syscall.Signal]bool{}
	for code < 0 {
		select {
		case s := <-initSignals:
			sig := s.(syscall.Signal)
			if sig != syscall.SIGCHLD {
				if forwarded(sig) {
					// To the workload alone, as docker --init (tini) and
					// podman --init (catatonit) do by default: a daemon's
					// master decides what its workers get (nginx's SIGHUP,
					// PostgreSQL's smart shutdown).
					_ = syscall.Kill(proc.Pid, sig)
					forwardedSigs[sig] = true
				}
				continue
			}
		case <-tick.C:
			if !stopBy.IsZero() && time.Now().After(stopBy) {
				_ = syscall.Kill(proc.Pid, syscall.SIGKILL)
			}
		}
		reap()
	}
	if helperCode >= 0 {
		code = helperCode
	}
	// Helpers still running get the stop signal and a moment to end.
	if len(beside) > 0 {
		drain(syscall.SIGTERM, time.Now().Add(drainWait), reap)
	}
	// A workload that a forwarded signal ended may leave processes behind
	// (a shell script's command, which never saw the signal). They get the
	// same signal and a moment to finish before the PID namespace ends and
	// the kernel kills whatever is left.
	if endSig != 0 && forwardedSigs[endSig] {
		drain(endSig, time.Now().Add(drainWait), reap)
	}
	// Give the log copiers a moment: daemons may still hold the pipes.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	fmt.Fprintf(exitf, "%d", code)
	exitf.Sync()
	return code, nil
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
func serveControl(l net.Listener, cfg initConfig) {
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
				serveExec(uc, cfg, rest, fds)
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
