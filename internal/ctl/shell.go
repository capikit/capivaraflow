package ctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/coder/websocket"
	"golang.org/x/term"
)

// terminal opens a terminal in a running container and joins it to this
// one: keys go as they are typed (Ctrl-C included, it reaches what runs
// there), the window's size follows, and the remote command's exit code
// comes back. No cmd: a shell.
func (c *Client) terminal(ctx context.Context, path string, cmd []string, user string) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hc := *c.http
	hc.Timeout = 0
	addr := "ws" + strings.TrimPrefix(c.Server, "http") + "/api/v1" + c.ws(path)
	conn, resp, err := websocket.Dial(ctx, addr, &websocket.DialOptions{HTTPClient: &hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Token}, "User-Agent": {"capivaraflow-ctl"}}})
	if err != nil {
		if resp != nil && resp.Body != nil {
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.NewDecoder(resp.Body).Decode(&e) == nil && e.Error.Message != "" {
				return -1, errors.New(e.Error.Message)
			}
		}
		return -1, fmt.Errorf("cannot open a terminal on %s: %w", c.Server, err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)

	in := int(os.Stdin.Fd())
	start := map[string]any{"cmd": cmd, "user": user}
	restore := func() {}
	if term.IsTerminal(in) {
		if cols, rows, err := term.GetSize(in); err == nil {
			start["rows"], start["cols"] = rows, cols
		}
		if old, err := term.MakeRaw(in); err == nil {
			restore = func() { _ = term.Restore(in, old) }
		}
	}
	defer restore()
	raw, _ := json.Marshal(start)
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		return -1, err
	}
	stdin := os.Stdin
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stdin.Read(buf)
			if n > 0 {
				if conn.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	go func() {
		for range winch {
			if cols, rows, err := term.GetSize(in); err == nil {
				b, _ := json.Marshal(map[string]any{"type": "resize", "rows": rows, "cols": cols})
				_ = conn.Write(ctx, websocket.MessageText, b)
			}
		}
	}()
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			restore()
			return -1, errors.New("the connection ended before the command did")
		}
		if typ == websocket.MessageBinary {
			_, _ = os.Stdout.Write(data)
			continue
		}
		var m struct {
			Type    string `json:"type"`
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "exit":
			return m.Code, nil
		case "error":
			restore()
			return -1, errors.New(m.Message)
		}
	}
}
