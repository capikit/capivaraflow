package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// appServer is a server with a table of made-up orders, called over HTTP the
// way the pages of an app do.
type appServer struct {
	*ctlFixture
	t *testing.T
	// member is the key of someone who may edit the workspace.
	member string
}

func newAppServer(t *testing.T) *appServer {
	t.Helper()
	s := &appServer{ctlFixture: ctlServer(t), t: t, member: os.Getenv("CAPIVARAFLOW_TOKEN")}
	s.ok("POST", "/tables", map[string]any{"name": "orders", "columns": []map[string]string{
		{"name": "item", "type": "text"}, {"name": "amount", "type": "number"}, {"name": "paid", "type": "boolean"}, {"name": "note", "type": "text"}}}, nil)
	for _, row := range []map[string]any{
		{"item": "Espresso", "amount": 6, "paid": true, "note": "for Ana Lima"},
		{"item": "Cheese bread", "amount": 9, "paid": false},
		{"item": "Filter coffee", "amount": 5},
	} {
		s.ok("POST", "/tables/orders/rows", row, nil)
	}
	return s
}

// do sends a request as who ("" is a visitor nobody knows; otherwise an API
// key, or a cookie written name=value) and returns its status and its body.
func (s *appServer) do(who, method, path string, body any) (int, string) {
	s.t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(method, s.server+"/api/v1"+path, bytes.NewReader(b))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "capivaraflow")
	req.Header.Set("Content-Type", "application/json")
	switch {
	case strings.Contains(who, "="):
		req.Header.Set("Cookie", who)
	case who != "":
		req.Header.Set("Authorization", "Bearer "+who)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// ok sends a request to the workspace as its member, expects it to work and
// reads the answer into out (nil: not needed).
func (s *appServer) ok(method, path string, body, out any) {
	s.t.Helper()
	code, raw := s.do(s.member, method, "/workspaces/"+s.ws+path, body)
	if code >= 300 {
		s.t.Fatalf("%s %s: %d %s", method, path, code, raw)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			s.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
}

// app makes an app of one page with the given blocks.
func (s *appServer) app(access string, blocks ...domain.AppBlock) domain.App {
	s.t.Helper()
	var a domain.App
	s.ok("POST", "/apps", domain.App{Name: "Harbor Coffee", Access: access, Pages: []domain.AppPage{{Title: "Home", Blocks: blocks}}}, &a)
	return a
}
