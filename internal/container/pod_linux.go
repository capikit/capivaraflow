package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"capivaraflow/internal/oci"
)

// Helper containers of a pod, the way Podman's pods share an infra
// container's namespaces: the pod's init is the guardian. Before it moves
// into the main container's files, it starts each helper as a copy of
// itself in a mount namespace of its own (and the pod's user, PID, network,
// UTS and IPC namespaces): the helper builds its own root from its image
// and waits. Once the engine lets the pod go, init releases the helpers
// that run once, one after the other, each to its end, then the others and
// the main container together. Every helper's output goes to the pod's log,
// each line marked with the helper's name.

// podHelperArg starts a helper: podHelperArg + "<index>|<container dir>".
const podHelperArg = "pod-helper:"

// helperConfig is what a helper needs from config.json.
type helperConfig struct {
	Name      string   `json:"name"`
	Once      bool     `json:"once,omitempty"`
	Lower     string   `json:"lower"`
	LowerBase string   `json:"lowerBase,omitempty"`
	Upper     string   `json:"upper"`
	Work      string   `json:"work"`
	Merged    string   `json:"merged"`
	Args      []string `json:"args"`
	Env       []string `json:"env"`
	WorkDir   string   `json:"workDir"`
	Mounts    []Mount  `json:"mounts,omitempty"`
	UID       int      `json:"uid"`
	GID       int      `json:"gid"`
}

// prepareHelpers gets each helper's image and directories ready (create).
func (n *Native) prepareHelpers(ctx context.Context, c *native, s Spec, host string) ([]helperConfig, error) {
	if len(s.Helpers) == 0 {
		return nil, nil
	}
	if s.Network == NetworkHost {
		return nil, errors.New("helper containers need a network of the pod's own, not the server's")
	}
	out := make([]helperConfig, 0, len(s.Helpers))
	seen := map[string]bool{}
	for _, h := range s.Helpers {
		if !nameRe.MatchString(h.Name) || seen[h.Name] {
			return nil, fmt.Errorf("helper name %q is invalid or taken", h.Name)
		}
		seen[h.Name] = true
		img, err := n.images.Get(h.Image)
		if errors.Is(err, oci.ErrNotFound) {
			n.beforePull(ctx)
			img, err = n.images.Pull(ctx, h.Image, Auth{}, nil)
		}
		if err != nil {
			return nil, fmt.Errorf("helper %s: %w", h.Name, err)
		}
		n.images.Touch(img.ID)
		dir := filepath.Join(c.dir, "helpers", h.Name)
		for d, mode := range map[string]os.FileMode{"upper": 0o755, "work": 0o700, "merged": 0o755} {
			if err := os.MkdirAll(filepath.Join(dir, d), mode); err != nil {
				return nil, err
			}
		}
		args := append(append([]string{}, img.Config.Config.Entrypoint...), img.Config.Config.Cmd...)
		if len(h.Cmd) > 0 {
			args = append(append([]string{}, img.Config.Config.Entrypoint...), h.Cmd...)
		}
		if len(args) == 0 {
			return nil, fmt.Errorf("helper %s: no command to run (the image has no CMD; give one)", h.Name)
		}
		env := map[string]string{"PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOSTNAME": host, "HOME": "/root"}
		for _, kv := range img.Config.Config.Env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
		for k, v := range h.Env {
			env[k] = v
		}
		envList := make([]string, 0, len(env))
		for k, v := range env {
			envList = append(envList, k+"="+v)
		}
		sort.Strings(envList)
		uid, gid := 0, 0
		if u := img.Config.Config.User; u != "" && u != "0" && u != "root" && u != "0:0" && n.ids.Multi() {
			if uid, gid, err = resolveUser(img.Lowers, u); err != nil {
				return nil, fmt.Errorf("helper %s: %w", h.Name, err)
			}
			if uid >= n.ids.Size() || gid >= n.ids.Size() {
				uid, gid = 0, 0
			}
		}
		mounts := append([]Mount(nil), h.Mounts...)
		for i, m := range mounts {
			if filepath.IsAbs(m.Source) {
				continue
			}
			if !nameRe.MatchString(m.Source) {
				return nil, fmt.Errorf("helper %s: volume name %q is invalid", h.Name, m.Source)
			}
			vol := filepath.Join(n.root, "volumes", m.Source)
			if err := os.MkdirAll(vol, 0o700); err != nil {
				return nil, err
			}
			mounts[i].Source = vol
		}
		lower, base := lowerDirs(img.Lowers)
		out = append(out, helperConfig{Name: h.Name, Once: h.Once, Lower: lower, LowerBase: base,
			Upper: filepath.Join(dir, "upper"), Work: filepath.Join(dir, "work"), Merged: filepath.Join(dir, "merged"),
			Args: args, Env: envList, WorkDir: img.Config.Config.WorkingDir, Mounts: mounts, UID: uid, GID: gid})
	}
	return out, nil
}

// podHelper is a helper init started.
type podHelper struct {
	cfg  helperConfig
	pid  int
	gate *os.File // closing without a byte tells it to give up
	done chan int // its exit code, from reap
}

