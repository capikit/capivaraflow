package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type withKey struct{ key string }

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+k.key)
	return http.DefaultTransport.RoundTrip(r)
}

// A client made with the official SDK signs in, lists and calls tools; a
// key that only reads is not offered the others.
func TestMCPOfficialClient(t *testing.T) {
	o := newOAuthFixture(t)
	ctx := context.Background()
	for _, readOnly := range []bool{false, true} {
		clientID, redirect, code := o.signIn(readOnly)
		tok, status := o.exchange(clientID, redirect, code, testVerifier)
		if status != http.StatusOK {
			t.Fatalf("sign in: %d", status)
		}
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		session, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: o.server + "/mcp", HTTPClient: &http.Client{Transport: withKey{tok.AccessToken}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if in := session.InitializeResult(); in.ServerInfo.Name != "capivaraflow" || !strings.Contains(in.Instructions, "explain") {
			t.Errorf("%+v", in)
		}
		list, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		offered := map[string]*mcp.Tool{}
		for _, tool := range list.Tools {
			offered[tool.Name] = tool
		}
		if offered["list_workflows"] == nil || !offered["list_workflows"].Annotations.ReadOnlyHint || (offered["delete_workflow"] == nil) != readOnly {
			t.Errorf("read only %v: %d tools", readOnly, len(offered))
		}
		for _, e := range mcpEveryday {
			if (offered[e.tool] == nil) != readOnly {
				t.Errorf("read only %v: %s", readOnly, e.tool)
			}
		}
		if del := offered["delete_app"]; del != nil && (del.Annotations.DestructiveHint == nil || !*del.Annotations.DestructiveHint) {
			t.Errorf("delete_app does not say that it deletes: %+v", del.Annotations)
		}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_workflows"})
		if err != nil || res.IsError {
			t.Errorf("a tool: %+v %v", res, err)
		}
		res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "get_workflow", Arguments: map[string]any{"workflow": "nope"}})
		if err != nil || !res.IsError {
			t.Errorf("a tool that fails says so in its answer: %+v %v", res, err)
		}
		if res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "list_workflows", Arguments: []string{"a"}}); err == nil && !res.IsError {
			t.Error("arguments that are not an object")
		}
		if _, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "delete_workflow"}); readOnly && err == nil {
			t.Error("a read-only key called a tool that writes")
		}
		session.Close()
	}
}

// Clients of every version of the protocol so far get in, also those that
// send nothing but the message.
func TestMCPOlderClients(t *testing.T) {
	o := newOAuthFixture(t)
	clientID, redirect, code := o.signIn(false)
	tok, _ := o.exchange(clientID, redirect, code, testVerifier)
	post := func(body, version string, out any) *http.Response {
		req, _ := http.NewRequest("POST", o.server+"/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req.Header.Set("Content-Type", "application/json")
		if version != "" {
			req.Header.Set("MCP-Protocol-Version", version)
		}
		return o.do(req, out)
	}
	for _, v := range []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"} {
		var out struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"result"`
		}
		res := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+v+`","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`, "", &out)
		if res.StatusCode != http.StatusOK || out.Result.ProtocolVersion != v {
			t.Errorf("%s: %d %+v", v, res.StatusCode, out)
		}
		if res := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, v, nil); res.StatusCode != http.StatusAccepted {
			t.Errorf("%s, a notification: %d", v, res.StatusCode)
		}
		var list map[string]any
		if post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, v, &list); !hasTool(list, "run_workflow") {
			t.Errorf("%s: no tools: %v", v, list)
		}
	}
	if res := post(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`+strings.Repeat("a", 3<<20)+`"}}`, "", nil); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("3 MB: %d", res.StatusCode)
	}
}

func TestMCPToolPanicIsAnError(t *testing.T) {
	text, err := guardPanic(func() (string, error) { panic("a bug") })
	if text != "" || err == nil || strings.Contains(err.Error(), "bug") {
		t.Errorf("%q %v", text, err)
	}
}
