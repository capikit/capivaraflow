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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	specs "github.com/opencontainers/runtime-spec/specs-go"
)

// Exec runs a command in a running container. The container's init has runc
// start it, with the pipes the engine passes over ctl.sock (or a terminal
// runc makes, which init hands back), and reports how it ended.

// execRequest is what the engine asks init to run.
type execRequest struct {
	Cmd     []string `json:"cmd"`
	Env     []string `json:"env,omitempty"` // added to the container's
	WorkDir string   `json:"workDir,omitempty"`
	UID     int      `json:"uid"`
	GID     int      `json:"gid"`
	// TTY: the command gets a terminal of its own, Rows by Cols.
	TTY  bool   `json:"tty,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
}

// badRequest is what init says of a request it does not understand.
const badRequest = "bad request"

// startWait is how long a command waits for a container that is starting
// (its helpers that run once may take their time).
const startWait = 10 * time.Second

// serveExec runs in init: fds are the command's stdin, stdout and stderr
// (none with a terminal).
func serveExec(c *net.UnixConn, cfg initConfig, pod *runner, raw string, fds []int) {
	files := make([]*os.File, 0, 3)
	for i, fd := range fds {
		files = append(files, os.NewFile(uintptr(fd), []string{"stdin", "stdout", "stderr"}[min(i, 2)]))
	}
	closeFiles := func() {
		for _, f := range files {
			f.Close()
		}
	}
	reply := func(format string, a ...any) { fmt.Fprintf(c, format+"\n", a...) }
	var req execRequest
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &req); err != nil || len(req.Cmd) == 0 || (!req.TTY && len(files) != 3) {
		closeFiles()
		reply("error %s", badRequest)
		return
	}
	env := mergeEnv(cfg.Env, req.Env)
	if req.TTY && !hasEnv(env, "TERM") {
		env = append(env, "TERM=xterm-256color")
	}
	wd := req.WorkDir
	if wd == "" {
		wd = cfg.WorkDir
	}
	p := ociProcess(cfg, req.Cmd, env, wd, req.UID, req.GID)
	if p.Terminal = req.TTY; p.Terminal && req.Rows > 0 && req.Cols > 0 {
		p.ConsoleSize = &specs.Box{Height: uint(req.Rows), Width: uint(req.Cols)}
	}
	// A command may be asked for while the container is still starting.
	select {
	case <-pod.started:
	case <-time.After(startWait):
		closeFiles()
		reply("error the container has not started yet")
		return
	}
	prog, tty, err := pod.exec(mainContainer, p, files)
	var refused *startError
	if errors.As(err, &refused) && len(files) == 3 {
		fmt.Fprintln(files[2], refused.msg)
		closeFiles()
		reply("exit %d", refused.code)
		return
	}
	closeFiles()
	if err != nil {
		reply("error %s", strings.ReplaceAll(err.Error(), "\n", " "))
		return
	}
	if tty != nil {
		_, _, err := c.WriteMsgUnix([]byte("t"), syscall.UnixRights(int(tty.Fd())), nil)
		tty.Close()
		if err != nil {
			_ = syscall.Kill(-prog.pid, syscall.SIGKILL)
			return
		}
	}
	// The engine closing the connection stops the command.
	gone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, c)
		close(gone)
	}()
	select {
	case ws := <-prog.done:
		reply("exit %d", waitCode(ws))
	case <-gone:
		_ = syscall.Kill(-prog.pid, syscall.SIGKILL)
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
	req := execRequest{Cmd: e.Cmd, WorkDir: e.WorkDir, TTY: e.TTY, Rows: e.Rows, Cols: e.Cols}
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
	// What the command wrote is passed on to its last byte, however slowly it
	// is taken. A program it left in the background may hold its output open:
	// once the command has ended, that one is not waited for long.
	var wg sync.WaitGroup
	var ended atomic.Bool
	copyOut := func(w io.Writer, r *os.File) {
		defer wg.Done()
		defer r.Close()
		if w == nil {
			w = io.Discard
		}
		_, _ = io.Copy(w, readerFunc(func(p []byte) (int, error) {
			if ended.Load() {
				_ = r.SetReadDeadline(time.Now().Add(outputWait))
			}
			return r.Read(p)
		}))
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
	ended.Store(true)
	_, _ = outR.SetReadDeadline(time.Now().Add(outputWait)), errR.SetReadDeadline(time.Now().Add(outputWait))
	wg.Wait()
	return execAnswer(ctx, c, line, rerr)
}

// outputWait is how long a command that ended may leave its output silent and
// still open before it is let go.
var outputWait = 2 * time.Second

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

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
		if cfg, err := readInitConfig(c.dir); err == nil {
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
