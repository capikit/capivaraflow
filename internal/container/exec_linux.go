package container

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Exec runs a command in a running container. The container's init, which
// is already inside its namespaces and root filesystem, starts it with the
// pipes the engine passes over ctl.sock and reports how it ended, so no
// privilege and no setns are needed.

// execRequest is what the engine asks init to run.
type execRequest struct {
	Cmd     []string `json:"cmd"`
	Env     []string `json:"env,omitempty"` // added to the container's
	WorkDir string   `json:"workDir,omitempty"`
	UID     int      `json:"uid"`
	GID     int      `json:"gid"`
	// TTY: the three files are one terminal, which becomes the command's own.
	TTY bool `json:"tty,omitempty"`
}

var (
	procMu      sync.Mutex
	execWaiters = map[int]chan syscall.WaitStatus{}
)

// serveExec runs in init: fds are the command's stdin, stdout and stderr.
func serveExec(c *net.UnixConn, cfg initConfig, raw string, fds []int) {
	files := make([]*os.File, 0, 3)
	for i, fd := range fds {
		files = append(files, os.NewFile(uintptr(fd), []string{"stdin", "stdout", "stderr"}[min(i, 2)]))
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	reply := func(format string, a ...any) { fmt.Fprintf(c, format+"\n", a...) }
	var req execRequest
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &req); err != nil || len(req.Cmd) == 0 || len(files) != 3 {
		reply("error bad request")
		return
	}
	env := mergeEnv(cfg.Env, req.Env)
	prog := req.Cmd[0]
	if !strings.Contains(prog, "/") {
		p, err := lookPath(prog, env)
		if err != nil {
			reply("exit 127")
			fmt.Fprintf(files[2], "%s: command not found\n", prog)
			return
		}
		prog = p
	}
	wd := req.WorkDir
	if wd == "" {
		wd = cfg.WorkDir
	}
	if wd == "" {
		wd = "/"
	}
	attr := &syscall.SysProcAttr{Setpgid: true}
	if req.TTY {
		// A session of its own with the terminal as its controlling one, so
		// the shell has job control and Ctrl-C reaches what runs in it.
		attr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
		if !hasEnv(env, "TERM") {
			env = append(env, "TERM=xterm-256color")
		}
	}
	if req.UID != 0 || req.GID != 0 {
		attr.Credential = &syscall.Credential{Uid: uint32(req.UID), Gid: uint32(req.GID), Groups: []uint32{}, NoSetGroups: !cfg.MappedIDs}
	}
	ch := make(chan syscall.WaitStatus, 1)
	procMu.Lock()
	proc, err := os.StartProcess(prog, req.Cmd, &os.ProcAttr{Dir: wd, Env: env, Files: files, Sys: attr})
	if err == nil {
		execWaiters[proc.Pid] = ch
	}
	procMu.Unlock()
	for _, f := range files {
		f.Close()
	}
	files = nil
	if err != nil {
		reply("error %s", strings.ReplaceAll(err.Error(), "\n", " "))
		return
	}
	// The engine closing the connection stops the command.
	gone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, c)
		close(gone)
	}()
	select {
	case ws := <-ch:
		code := ws.ExitStatus()
		if ws.Signaled() {
			code = 128 + int(ws.Signal())
		}
		reply("exit %d", code)
	case <-gone:
		_ = syscall.Kill(-proc.Pid, syscall.SIGKILL)
	}
}

func hasEnv(env []string, key string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			return true
		}
	}
	return false
}

func mergeEnv(base, extra []string) []string {
	idx := map[string]int{}
	out := append([]string(nil), base...)
	for i, kv := range out {
		k, _, _ := strings.Cut(kv, "=")
		idx[k] = i
	}
	for _, kv := range extra {
		k, _, _ := strings.Cut(kv, "=")
		if i, ok := idx[k]; ok {
			out[i] = kv
		} else {
			idx[k] = len(out)
			out = append(out, kv)
		}
	}
	return out
}

func lookPath(prog string, env []string) (string, error) {
	path := "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, prog)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", errors.New("not found")
}

