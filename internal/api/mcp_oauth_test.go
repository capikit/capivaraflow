package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// syncBuffer collects the server's log, to check no secret lands in it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type oauthFixture struct {
	*ctlFixture
	t          *testing.T
	cookie     string
	logs       *syncBuffer
	noRedirect *http.Client
}

func newOAuthFixture(t *testing.T) *oauthFixture {
	f := ctlServer(t)
	f.api.MCP = true
	logs := &syncBuffer{}
	f.api.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cookie, _, _ := auth.NewToken("s_")
	if err := f.st.CreateSession(context.Background(), auth.HashToken(cookie), f.admin.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return &oauthFixture{ctlFixture: f, t: t, cookie: cookie, logs: logs,
		noRedirect: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (o *oauthFixture) do(req *http.Request, out any) *http.Response {
	o.t.Helper()
	res, err := o.noRedirect.Do(req)
	if err != nil {
		o.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if out != nil {
		_ = json.Unmarshal(body, out)
	}
	return res
}

func (o *oauthFixture) get(path string, out any) *http.Response {
	req, _ := http.NewRequest("GET", o.server+path, nil)
	return o.do(req, out)
}

func (o *oauthFixture) register(meta map[string]any, out any) *http.Response {
	b, _ := json.Marshal(meta)
	req, _ := http.NewRequest("POST", o.server+"/oauth/register", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	return o.do(req, out)
}

// person calls the API as the signed-in admin, from the panel.
func (o *oauthFixture) person(method, path string, body any, out any) *http.Response {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, o.server+"/api/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: o.cookie})
	req.Header.Set("X-Requested-With", "capivaraflow")
	return o.do(req, out)
}

func (o *oauthFixture) token(form url.Values, out any) *http.Response {
	req, _ := http.NewRequest("POST", o.server+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return o.do(req, out)
}

func (o *oauthFixture) mcp(token, method string) (int, map[string]any, http.Header) {
	o.t.Helper()
	req, _ := http.NewRequest("POST", o.server+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{}}`))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	var out map[string]any
	res := o.do(req, &out)
	return res.StatusCode, out, res.Header
}

func hasTool(out map[string]any, name string) bool {
	res, _ := out["result"].(map[string]any)
	list, _ := res["tools"].([]any)
	for _, t := range list {
		if m, _ := t.(map[string]any); m["name"] == name {
			return true
		}
	}
	return false
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

const testVerifier = "a-verifier-of-enough-length-0123456789-abcdefghij"

type tokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

// signIn runs registration, authorization and consent, and returns the
// client id and the code the browser is sent back with.
func (o *oauthFixture) signIn(readOnly bool) (clientID, redirect, code string) {
	o.t.Helper()
	var reg struct {
		ClientID string `json:"client_id"`
	}
	if res := o.register(map[string]any{"client_name": "Test Agent", "redirect_uris": []string{"http://127.0.0.1:1234/callback"},
		"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"}}, &reg); res.StatusCode != 201 || reg.ClientID == "" {
		o.t.Fatalf("register: %d", res.StatusCode)
	}
	redirect = "http://127.0.0.1:5555/callback" // another port: fine on loopback
	q := url.Values{"response_type": {"code"}, "client_id": {reg.ClientID}, "redirect_uri": {redirect}, "state": {"st4te"},
		"code_challenge": {challengeOf(testVerifier)}, "code_challenge_method": {"S256"}, "resource": {o.server + "/mcp"}, "scope": {"mcp"}}
	res := o.get("/oauth/authorize?"+q.Encode(), nil)
	loc := res.Header.Get("Location")
	if res.StatusCode != 302 || !strings.HasPrefix(loc, "/oauth-consent?request=") {
		o.t.Fatalf("authorize: %d %s", res.StatusCode, loc)
	}
	id := strings.TrimPrefix(loc, "/oauth-consent?request=")
	var ans struct{ Status, Redirect string }
	if res := o.person("POST", "/oauth/requests/"+id, map[string]any{"approve": true, "workspace": o.ws, "readOnly": readOnly}, &ans); res.StatusCode != 200 {
		o.t.Fatalf("approve: %d", res.StatusCode)
	}
	u, _ := url.Parse(ans.Redirect)
	if u.Host != "127.0.0.1:5555" || u.Query().Get("state") != "st4te" || u.Query().Get("iss") != o.server || u.Query().Get("code") == "" {
		o.t.Fatalf("redirect: %s", ans.Redirect)
	}
	return reg.ClientID, redirect, u.Query().Get("code")
}

func (o *oauthFixture) exchange(clientID, redirect, code, verifier string) (tokens, int) {
	var tk tokens
	res := o.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {o.server + "/mcp"}}, &tk)
	return tk, res.StatusCode
}

func (o *oauthFixture) refresh(clientID, rt string) (tokens, int) {
	var tk tokens
	res := o.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {clientID}}, &tk)
	return tk, res.StatusCode
}

func (o *oauthFixture) actions() map[string]int {
	evs, err := o.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: o.ws, Limit: 1000})
	if err != nil {
		o.t.Fatal(err)
	}
	out := map[string]int{}
	for _, e := range evs {
		out[e.Action]++
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), "lf_") || strings.Contains(string(b), "lfr_") {
			o.t.Errorf("audit event holds a token: %s", b)
		}
	}
	return out
}

func TestMCPSignInDiscovery(t *testing.T) {
	o := newOAuthFixture(t)
	code, _, h := o.mcp("", "tools/list")
	if code != 401 || h.Get("WWW-Authenticate") != `Bearer resource_metadata="`+o.server+`/.well-known/oauth-protected-resource", scope="mcp"` {
		t.Fatalf("401: %d %q", code, h.Get("WWW-Authenticate"))
	}
	if code, _, h := o.mcp("lf_wrong", "tools/list"); code != 401 || !strings.Contains(h.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Fatalf("bad key: %d %q", code, h.Get("WWW-Authenticate"))
	}
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		var prm struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
			Scopes               []string `json:"scopes_supported"`
			Bearer               []string `json:"bearer_methods_supported"`
		}
		if res := o.get(p, &prm); res.StatusCode != 200 || prm.Resource != o.server+"/mcp" || prm.AuthorizationServers[0] != o.server ||
			prm.Scopes[0] != "mcp" || prm.Bearer[0] != "header" || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %+v", p, res.StatusCode, prm)
		}
	}
	var asm map[string]any
	if res := o.get("/.well-known/oauth-authorization-server", &asm); res.StatusCode != 200 {
		t.Fatalf("as metadata: %d", res.StatusCode)
	}
	if asm["issuer"] != o.server || asm["token_endpoint"] != o.server+"/oauth/token" || asm["registration_endpoint"] != o.server+"/oauth/register" ||
		asm["authorization_endpoint"] != o.server+"/oauth/authorize" || asm["code_challenge_methods_supported"].([]any)[0] != "S256" ||
		len(asm["code_challenge_methods_supported"].([]any)) != 1 || asm["token_endpoint_auth_methods_supported"].([]any)[0] != "none" {
		t.Fatalf("as metadata: %+v", asm)
	}
	// Other names under .well-known are not the interface's page.
	if res := o.get("/.well-known/openid-configuration", nil); res.StatusCode != 404 {
		t.Fatalf("openid-configuration: %d", res.StatusCode)
	}
	// A configured public_host wins over the Host header.
	o.api.PanelHost = func() string { return "flows.example.com" }
	var prm struct{ Resource string }
	req, _ := http.NewRequest("GET", o.server+"/.well-known/oauth-protected-resource", nil)
	req.Host = "evil.example.net"
	if o.do(req, &prm); prm.Resource != "https://flows.example.com/mcp" {
		t.Fatalf("public host: %+v", prm)
	}
	o.api.PanelHost = nil
	// Turned off: nothing is there.
	o.api.MCP = false
	if res := o.get("/.well-known/oauth-authorization-server", nil); res.StatusCode != 404 {
		t.Fatalf("disabled: %d", res.StatusCode)
	}
}

func TestMCPSignInRegistration(t *testing.T) {
	o := newOAuthFixture(t)
	for _, bad := range []map[string]any{
		{"redirect_uris": []string{"http://example.com/cb"}},       // plain http off loopback
		{"redirect_uris": []string{"cursor://callback"}},           // custom scheme
		{"redirect_uris": []string{"javascript:alert(1)"}},         // script
		{"redirect_uris": []string{"https://user@example.com/cb"}}, // user info
		{"redirect_uris": []string{"https://example.com/cb#frag"}}, // fragment
		{"redirect_uris": []string{"http://127.0.0.2:80/cb"}},      // not exactly loopback
		{"redirect_uris": []string{}},                              // none
		{"redirect_uris": []string{"https://example.com/cb"}, "token_endpoint_auth_method": "client_secret_basic"},
		{"redirect_uris": []string{"https://example.com/cb"}, "grant_types": []string{"client_credentials"}},
		{"redirect_uris": []string{"https://example.com/cb"}, "response_types": []string{"token"}},
	} {
		var e struct{ Error string }
		if res := o.register(bad, &e); res.StatusCode != 400 || e.Error == "" {
			t.Errorf("accepted %v: %d", bad, res.StatusCode)
		}
	}
	var reg struct {
		ClientID   string `json:"client_id"`
		ClientName string `json:"client_name"`
		AuthMethod string `json:"token_endpoint_auth_method"`
	}
	o.api.oauthReg = newRateLimiter(10) // the refusals above counted too
	long := strings.Repeat("N", 200) + "\x1b[31m"
	if res := o.register(map[string]any{"client_name": long, "redirect_uris": []string{"http://[::1]:0/cb", "https://agent.example.com/cb"}}, &reg); res.StatusCode != 201 {
		t.Fatalf("register: %d", res.StatusCode)
	}
	if len([]rune(reg.ClientName)) != 60 || strings.ContainsRune(reg.ClientName, 0x1b) || reg.AuthMethod != "none" {
		t.Fatalf("name not bounded or cleaned: %q %+v", reg.ClientName, reg)
	}
	// The number of stored clients is capped.
	defer func(n int) { oauthMaxClients = n }(oauthMaxClients)
	oauthMaxClients = 2
	if res := o.register(map[string]any{"redirect_uris": []string{"https://agent.example.com/cb"}}, nil); res.StatusCode != 201 {
		t.Fatalf("second: %d", res.StatusCode)
	}
	if res := o.register(map[string]any{"redirect_uris": []string{"https://agent.example.com/cb"}}, nil); res.StatusCode != 503 {
		t.Fatalf("over the cap: %d", res.StatusCode)
	}
	// And registering is rate-limited per address.
	oauthMaxClients = 1000
	limited := false
	for i := 0; i < 12; i++ {
		if res := o.register(map[string]any{"redirect_uris": []string{"https://agent.example.com/cb"}}, nil); res.StatusCode == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("registration is not rate-limited")
	}
}

func TestMCPSignInClientsExpire(t *testing.T) {
	o := newOAuthFixture(t)
	ctx := context.Background()
	c, err := o.st.CreateOAuthClient(ctx, "old", []string{"https://agent.example.com/cb"})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.st.PurgeOAuth(ctx, time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.OAuthClient(ctx, c.ID); err != nil {
		t.Fatal("a fresh client was purged")
	}
	if err := o.st.PurgeOAuth(ctx, -time.Second, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.OAuthClient(ctx, c.ID); err == nil {
		t.Fatal("a client never used was kept")
	}
}

func TestMCPSignInAuthorizeChecks(t *testing.T) {
	o := newOAuthFixture(t)
	var reg struct {
		ClientID string `json:"client_id"`
	}
	o.register(map[string]any{"redirect_uris": []string{"http://localhost:7000/cb", "https://agent.example.com/cb"}}, &reg)
	base := func() url.Values {
		return url.Values{"response_type": {"code"}, "client_id": {reg.ClientID}, "redirect_uri": {"https://agent.example.com/cb"},
			"state": {"s1"}, "code_challenge": {challengeOf(testVerifier)}, "code_challenge_method": {"S256"}}
	}
	loc := func(q url.Values) string {
		res := o.get("/oauth/authorize?"+q.Encode(), nil)
		if res.StatusCode != 302 {
			t.Fatalf("status %d", res.StatusCode)
		}
		if res.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatal("authorize answers can be framed")
		}
		return res.Header.Get("Location")
	}
	// Before the client and redirect are known: capivaraflow's own page, never the given address.
	for name, change := range map[string]func(url.Values){
		"unknown client":      func(q url.Values) { q.Set("client_id", "nope") },
		"redirect elsewhere":  func(q url.Values) { q.Set("redirect_uri", "https://evil.example.net/cb") },
		"https other path":    func(q url.Values) { q.Set("redirect_uri", "https://agent.example.com/other") },
		"https other port":    func(q url.Values) { q.Set("redirect_uri", "https://agent.example.com:8443/cb") },
		"loopback other host": func(q url.Values) { q.Set("redirect_uri", "http://127.0.0.1:7000/cb") },
		"loopback other path": func(q url.Values) { q.Set("redirect_uri", "http://localhost:7000/evil") },
	} {
		q := base()
		change(q)
		if l := loc(q); !strings.HasPrefix(l, "/oauth-consent?error=") {
			t.Errorf("%s: sent to %s", name, l)
		}
	}
	// After: back to the client, with its state.
	for name, c := range map[string]struct {
		change func(url.Values)
		err    string
	}{
		"no PKCE":        {func(q url.Values) { q.Del("code_challenge") }, "invalid_request"},
		"plain PKCE":     {func(q url.Values) { q.Set("code_challenge_method", "plain") }, "invalid_request"},
		"token response": {func(q url.Values) { q.Set("response_type", "token") }, "unsupported_response_type"},
		"no state":       {func(q url.Values) { q.Del("state") }, "invalid_request"},
		"other resource": {func(q url.Values) { q.Set("resource", "https://other.example.com/mcp") }, "invalid_target"},
	} {
		q := base()
		c.change(q)
		u, _ := url.Parse(loc(q))
		if u.Host != "agent.example.com" || u.Query().Get("error") != c.err || (q.Get("state") != "" && u.Query().Get("state") != "s1") {
			t.Errorf("%s: %s", name, u)
		}
	}
	// A loopback address may change its port.
	q := base()
	q.Set("redirect_uri", "http://localhost:40123/cb")
	if l := loc(q); !strings.HasPrefix(l, "/oauth-consent?request=") {
		t.Fatalf("loopback port: %s", l)
	}
	id := strings.TrimPrefix(loc(base()), "/oauth-consent?request=")
	// Only a person signed in to the panel sees and answers it, with the CSRF header.
	if res := o.get("/api/v1/oauth/requests/"+id, nil); res.StatusCode != 401 {
		t.Fatalf("anonymous: %d", res.StatusCode)
	}
	req, _ := http.NewRequest("POST", o.server+"/api/v1/oauth/requests/"+id, strings.NewReader(`{"approve":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: o.cookie})
	if res := o.do(req, nil); res.StatusCode != 403 {
		t.Fatalf("no CSRF header: %d", res.StatusCode)
	}
	key := o.key(t, o.admin.ID, "a key")
	req, _ = http.NewRequest("POST", o.server+"/api/v1/oauth/requests/"+id, strings.NewReader(`{"approve":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if res := o.do(req, nil); res.StatusCode != 403 {
		t.Fatalf("an API key approved: %d", res.StatusCode)
	}
	var view struct {
		ClientName, RedirectHost string
		Loopback                 bool
	}
	if res := o.person("GET", "/oauth/requests/"+id, nil, &view); res.StatusCode != 200 || view.RedirectHost != "agent.example.com" || view.Loopback {
		t.Fatalf("view: %d %+v", res.StatusCode, view)
	}
	if res := o.person("POST", "/oauth/requests/"+id, map[string]any{"approve": true, "workspace": "not-mine"}, nil); res.StatusCode != 400 {
		t.Fatalf("other workspace: %d", res.StatusCode)
	}
	var ans struct{ Status, Redirect string }
	if res := o.person("POST", "/oauth/requests/"+id, map[string]any{"approve": false, "workspace": o.ws}, &ans); res.StatusCode != 200 {
		t.Fatalf("deny: %d", res.StatusCode)
	}
	u, _ := url.Parse(ans.Redirect)
	if ans.Status != "denied" || u.Query().Get("error") != "access_denied" || u.Query().Get("state") != "s1" || u.Query().Get("code") != "" {
		t.Fatalf("deny: %+v", ans)
	}
	// One answer per request.
	if res := o.person("POST", "/oauth/requests/"+id, map[string]any{"approve": true, "workspace": o.ws}, nil); res.StatusCode != 404 {
		t.Fatalf("answered twice: %d", res.StatusCode)
	}
	if o.actions()["oauth.deny"] != 1 {
		t.Fatal("deny not audited")
	}
}

func TestMCPSignInFlow(t *testing.T) {
	o := newOAuthFixture(t)
	ctx := context.Background()
	clientID, redirect, code := o.signIn(false)

	// The code is bound to its client, its redirect and the PKCE verifier,
	// and a wrong try spends it.
	if _, st := o.exchange(clientID, redirect, code, testVerifier+"x"); st != 400 {
		t.Fatalf("wrong verifier: %d", st)
	}
	if _, st := o.exchange(clientID, redirect, code, testVerifier); st != 400 {
		t.Fatalf("a spent code worked: %d", st)
	}
	clientID, redirect, code = o.signIn(false)
	if _, st := o.exchange(clientID, "http://127.0.0.1:5556/callback", code, testVerifier); st != 400 {
		t.Fatalf("other redirect: %d", st)
	}
	clientID, redirect, code = o.signIn(false)
	if _, st := o.exchange("someone-else", redirect, code, testVerifier); st != 400 {
		t.Fatalf("other client: %d", st)
	}
	clientID, redirect, code = o.signIn(false)
	var tk tokens
	res := o.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {redirect}, "code_verifier": {testVerifier}, "resource": {"https://other.example.com/mcp"}}, &tk)
	if res.StatusCode != 400 || tk.Error != "invalid_target" {
		t.Fatalf("other resource: %d %+v", res.StatusCode, tk)
	}
	tk, st := o.exchange(clientID, redirect, code, testVerifier)
	if st != 200 || tk.TokenType != "Bearer" || tk.ExpiresIn != 3600 || !strings.HasPrefix(tk.AccessToken, "lf_") || tk.RefreshToken == "" || tk.Scope != "mcp" {
		t.Fatalf("exchange: %d %+v", st, tk)
	}

	// The token is an API key of the mcp scope, bound to the workspace, listed in Settings.
	if c, out, _ := o.mcp(tk.AccessToken, "tools/list"); c != 200 || !hasTool(out, "apply_workflow") {
		t.Fatalf("tools/list: %d", c)
	}
	var keys []struct {
		ID, Name, WorkspaceID string
		Scopes                []string
		SignIn                bool
	}
	o.person("GET", "/api-keys", nil, &keys)
	var keyID string
	for _, k := range keys {
		if k.Name == "Test Agent (MCP sign-in)" {
			keyID = k.ID
			if k.WorkspaceID != o.ws || len(k.Scopes) != 1 || k.Scopes[0] != "mcp" || !k.SignIn {
				t.Fatalf("key: %+v", k)
			}
		}
	}
	if keyID == "" {
		t.Fatalf("key not listed: %+v", keys)
	}
	// Never the REST API.
	req, _ := http.NewRequest("GET", o.server+"/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+tk.AccessToken)
	if res := o.do(req, nil); res.StatusCode != 403 {
		t.Fatalf("REST with an MCP sign-in key: %d", res.StatusCode)
	}
	// Only the chosen workspace: another of the same person is out of reach.
	other, err := o.st.CreateWorkspace(ctx, "Other", o.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	mcpReq := func(r *http.Request) *http.Request {
		r = r.WithContext(context.WithValue(r.Context(), ctxMCP, true))
		r.Header.Set("Authorization", "Bearer "+tk.AccessToken)
		return r
	}
	rec := func(path string) int {
		req, _ := http.NewRequest("GET", "/api/v1"+path, nil)
		w := httptest.NewRecorder()
		o.api.router.ServeHTTP(w, mcpReq(req))
		return w.Code
	}
	if c := rec("/workspaces/" + other.ID + "/workflows"); c != 404 {
		t.Fatalf("other workspace through MCP: %d", c)
	}
	if c := rec("/workspaces/" + o.ws + "/workflows"); c != 200 {
		t.Fatalf("own workspace through MCP: %d", c)
	}
	if c := rec("/workspaces/" + other.ID + "/quota"); c != 404 {
		t.Fatalf("other workspace's quota through MCP: %d", c)
	}

	// A code used twice revokes what the first use got.
	if _, st := o.exchange(clientID, redirect, code, testVerifier); st != 400 {
		t.Fatalf("code reuse: %d", st)
	}
	if c, _, _ := o.mcp(tk.AccessToken, "tools/list"); c != 401 {
		t.Fatalf("key survived a code reuse: %d", c)
	}
	if _, st := o.refresh(clientID, tk.RefreshToken); st != 400 {
		t.Fatalf("refresh survived a code reuse: %d", st)
	}

	// Refresh rotates both tokens; the old access token stops at once.
	clientID, redirect, code = o.signIn(true)
	tk, _ = o.exchange(clientID, redirect, code, testVerifier)
	if c, out, _ := o.mcp(tk.AccessToken, "tools/list"); c != 200 || hasTool(out, "apply_workflow") || !hasTool(out, "list_workflows") {
		t.Fatalf("read-only sign-in shows write tools: %d", c)
	}
	if _, st := o.refresh("someone-else", tk.RefreshToken); st != 400 {
		t.Fatalf("refresh by another client: %d", st)
	}
	tk2, st := o.refresh(clientID, tk.RefreshToken)
	if st != 200 || tk2.AccessToken == tk.AccessToken || tk2.RefreshToken == tk.RefreshToken {
		t.Fatalf("refresh: %d %+v", st, tk2)
	}
	if c, _, _ := o.mcp(tk.AccessToken, "tools/list"); c != 401 {
		t.Fatalf("old access token still works: %d", c)
	}
	if c, _, _ := o.mcp(tk2.AccessToken, "tools/list"); c != 200 {
		t.Fatalf("new access token: %d", c)
	}
	// Reusing the old refresh token revokes the whole grant.
	if _, st := o.refresh(clientID, tk.RefreshToken); st != 400 {
		t.Fatalf("old refresh token: %d", st)
	}
	if c, _, _ := o.mcp(tk2.AccessToken, "tools/list"); c != 401 {
		t.Fatalf("grant survived a refresh reuse: %d", c)
	}
	if _, st := o.refresh(clientID, tk2.RefreshToken); st != 400 {
		t.Fatalf("new refresh token survived a reuse: %d", st)
	}

	// Revoking the key in Settings ends access, refresh included.
	clientID, redirect, code = o.signIn(false)
	tk, _ = o.exchange(clientID, redirect, code, testVerifier)
	keys = nil
	o.person("GET", "/api-keys", nil, &keys)
	for _, k := range keys {
		if k.SignIn {
			if res := o.person("DELETE", "/api-keys/"+k.ID, nil, nil); res.StatusCode != 204 {
				t.Fatalf("revoke: %d", res.StatusCode)
			}
		}
	}
	if c, _, _ := o.mcp(tk.AccessToken, "tools/list"); c != 401 {
		t.Fatalf("revoked key works: %d", c)
	}
	if _, st := o.refresh(clientID, tk.RefreshToken); st != 400 {
		t.Fatalf("refresh after revoke: %d", st)
	}

	// An access token past its hour is refused with invalid_token.
	clientID, redirect, code = o.signIn(false)
	tk, _ = o.exchange(clientID, redirect, code, testVerifier)
	if _, err := o.st.DB().NewUpdate().Table("api_keys").Set("expires_at = ?", time.Now().Add(-time.Minute).UTC()).Where("expires_at IS NOT NULL").Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _, h := o.mcp(tk.AccessToken, "tools/list"); c != 401 || !strings.Contains(h.Get("WWW-Authenticate"), "invalid_token") {
		t.Fatalf("expired: %d", c)
	}
	if tk2, st := o.refresh(clientID, tk.RefreshToken); st != 200 {
		t.Fatalf("refresh of an expired key: %d", st)
	} else if c, _, _ := o.mcp(tk2.AccessToken, "tools/list"); c != 200 {
		t.Fatalf("renewed key: %d", c)
	}

	// Everything was audited, without a token in the events or the log.
	acts := o.actions()
	for _, a := range []string{"oauth.approve", "apikey.create", "oauth.refresh", "oauth.revoke", "apikey.delete"} {
		if acts[a] == 0 {
			t.Errorf("%s not audited: %v", a, acts)
		}
	}
	logs := o.logs.String()
	for _, secret := range []string{tk.AccessToken, tk.RefreshToken, code, "lf_", "lfr_", "code="} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

func TestMCPSignInCodeExpires(t *testing.T) {
	o := newOAuthFixture(t)
	clientID, redirect, code := o.signIn(false)
	o.api.oauth.mu.Lock()
	for _, c := range o.api.oauth.codes {
		c.created = c.created.Add(-2 * time.Minute)
	}
	o.api.oauth.mu.Unlock()
	if _, st := o.exchange(clientID, redirect, code, testVerifier); st != 400 {
		t.Fatalf("an expired code worked: %d", st)
	}
}

func TestRedirectMatching(t *testing.T) {
	for _, c := range []struct {
		reg, given string
		ok         bool
	}{
		{"http://127.0.0.1:1/cb", "http://127.0.0.1:65000/cb", true},
		{"http://[::1]:1/cb", "http://[::1]:2/cb", true},
		{"http://localhost/cb", "http://localhost:3000/cb", true},
		{"http://127.0.0.1:1/cb", "http://localhost:1/cb", false},
		{"http://127.0.0.1:1/cb", "http://127.0.0.1:1/cb?x=1", false},
		{"http://127.0.0.1:1/cb", "http://127.0.0.1:1/cb#x", false},
		{"https://a.example.com/cb", "https://a.example.com:444/cb", false},
		{"https://a.example.com/cb", "https://a.example.com/cb", true},
		{"https://a.example.com/cb", "https://a.example.com/cb/", false},
	} {
		if got := redirectMatches(c.reg, c.given); got != c.ok {
			t.Errorf("%s vs %s: %v", c.reg, c.given, got)
		}
	}
	if !sameResource("HTTPS://Flows.Example.com:443/mcp", "https://flows.example.com/mcp") || sameResource("https://flows.example.com/mcp", "https://flows.example.com/mcp2") {
		t.Fatal("sameResource")
	}
}
