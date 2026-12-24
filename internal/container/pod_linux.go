package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	specs "github.com/opencontainers/runtime-spec/specs-go"

	"capivaraflow/internal/oci"
)

// Helper containers of a pod share its user, PID, network, UTS and IPC
// namespaces, the way Podman's pods share an infra container's: the pod's
// init is the guardian. It mounts each helper's files and has runc start it:
// first the helpers that run once, one after the other, each to its end,
// then the others and the main container together. Every helper's output goes
// to the pod's log, each line marked with the helper's name.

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
			vol, err := n.volumeDir(m.Source)
			if err != nil {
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

// podHelper is a helper ready to start: its files are mounted.
type podHelper struct {
	cfg  helperConfig
	spec *specs.Spec
}

// prepareHelperRoots mounts every helper's files.
func prepareHelperRoots(pod initConfig) ([]podHelper, error) {
	var out []podHelper
	for _, hc := range pod.Helpers {
		cfg := pod
		cfg.Lower, cfg.LowerBase, cfg.Upper, cfg.Work, cfg.Merged = hc.Lower, hc.LowerBase, hc.Upper, hc.Work, hc.Merged
		cfg.Mounts, cfg.Tmpfs, cfg.ReadOnly, cfg.Args, cfg.Env, cfg.WorkDir, cfg.UID, cfg.GID = hc.Mounts, nil, false, hc.Args, hc.Env, hc.WorkDir, hc.UID, hc.GID
		spec, err := prepareRoot(cfg)
		if err != nil {
			return nil, fmt.Errorf("helper %s: %w", hc.Name, err)
		}
		out = append(out, podHelper{cfg: hc, spec: spec})
	}
	return out, nil
}

// start runs a helper, its output marked with its name.
func (h podHelper) start(pod *runner, logf lineWriter, copying *sync.WaitGroup) (program, error) {
	return pod.logged(helperPrefix+h.cfg.Name, h.spec, prefixed{logf, "[" + h.cfg.Name + "] "}, copying)
}

// prefixed marks each line a helper writes with its name.
type prefixed struct {
	w      lineWriter
	prefix string
}

func (p prefixed) write(stream, text string) { p.w.write(stream, p.prefix+text) }

// runOnce runs the helpers that run once, one after the other, each to its
// end; signals meanwhile go to the running one. It returns the exit code of
// the first that failed (and its name).
func runOnce(pod *runner, helpers []podHelper, logf lineWriter) (int, string) {
	for _, h := range helpers {
		if !h.cfg.Once {
			continue
		}
		var copying sync.WaitGroup
		p, err := h.start(pod, logf, &copying)
		if err != nil {
			logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s: %v", h.cfg.Name, err))
			return startCode(err), h.cfg.Name
		}
		if code := p.wait(); code != 0 {
			return code, h.cfg.Name
		}
	}
	return 0, ""
}

// wait passes init's signals to the program until it ends.
func (p program) wait() int {
	for {
		select {
		case ws := <-p.done:
			return waitCode(ws)
		case s := <-initSignals:
			if sig := s.(syscall.Signal); forwarded(sig) {
				_ = syscall.Kill(p.pid, sig)
			}
		}
	}
}

// helperEnded is what init does when a helper that runs beside the main
// container ends: the pod ends too, with the helper's code (1 when it ended
// well), after the main container had a moment to stop.
func helperEnded(name string, code int, logf lineWriter) int {
	logf.write("stderr", fmt.Sprintf("capivaraflow: helper %s ended (exit code %d); the container stops with it", name, code))
	if code == 0 {
		code = 1
	}
	return code
}

const helperStopWait = 10 * time.Second
