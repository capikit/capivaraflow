package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// shellEngine has one running container whose terminal repeats what is typed.
type shellEngine struct {
	container.Engine
	ws   string
	spec chan container.ExecSpec
}

func (e *shellEngine) Inspect(context.Context, string) (container.Info, error) {
	return container.Info{ID: "c1", Name: "web-1", State: "running", Labels: map[string]string{container.LabelWorkspace: e.ws}}, nil
}

func (e *shellEngine) Exec(_ context.Context, _ string, s container.ExecSpec) (int, error) {
	e.spec <- s
	buf := make([]byte, 64)
	n, _ := s.Stdin.Read(buf)
	_, _ = io.WriteString(s.Stdout, "typed: "+string(buf[:n]))
	return 4, nil
}

// A terminal passes keys and the screen both ways and ends with the exit
// code; a page of another site and a read-only key do not get one.
func TestContainerTerminal(t *testing.T) {
	f := ctlServer(t)
	eng := &shellEngine{ws: f.ws, spec: make(chan container.ExecSpec, 1)}
	f.api.Containers = eng
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr := "ws" + strings.TrimPrefix(f.server, "http") + "/api/v1/workspaces/" + f.ws + "/containers/web-1/shell"
	dial := func(token, origin string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{"Authorization": {"Bearer " + token}}
		if origin != "" {
			h.Set("Origin", origin)
		}
		return websocket.Dial(ctx, addr, &websocket.DialOptions{HTTPHeader: h})
	}
	admin := os.Getenv("CAPIVARAFLOW_TOKEN")

	if _, res, err := dial(admin, "https://elsewhere.example"); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("a page of another site: %v %v", res, err)
	}
	token, hash, _ := auth.NewToken("lf_")
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "reader", token[:10], hash, []string{"api"}, true); err != nil {
		t.Fatal(err)
	}
	if _, res, err := dial(token, ""); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("a read-only key: %v %v", res, err)
	}

	conn, _, err := dial(admin, "")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"user":"root","rows":30,"cols":100}`))
	spec := <-eng.spec
	if !spec.TTY || spec.Rows != 30 || spec.Cols != 100 || spec.User != "root" || len(spec.Cmd) == 0 {
		t.Fatalf("spec: %+v", spec)
	}
	_ = conn.Write(ctx, websocket.MessageBinary, []byte("ls\r"))
	typ, data, err := conn.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "typed: ls\r" {
		t.Fatalf("screen: %v %q %v", typ, data, err)
	}
	typ, data, err = conn.Read(ctx)
	var end struct {
		Type string `json:"type"`
		Code int    `json:"code"`
	}
	if err != nil || typ != websocket.MessageText || json.Unmarshal(data, &end) != nil || end.Type != "exit" || end.Code != 4 {
		t.Fatalf("end: %v %q %v", typ, data, err)
	}
	logs, err := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range logs {
		found = found || ev.Action == "infra.container.shell"
	}
	if !found {
		t.Fatalf("the terminal is not in the audit log: %+v", logs)
	}
}
