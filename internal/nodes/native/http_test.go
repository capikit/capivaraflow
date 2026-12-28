package native

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The HTTP step opens its connections through the step's dialer, so a URL
// whose host is an application's name reaches that application.
func TestDialTransportUsesStepDialer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello from "+r.Host)
	}))
	defer srv.Close()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	var asked string
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		asked = addr
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	res, err := (&http.Client{Transport: dialTransport(dial)}).Get("http://myapp:8080/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if asked != "myapp:8080" || string(body) != "hello from myapp:8080" {
		t.Errorf("dialled %q, got %q", asked, body)
	}
}

// httpCtx is a step's context with a connection and the way out of the test.
type httpCtx struct {
	*fakeCtx
	credType string
	cred     map[string]any
}

func (c httpCtx) Credential() (string, map[string]any, error) { return c.credType, c.cred, nil }
func (c httpCtx) Check() bool                                 { return false }
func (c httpCtx) Template(s string, _ int) (any, error)       { return s, nil }
func (c httpCtx) Dial(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
}

// echoQuery answers with the query exactly as it arrived.
func echoQuery(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, query, _ := strings.Cut(r.RequestURI, "?")
		io.WriteString(w, query)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The address goes out the way it was typed; the query settings and a key
// kept in a connection are added to it.
func TestHTTPKeepsTheAddress(t *testing.T) {
	srv := echoQuery(t)
	n := httpRequest()
	for _, c := range []struct{ name, url, query, key, want string }{
		{"as typed", "/rates?@from='01-02-2026'&$orderby=when%20desc&$format=json", "", "", "@from='01-02-2026'&$orderby=when%20desc&$format=json"},
		{"a name alone", "/service?wsdl", "", "", "wsdl"},
		{"a space and an accent", "/search?q=São Paulo", "", "", "q=S%C3%A3o%20Paulo"},
		{"with a setting", "/list?sort=when%20desc", "a b & c", "", "sort=when%20desc&extra=a%20b%20%26%20c"},
		{"with a key", "/list?sort=when%20desc&key=typed", "", "k-1", "sort=when%20desc&key=k-1"},
		{"no query", "/list", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			params := map[string]any{"url": srv.URL + c.url}
			if c.query != "" {
				params["query"] = []any{map[string]any{"name": "extra", "value": c.query}}
			}
			ctx := httpCtx{fakeCtx: &fakeCtx{desc: n.Descriptor(), params: params, in: []domain.Item{{}}}}
			if c.key != "" {
				ctx.credType, ctx.cred = "httpQuery", map[string]any{"name": "key", "value": c.key}
			}
			res, err := n.Execute(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := res["main"][0]["data"]; got != c.want {
				t.Errorf("sent %v\nwant %s", got, c.want)
			}
		})
	}
}

// A call that reaches nobody names the host and the reason, and not the rest
// of the address.
func TestHTTPUnreachable(t *testing.T) {
	srv := echoQuery(t)
	srv.Close()
	n := httpRequest()
	ctx := httpCtx{fakeCtx: &fakeCtx{desc: n.Descriptor(), params: map[string]any{"url": srv.URL + "/orders?token=typed"}, in: []domain.Item{{}}}}
	ctx.credType, ctx.cred = "httpQuery", map[string]any{"name": "key", "value": "k-1"}
	_, err := n.Execute(ctx)
	if err == nil {
		t.Fatal("nobody answers there")
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	if msg := err.Error(); !strings.HasPrefix(msg, "could not reach "+host+": ") || !strings.Contains(msg, "refused") ||
		strings.Contains(msg, "k-1") || strings.Contains(msg, "typed") {
		t.Errorf("the message: %s", msg)
	}
	if err := errors.New("another"); nodes.CallError(err) != err {
		t.Error("an error that is not of a call changed")
	}
}

// What the model gives fills only its own place in the address.
func TestAgentToolAddress(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.RequestURI }))
	defer srv.Close()
	tool := agentTool{kind: "http", method: "GET", url: srv.URL + "/stock/{item}/now?unit={unit}&sort=when%20desc"}
	call := func(args map[string]any) error {
		got = ""
		_, err := agentHTTP(&fakeCtx{}, tool, args)
		return err
	}
	if err := call(map[string]any{"item": "a/b?c", "unit": "kg&all=1", "page": 2, "a": "x y"}); err != nil {
		t.Fatal(err)
	}
	if want := "/stock/a%2Fb%3Fc/now?unit=kg%26all%3D1&sort=when%20desc&a=x%20y&page=2"; got != want {
		t.Errorf("sent %s\nwant %s", got, want)
	}
	for _, args := range []map[string]any{{"item": "..", "unit": "kg"}, {"item": "a"}} {
		if err := call(args); err == nil || got != "" {
			t.Errorf("%v was sent as %q (%v)", args, got, err)
		}
	}
	tool.url = "http://[::1/{item}?unit={unit}"
	if err := call(map[string]any{"item": "a", "unit": "kg"}); err == nil {
		t.Error("an address that is not one was accepted")
	}
}

// Only a trigger has nothing before it.
func TestOnlyTriggersHaveNoInput(t *testing.T) {
	for _, n := range All() {
		if d := n.Descriptor(); (d.Kind == nodes.KindTrigger) != (len(d.Inputs) == 0) {
			t.Errorf("%s: kind %s, inputs %v", d.Type, d.Kind, d.Inputs)
		}
	}
}
