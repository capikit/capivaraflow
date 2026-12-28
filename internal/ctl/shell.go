package ctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/coder/websocket"
	"golang.org/x/term"
)

// dial opens a WebSocket on a path below /api/v1.
func (c *Client) dial(ctx context.Context, path string) (*websocket.Conn, error) {
	hc := *c.http
	hc.Timeout = 0
	addr := "ws" + strings.TrimPrefix(c.Server, "http") + "/api/v1" + path
	conn, resp, err := websocket.Dial(ctx, addr, &websocket.DialOptions{HTTPClient: &hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Token}, "User-Agent": {"capivaraflow-ctl"}}})
	if resp != nil {
		c.LastVersion = resp.Header.Get(VersionHeader)
		warnVersion(c.LastVersion)
	}
	if err == nil {
		conn.SetReadLimit(1 << 20)
		return conn, nil
	}
	if resp != nil && resp.StatusCode == http.StatusMethodNotAllowed {
		return nil, fmt.Errorf("the server on %s is older than this capi and cannot do this yet: update it (capi admin update)", c.Server)
	}
	if resp != nil && resp.Body != nil {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.NewDecoder(resp.Body).Decode(&e) == nil && e.Error.Message != "" {
			return nil, errors.New(e.Error.Message)
		}
	}
	return nil, fmt.Errorf("cannot reach %s: %w", c.Server, err)
}

// join runs what start says in a container at the other end of conn: in, when
// there is one, goes to it as it comes, and what it writes goes to out. It ends
// with the command, whatever is left of in, and returns its exit code.
func join(ctx context.Context, conn *websocket.Conn, start map[string]any, in io.Reader, out func([]byte) error) (int, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	raw, _ := json.Marshal(start)
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		return -1, err
	}
	go func() {
		buf := make([]byte, 32<<10)
		for in != nil {
			n, err := in.Read(buf)
			if n > 0 && conn.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
				return
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				// Half of it must not pass for the whole.
				cancel(fmt.Errorf("reading the input: %w", err))
				return
			}
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"eof"}`))
	}()
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return -1, cause
			}
			return -1, errors.New("the connection ended before the command did")
		}
		if typ == websocket.MessageBinary {
			if err := out(data); err != nil {
				return -1, err
			}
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
			return -1, errors.New(m.Message)
		}
	}
}

// command runs a command in a running container, without a terminal. What
// goes in and what comes out are passed on byte by byte, as they come, so a
// database's dump of any size goes either way.
func (c *Client) command(ctx context.Context, path string, start map[string]any, in io.Reader, stdout, stderr io.Writer) (int, error) {
	c.announce("POST", c.ws(path))
	conn, err := c.dial(ctx, c.ws(path))
	if err != nil {
		return -1, err
	}
	defer conn.CloseNow()
	return join(ctx, conn, start, in, func(data []byte) error {
		if len(data) == 0 {
			return nil
		}
		w := stdout
		if data[0] == 2 {
			w = stderr
		}
		_, err := w.Write(data[1:])
		return err
	})
}

// pipedInput is what was piped into capi, for a command to read; what is
// typed into a terminal goes to it only when asked for.
func pipedInput(typed bool) io.Reader {
	if fi, err := os.Stdin.Stat(); err != nil || (!typed && fi.Mode()&os.ModeCharDevice != 0) {
		return nil
	}
	return os.Stdin
}

// terminal opens a terminal in a running container and joins it to this
// one: keys go as they are typed (Ctrl-C included, it reaches what runs
// there), the window's size follows, and the remote command's exit code
// comes back. No cmd: a shell.
func (c *Client) terminal(ctx context.Context, path string, cmd []string, user string) (int, error) {
	conn, err := c.dial(ctx, c.ws(path))
	if err != nil {
		return -1, err
	}
	defer conn.CloseNow()
	in := int(os.Stdin.Fd())
	start := map[string]any{"cmd": cmd, "user": user}
	if term.IsTerminal(in) {
		if cols, rows, err := term.GetSize(in); err == nil {
			start["rows"], start["cols"] = rows, cols
		}
		if old, err := term.MakeRaw(in); err == nil {
			defer func() { _ = term.Restore(in, old) }()
		}
	}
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
	return join(ctx, conn, start, os.Stdin, func(data []byte) error {
		_, err := os.Stdout.Write(data)
		return err
	})
}