// startHelpers starts every helper, each waiting on its gate (runInit,
// before the pod's own root replaces the server's view).
func startHelpers(dir string, cfg initConfig, logf *logWriter) ([]*podHelper, error) {
	if len(cfg.Helpers) == 0 {
		return nil, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	defer devnull.Close()
	var out []*podHelper
	for i, hc := range cfg.Helpers {
		gateR, gateW, err := os.Pipe()
		if err != nil {
			return out, err
		}
		outR, outW, err := os.Pipe()
		if err != nil {
			return out, err
		}
		errR, errW, err := os.Pipe()
		if err != nil {
			return out, err
		}
		proc, err := os.StartProcess(self, []string{self, InitArg, podHelperArg + strconv.Itoa(i) + "|" + dir}, &os.ProcAttr{
			Files: []*os.File{devnull, outW, errW, gateR},
			Sys:   &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNS, Setpgid: true},
		})
		gateR.Close()
		outW.Close()
		errW.Close()
		if err != nil {
			gateW.Close()
			return out, fmt.Errorf("helper %s: %w", hc.Name, err)
		}
		for stream, r := range map[string]*os.File{"stdout": outR, "stderr": errR} {
			go copyLines(prefixed{logf, "[" + hc.Name + "] "}, stream, r)
		}
		out = append(out, &podHelper{cfg: hc, pid: proc.Pid, gate: gateW, done: make(chan int, 1)})
	}
	return out, nil
}

// prefixed marks each line a helper writes with its name.
type prefixed struct {
	w      lineWriter
	prefix string
}

func (p prefixed) write(stream, text string) { p.w.write(stream, p.prefix+text) }

// release lets a helper start its program.
func (h *podHelper) release() {
	_, _ = h.gate.Write([]byte{1})
	h.gate.Close()
}

// runOnce releases the helpers that run once, one after the other, and
// waits for each to end; signals meanwhile go to the running one. It
// returns the exit code of the first that failed (and its name).
func runOnce(helpers []*podHelper) (int, string) {
	for _, h := range helpers {
		if !h.cfg.Once {
			continue
		}
		h.release()
		ended := make(chan int, 1)
		go func(pid int) {
			for {
				var ws syscall.WaitStatus
				_, err := syscall.Wait4(pid, &ws, 0, nil)
				if err == syscall.EINTR {
					continue
				}
				if err != nil {
					ended <- 125
					return
				}
				ended <- waitCode(ws)
				return
			}
		}(h.pid)
		code := -1
		for code < 0 {
			select {
			case code = <-ended:
			case s := <-initSignals:
				if sig := s.(syscall.Signal); sig != syscall.SIGCHLD && forwarded(sig) {
					_ = syscall.Kill(h.pid, sig)
				}
			}
		}
		h.pid = 0
		if code != 0 {
			return code, h.cfg.Name
		}
	}
	return 0, ""
}

// giveUp tells helpers still waiting that the pod will not start.
func giveUp(helpers []*podHelper) {
	for _, h := range helpers {
		h.gate.Close()
	}
}

// runPodHelper is a helper: its own root from its image, then, once init
// lets it go, its program (it replaces this process).
func runPodHelper(arg string) error {
	idx, dir, ok := strings.Cut(arg, "|")
	i, err := strconv.Atoi(idx)
	if !ok || err != nil {
		return fmt.Errorf("bad helper argument %q", arg)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return err
	}
	var pod initConfig
	if err := json.Unmarshal(raw, &pod); err != nil {
		return err
	}
	if i < 0 || i >= len(pod.Helpers) {
		return fmt.Errorf("no helper %d", i)
	}
	hc := pod.Helpers[i]
	cfg := pod
	cfg.Lower, cfg.LowerBase, cfg.Upper, cfg.Work, cfg.Merged = hc.Lower, hc.LowerBase, hc.Upper, hc.Work, hc.Merged
	cfg.Mounts, cfg.Tmpfs, cfg.ReadOnly, cfg.Args, cfg.Env, cfg.WorkDir, cfg.UID, cfg.GID = hc.Mounts, nil, false, hc.Args, hc.Env, hc.WorkDir, hc.UID, hc.GID
	if err := setupRoot(cfg); err != nil {
		return err
	}
	gate := os.NewFile(3, "gate")
	b := make([]byte, 1)
	if n, _ := gate.Read(b); n == 0 {
		os.Exit(0) // the pod is not starting
	}
	gate.Close()
	if _, err := harden(); err != nil {
		return fmt.Errorf("harden: %w", err)
	}
	for _, kv := range cfg.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "PATH" {
			os.Setenv("PATH", v)
		}
	}
	prog, err := exec.LookPath(cfg.Args[0])
	if err != nil {
		return err
	}
	wd := cfg.WorkDir
	if wd == "" {
		wd = "/"
	}
	_ = os.MkdirAll(wd, 0o755)
	if err := os.Chdir(wd); err != nil {
		return err
	}
	if cfg.UID != 0 || cfg.GID != 0 {
		if cfg.MappedIDs {
			if err := syscall.Setgroups(nil); err != nil {
				return err
			}
		}
		if err := syscall.Setgid(cfg.GID); err != nil {
			return err
		}
		if err := syscall.Setuid(cfg.UID); err != nil {
			return err
		}
	}
	return syscall.Exec(prog, cfg.Args, cfg.Env)
}

// helperEnded is what init does when a helper that runs beside the main
// container ends: the pod ends too, with the helper's code (1 when it ended
// well), after the main container had a moment to stop.
func helperEnded(name string, code int, logf lineWriter) int {
	logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s ended (exit code %d); the pod stops", name, code))
	if code == 0 {
		code = 1
	}
	return code
}

const helperStopWait = 10 * time.Second