// Exec runs a command in a running container and waits for it.
func (n *Native) Exec(ctx context.Context, id string, e ExecSpec) (int, error) {
	c, err := n.find(id)
	if err != nil {
		return -1, err
	}
	if !n.snapshot(c).Running() {
		return -1, fmt.Errorf("container %s is not running", c.Name)
	}
	if len(e.Cmd) == 0 {
		return -1, errors.New("give a command to run")
	}
	req := execRequest{Cmd: e.Cmd, WorkDir: e.WorkDir, TTY: e.TTY}
	for k, v := range e.Env {
		req.Env = append(req.Env, k+"="+v)
	}
	if req.UID, req.GID, err = n.execUser(c, e.User); err != nil {
		return -1, err
	}
	raw, _ := json.Marshal(req)
	if e.TTY {
		return n.execTTY(ctx, c, raw, e)
	}

	inR, inW, err := os.Pipe()
	if err != nil {
		return -1, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return -1, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return -1, err
	}
	conn, err := dialCtl(c.dir)
	if err != nil {
		inW.Close()
		outR.Close()
		errR.Close()
		inR.Close()
		outW.Close()
		errW.Close()
		return -1, fmt.Errorf("container %s does not answer: %w", c.Name, err)
	}
	defer conn.Close()
	uc := conn.(*net.UnixConn)
	_, _, err = uc.WriteMsgUnix(append([]byte("exec "), raw...), syscall.UnixRights(int(inR.Fd()), int(outW.Fd()), int(errW.Fd())), nil)
	inR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		errR.Close()
		return -1, err
	}
	var wg sync.WaitGroup
	copyOut := func(w io.Writer, r *os.File) {
		defer wg.Done()
		defer r.Close()
		if w == nil {
			w = io.Discard
		}
		_, _ = io.Copy(w, r)
	}
	wg.Add(2)
	go copyOut(e.Stdout, outR)
	go copyOut(e.Stderr, errR)
	go func() {
		if e.Stdin != nil {
			_, _ = io.Copy(inW, e.Stdin)
		}
		inW.Close()
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	line, rerr := bufio.NewReader(uc).ReadString('\n')
	// Output a background process still holds open is not waited for long.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		outR.Close()
		errR.Close()
	}
	return execAnswer(ctx, c, line, rerr)
}

// execAnswer reads how init says the command ended.
func execAnswer(ctx context.Context, c *native, line string, rerr error) (int, error) {
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if rerr != nil {
		return -1, fmt.Errorf("container %s stopped during the command", c.Name)
	}
	line = strings.TrimSpace(line)
	if msg, ok := strings.CutPrefix(line, "error "); ok {
		return -1, errors.New(msg)
	}
	code, err := strconv.Atoi(strings.TrimPrefix(line, "exit "))
	if err != nil {
		return -1, fmt.Errorf("bad answer from container: %q", line)
	}
	return code, nil
}

// execUser resolves the user an exec runs as: the container's own by
// default.
func (n *Native) execUser(c *native, user string) (int, int, error) {
	if user == "" {
		var cfg initConfig
		raw, err := os.ReadFile(filepath.Join(c.dir, "config.json"))
		if err == nil && json.Unmarshal(raw, &cfg) == nil {
			return cfg.UID, cfg.GID, nil
		}
		return 0, 0, nil
	}
	if user == "root" || user == "0" || user == "0:0" || !n.ids.Multi() {
		return 0, 0, nil
	}
	img, err := n.images.Get(c.Image)
	if err != nil {
		return 0, 0, fmt.Errorf("user %q: %w", user, err)
	}
	uid, gid, err := resolveUser(img.Lowers, user)
	if err != nil {
		return 0, 0, err
	}
	if uid >= n.ids.Size() || gid >= n.ids.Size() {
		return 0, 0, fmt.Errorf("user %q is outside the users containers have", user)
	}
	return uid, gid, nil
}

// dialCtl connects to a container's init, waiting a little for a container
// that just started.
func dialCtl(dir string) (net.Conn, error) {
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	sock := fmt.Sprintf("/proc/self/fd/%d/ctl.sock", d.Fd())
	var last error
	for range 100 {
		c, err := net.Dial("unix", sock)
		if err == nil {
			return c, nil
		}
		last = err
		time.Sleep(20 * time.Millisecond)
	}
	return nil, last
}
