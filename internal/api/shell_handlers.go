package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A command in a running container joined to a WebSocket: in a terminal of its
// own (/shell) or without one (/exec).
//
// The client's first message is text: {"cmd": [...], "user": "", "rows": 24,
// "cols": 80} for a terminal (no cmd: a shell), {"cmd": [...], "user": "",
// "workDir": "", "env": {}} without one. After it, binary messages are the
// command's input, as it comes; {"type":"eof"} ends it, and in a terminal
// {"type":"resize","rows":..,"cols":..} follows the window. The server sends
// what the command writes as binary messages, which without a terminal begin
// with a byte that says where it wrote it (1: output, 2: errors), and ends with
// the text {"type":"exit","code":N} or {"type":"error","message":"..."}.

// shellIdle closes a terminal nobody types into, so a forgotten tab does not
// keep a root shell open for days.
const shellIdle = 30 * time.Minute

// defaultShell is bash where the image has it, else sh.
var defaultShell = []string{"/bin/sh", "-c", "if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}

type joinStart struct {
	Cmd     []string          `json:"cmd"`
	User    string            `json:"user"`
	WorkDir string            `json:"workDir"`
	Env     map[string]string `json:"env"`
	Rows    uint16            `json:"rows"`
	Cols    uint16            `json:"cols"`
}

func (s *Server) shellContainer(w http.ResponseWriter, r *http.Request) {
	s.joinContainer(w, r, true)
}

func (s *Server) execContainerJoined(w http.ResponseWriter, r *http.Request) {
	s.joinContainer(w, r, false)
}

func (s *Server) joinContainer(w http.ResponseWriter, r *http.Request, tty bool) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	if info.State != "running" {
		writeError(w, http.StatusConflict, "not_running", "the container is not running")
		return
	}
	s.join(w, r, info.ID, "container", info.Name, tty)
}

// join runs a command in a running container, in a terminal or not, joined to
// the caller's WebSocket; kind and name are what the audit log names.
func (s *Server) join(w http.ResponseWriter, r *http.Request, id, kind, name string, tty bool) {
	ex, ok := s.Containers.(container.Execer)
	if !ok {
		writeError(w, http.StatusConflict, "unavailable", "this container engine cannot run commands in containers")
		return
	}
	// The request is a GET, which a read-only key may make; a shell is not
	// reading.
	if key, _ := r.Context().Value(ctxAPIKey).(*store.APIKey); key != nil && key.ReadOnly {
		writeError(w, http.StatusForbidden, "read_only", "this API key is read-only")
		return
	}
	// Accept refuses a page of another site: the browser sends the cookie
	// with any WebSocket, and only the Origin says who opened it.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	say := func(v map[string]any) {
		b, _ := json.Marshal(v)
		wctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = conn.Write(wctx, websocket.MessageText, b)
	}
	var start joinStart
	sctx, sdone := context.WithTimeout(ctx, 10*time.Second)
	typ, first, err := conn.Read(sctx)
	sdone()
	if err != nil || typ != websocket.MessageText || json.Unmarshal(first, &start) != nil {
		say(map[string]any{"type": "error", "message": "the first message says what to run"})
		_ = conn.Close(websocket.StatusPolicyViolation, "")
		return
	}
	inR, inW := io.Pipe()
	resize := make(chan [2]uint16, 8)
	spec := container.ExecSpec{Cmd: start.Cmd, User: start.User, WorkDir: start.WorkDir, Env: start.Env, Stdin: inR}
	typed, action := func() {}, ".exec"
	if tty {
		if start.Rows == 0 || start.Cols == 0 {
			// A caller with no window of its own (a script): the usual size.
			start.Rows, start.Cols = 24, 80
		}
		if len(spec.Cmd) == 0 {
			spec.Cmd = defaultShell
		}
		spec.TTY, spec.Rows, spec.Cols, spec.Resize = true, start.Rows, start.Cols, resize
		spec.Stdout = wsWriter{ctx: ctx, conn: conn}
		idle := time.AfterFunc(shellIdle, func() {
			say(map[string]any{"type": "error", "message": "closed after 30 minutes with nothing typed"})
			cancel()
		})
		defer idle.Stop()
		typed, action = func() { idle.Reset(shellIdle) }, ".shell"
	} else {
		if len(spec.Cmd) == 0 {
			say(map[string]any{"type": "error", "message": "give the command to run"})
			_ = conn.Close(websocket.StatusPolicyViolation, "")
			return
		}
		spec.Stdout, spec.Stderr = wsWriter{ctx, conn, []byte{1}}, wsWriter{ctx, conn, []byte{2}}
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra." + kind + action, Target: name, TargetName: name,
		Details: map[string]any{"cmd": strings.Join(start.Cmd, " "), "user": start.User}})
	go keepAlive(ctx, conn, cancel)
	go func() {
		defer cancel()
		defer inW.Close()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			typed()
			if typ == websocket.MessageBinary {
				if _, err := inW.Write(data); err != nil {
					return
				}
				continue
			}
			var m struct {
				Type string `json:"type"`
				Rows uint16 `json:"rows"`
				Cols uint16 `json:"cols"`
			}
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			switch m.Type {
			case "eof":
				inW.Close()
			case "resize":
				select {
				case resize <- [2]uint16{m.Rows, m.Cols}:
				default:
				}
			}
		}
	}()
	code, err := ex.Exec(ctx, id, spec)
	inR.Close()
	switch {
	case err != nil && ctx.Err() != nil:
		// The person closed the terminal, or it sat idle.
	case err != nil:
		say(map[string]any{"type": "error", "message": err.Error()})
	default:
		say(map[string]any{"type": "exit", "code": code})
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// wsWriter sends what is written as binary messages, each after mark.
type wsWriter struct {
	ctx  context.Context
	conn *websocket.Conn
	mark []byte
}

func (w wsWriter) Write(p []byte) (int, error) {
	if err := w.conn.Write(w.ctx, websocket.MessageBinary, append(w.mark[:len(w.mark):len(w.mark)], p...)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// pingEvery is well under the time after which proxies close a connection
// that says nothing.
var pingEvery = 30 * time.Second

// keepAlive says something now and then, so that a proxy on the way does not
// close a connection nothing goes through for a while (a long query, a prompt
// nobody types into), and calls gone when the other side left without a word.
// One that is only slow to answer, as when a pager holds the output, is there.
func keepAlive(ctx context.Context, conn *websocket.Conn, gone func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pingEvery):
		}
		pctx, done := context.WithTimeout(ctx, pingEvery)
		err := conn.Ping(pctx)
		done()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			gone()
			return
		}
	}
}
