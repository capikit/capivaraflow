package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A terminal in a running container, over a WebSocket.
//
// The client's first message is text: {"cmd": [...], "user": "", "rows": 24,
// "cols": 80} (no cmd: a shell). After it, binary messages are what is typed,
// and text messages {"type":"resize","rows":..,"cols":..} follow the window.
// The server sends what the terminal shows as binary messages and ends with
// the text {"type":"exit","code":N} or {"type":"error","message":"..."}.

// shellIdle closes a terminal nobody types into, so a forgotten tab does not
// keep a root shell open for days.
const shellIdle = 30 * time.Minute

// defaultShell is bash where the image has it, else sh.
var defaultShell = []string{"/bin/sh", "-c", "if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}

type shellStart struct {
	Cmd  []string `json:"cmd"`
	User string   `json:"user"`
	Rows uint16   `json:"rows"`
	Cols uint16   `json:"cols"`
}

func (s *Server) shellContainer(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	if info.State != "running" {
		writeError(w, http.StatusConflict, "not_running", "the container is not running")
		return
	}
	s.shellInto(w, r, info.ID, "container", info.Name)
}

// shellInto opens a terminal in a running container; kind and name are
// what the audit log names.
func (s *Server) shellInto(w http.ResponseWriter, r *http.Request, id, kind, name string) {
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
	var start shellStart
	sctx, sdone := context.WithTimeout(ctx, 10*time.Second)
	typ, first, err := conn.Read(sctx)
	sdone()
	if err != nil || typ != websocket.MessageText || json.Unmarshal(first, &start) != nil {
		say(map[string]any{"type": "error", "message": "the first message says what to run"})
		_ = conn.Close(websocket.StatusPolicyViolation, "")
		return
	}
	if start.Rows == 0 || start.Cols == 0 {
		// A caller with no window of its own (a script): the usual size.
		start.Rows, start.Cols = 24, 80
	}
	cmd := start.Cmd
	if len(cmd) == 0 {
		cmd = defaultShell
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra." + kind + ".shell", Target: name, TargetName: name,
		Details: map[string]any{"cmd": strings.Join(start.Cmd, " "), "user": start.User}})

	inR, inW := io.Pipe()
	resize := make(chan [2]uint16, 8)
	idle := time.AfterFunc(shellIdle, func() {
		say(map[string]any{"type": "error", "message": "closed after 30 minutes with nothing typed"})
		cancel()
	})
	defer idle.Stop()
	go func() {
		defer cancel()
		defer inW.Close()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			idle.Reset(shellIdle)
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
			if json.Unmarshal(data, &m) == nil && m.Type == "resize" {
				select {
				case resize <- [2]uint16{m.Rows, m.Cols}:
				default:
				}
			}
		}
	}()
	code, err := ex.Exec(ctx, id, container.ExecSpec{Cmd: cmd, User: start.User, TTY: true, Rows: start.Rows, Cols: start.Cols,
		Stdin: inR, Stdout: wsWriter{ctx, conn}, Resize: resize})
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

// wsWriter sends what the terminal shows as binary messages.
type wsWriter struct {
	ctx  context.Context
	conn *websocket.Conn
}

func (w wsWriter) Write(p []byte) (int, error) {
	if err := w.conn.Write(w.ctx, websocket.MessageBinary, p); err != nil {
		return 0, err
	}
	return len(p), nil
}
