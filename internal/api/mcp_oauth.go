package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// MCP sign-in: the MCP authorization spec (2025-06-18), which is OAuth 2.1
// with PKCE (S256 only), protected resource metadata (RFC 9728),
// authorization server metadata (RFC 8414), dynamic client registration
// (RFC 7591) and resource indicators (RFC 8707). An agent harness gets a
// 401 from /mcp, finds this server's metadata, registers itself, opens the
// browser on the consent page, and after a person allows it exchanges the
// code for a key; nothing is copied by hand and nothing passes through the
// model.
//
// The access token IS an API key: hashed in api_keys, scope mcp (read-only
// if the person chose so), bound to the workspace the person picked, listed
// and revocable in Settings > My account > API keys. It expires after an hour; the
// refresh token gives the same key a new secret (and itself is replaced on
// every use). Revoking the key in Settings ends the grant: refresh fails.

const (
	oauthRequestTTL = 10 * time.Minute    // a consent page waiting for an answer
	oauthCodeTTL    = 90 * time.Second    // an authorization code
	oauthAccessTTL  = time.Hour           // the key's secret
	oauthRefreshTTL = 30 * 24 * time.Hour // a refresh token not used for this long dies
	oauthMaxPending = 500                 // waiting requests and codes held in memory, each
	// Registered clients that never got a grant are forgotten after a day;
	// clients without a grant, after 90 days unused.
	oauthClientNeverUsed = 24 * time.Hour
	oauthClientIdle      = 90 * 24 * time.Hour
)

type oauthRequest struct {
	id, clientID, clientName string
	redirectURI, state       string
	challenge                string
	created                  time.Time
}

type oauthCode struct {
	clientID, redirectURI, challenge string
	userID, ws                       string
	readOnly                         bool
	keyName                          string
	created                          time.Time
	used                             bool
	grantID                          string // the grant it was exchanged for
}

// oauthPending holds what lives only minutes, in memory: consent requests
// (by id) and authorization codes (by hash).
type oauthPending struct {
	mu        sync.Mutex
	reqs      map[string]*oauthRequest
	codes     map[string]*oauthCode
	lastPurge time.Time
}

// purgeStored forgets expired grants and unused clients, at most once an hour.
func (s *Server) purgeStored(r *http.Request) {
	s.oauth.mu.Lock()
	due := time.Since(s.oauth.lastPurge) > time.Hour
	if due {
		s.oauth.lastPurge = time.Now()
	}
	s.oauth.mu.Unlock()
	if due {
		if err := s.Store.PurgeOAuth(r.Context(), oauthClientNeverUsed, oauthClientIdle); err != nil {
			s.Log.Warn("purge MCP sign-in data", "error", err)
		}
	}
}

func (p *oauthPending) clean(now time.Time) {
	for k, r := range p.reqs {
		if now.Sub(r.created) > oauthRequestTTL {
			delete(p.reqs, k)
		}
	}
	// Used codes are kept a while longer, so a second use is recognised
	// and revokes what the first one got.
	for k, c := range p.codes {
		if now.Sub(c.created) > oauthRequestTTL {
			delete(p.codes, k)
		}
	}
}

// oauthMaxClients caps the registered clients stored (a variable for tests).
var oauthMaxClients = 1000

// --- addresses ----------------------------------------------------------------

// publicOrigin is the address agents reach this server at: the panel's own
// domain (public_host) when it has one, otherwise the scheme and host of the request (the host is
// checked to be only a name and a port; answers carrying it are no-store).
func (s *Server) publicOrigin(r *http.Request) string {
	if host := s.panelHost(); host != "" {
		return "https://" + host
	}
	scheme := "http"
	if s.secureRequest(r) {
		scheme = "https"
	}
	host := strings.ToLower(r.Host)
	if u, err := url.Parse("http://" + host); err != nil || u.Host != host || u.User != nil || u.Path != "" || host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func (s *Server) mcpResource(r *http.Request) string { return s.publicOrigin(r) + "/mcp" }

// sameResource compares two absolute addresses as RFC 8707 resources: the
// scheme and host without case, a default port written or not.
func sameResource(a, b string) bool {
	norm := func(v string) string {
		u, err := url.Parse(v)
		if err != nil || u.Fragment != "" || u.User != nil {
			return "\x00" + v
		}
		host := strings.ToLower(u.Hostname())
		port := u.Port()
		if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
			port = ""
		}
		if port != "" {
			host = net.JoinHostPort(host, port)
		} else if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return strings.ToLower(u.Scheme) + "://" + host + u.EscapedPath() + "?" + u.RawQuery
	}
	return norm(a) == norm(b)
}

// isLoopback reports whether u is an http address on this machine
// (127.0.0.1, [::1] or localhost), where native apps listen for the answer.
func isLoopback(u *url.URL) bool {
	if u.Scheme != "http" {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// checkRedirect accepts the redirect addresses agents may register: http on
// loopback (any port) or https; no fragment, no user info, nothing else.
func checkRedirect(raw string) (*url.URL, bool) {
	if raw == "" || len(raw) > 2000 || strings.ContainsAny(raw, "#\\ \t\r\n") {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return nil, false
	}
	if u.Scheme == "https" || isLoopback(u) {
		return u, true
	}
	return nil, false
}

// redirectMatches compares the redirect address of a request with one the
// client registered: exactly, except that on loopback the port may differ
// (RFC 8252 7.3: a native app takes whatever port is free at the time).
func redirectMatches(registered, given string) bool {
	if registered == given {
		return true
	}
	g, ok := checkRedirect(given)
	if !ok {
		return false
	}
	reg, err := url.Parse(registered)
	if err != nil || !isLoopback(reg) || !isLoopback(g) {
		return false
	}
	return reg.Hostname() == g.Hostname() && reg.EscapedPath() == g.EscapedPath() && reg.RawQuery == g.RawQuery
}

// withParams adds query parameters to a redirect address.
func withParams(raw string, kv ...string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// cleanClientName keeps a short printable name, as the client gave it.
func cleanClientName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.Join(strings.Fields(s), " "))
	if len([]rune(s)) > 60 {
		s = strings.TrimSpace(string([]rune(s)[:60]))
	}
	if s == "" {
		s = "AI agent"
	}
	return s
}

// validVerifier: RFC 7636 code verifiers and challenges are 43 to 128
// unreserved characters.
func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, c := range v {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~') {
			return false
		}
	}
	return true
}

func pkceMatches(verifier, challenge string) bool {
	if !validVerifier(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// --- metadata -----------------------------------------------------------------

func (s *Server) metadataHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	// Public facts, which browser-based clients may read too.
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

// protectedResourceMetadata (RFC 9728) tells an agent who signs it in to /mcp.
func (s *Server) protectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	if !s.MCP {
		writeError(w, http.StatusNotFound, "not_found", "the MCP endpoint is turned off (mcp.enabled)")
		return
	}
	s.metadataHeaders(w)
	origin := s.publicOrigin(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 origin + "/mcp",
		"authorization_servers":    []string{origin},
		"scopes_supported":         []string{"mcp"},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "capivaraflow",
	})
}

// authorizationServerMetadata (RFC 8414) lists the sign-in endpoints.
func (s *Server) authorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	if !s.MCP {
		writeError(w, http.StatusNotFound, "not_found", "the MCP endpoint is turned off (mcp.enabled)")
		return
	}
	s.metadataHeaders(w)
	origin := s.publicOrigin(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         origin,
		"authorization_endpoint":                         origin + "/oauth/authorize",
		"token_endpoint":                                 origin + "/oauth/token",
		"registration_endpoint":                          origin + "/oauth/register",
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               []string{"mcp"},
		"authorization_response_iss_parameter_supported": true,
	})
}

// mcpChallenge is the WWW-Authenticate header of a 401 from /mcp: where to
// learn how to sign in.
func (s *Server) mcpChallenge(r *http.Request, invalid bool) string {
	v := `Bearer resource_metadata="` + s.publicOrigin(r) + `/.well-known/oauth-protected-resource", scope="mcp"`
	if invalid {
		v += `, error="invalid_token"`
	}
	return v
}

// --- registration (RFC 7591) ----------------------------------------------------

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	if !s.MCP {
		writeError(w, http.StatusNotFound, "not_found", "the MCP endpoint is turned off (mcp.enabled)")
		return
	}
	if !s.oauthReg.allow(clientIP(r)) {
		oauthError(w, http.StatusTooManyRequests, "rate_limited", "too many registrations; wait a minute")
		return
	}
	if !jsonBody(r) {
		oauthError(w, http.StatusUnsupportedMediaType, "invalid_client_metadata", "send the client metadata as JSON")
		return
	}
	var in struct {
		RedirectURIs            []string `json:"redirect_uris"`
		ClientName              string   `json:"client_name"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
		GrantTypes              []string `json:"grant_types"`
		ResponseTypes           []string `json:"response_types"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body is not valid JSON")
		return
	}
	if m := in.TokenEndpointAuthMethod; m != "" && m != "none" {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "only public clients: token_endpoint_auth_method none")
		return
	}
	for _, g := range in.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "grant_types: authorization_code and refresh_token only")
			return
		}
	}
	for _, t := range in.ResponseTypes {
		if t != "code" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "response_types: code only")
			return
		}
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "give one to ten redirect_uris")
		return
	}
	for _, u := range in.RedirectURIs {
		if _, ok := checkRedirect(u); !ok {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must be http://127.0.0.1, http://[::1] or http://localhost (any port), or https")
			return
		}
	}
	ctx := r.Context()
	s.purgeStored(r)
	n, err := s.Store.CountOAuthClients(ctx)
	if err == nil && n >= oauthMaxClients {
		_ = s.Store.PurgeOAuth(ctx, oauthClientNeverUsed, oauthClientIdle)
		n, err = s.Store.CountOAuthClients(ctx)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n >= oauthMaxClients {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "too many registered clients; try again later")
		return
	}
	c, err := s.Store.CreateOAuthClient(ctx, cleanClientName(in.ClientName), in.RedirectURIs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// --- authorization ----------------------------------------------------------------

// oauthAuthorize checks an authorization request and sends the browser to
// the consent page. Until the client and its redirect address are known to
// be right, errors are shown on capivaraflow's own page and never sent to
// the address given (no open redirect); after that, they go back to the
// client as RFC 6749 says.
func (s *Server) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	page := func(code string) { http.Redirect(w, r, "/oauth-consent?error="+code, http.StatusFound) }
	if !s.MCP {
		page("disabled")
		return
	}
	if !s.oauthAuth.allow(clientIP(r)) {
		page("rate_limited")
		return
	}
	q := r.URL.Query()
	clientID := q.Get("client_id")
	if clientID == "" || len(clientID) > 64 {
		page("invalid_client")
		return
	}
	c, err := s.Store.OAuthClient(r.Context(), clientID)
	if err != nil {
		page("invalid_client")
		return
	}
	redirect := q.Get("redirect_uri")
	if redirect == "" && len(c.RedirectURIs) == 1 {
		redirect = c.RedirectURIs[0]
	}
	matched := false
	for _, reg := range c.RedirectURIs {
		if redirectMatches(reg, redirect) {
			matched = true
			break
		}
	}
	if !matched {
		page("invalid_redirect_uri")
		return
	}
	// From here on the redirect address is the client's own.
	state := q.Get("state")
	back := func(code, desc string) {
		http.Redirect(w, r, withParams(redirect, "error", code, "error_description", desc, "state", state, "iss", s.publicOrigin(r)), http.StatusFound)
	}
	switch {
	case q.Get("response_type") != "code":
		back("unsupported_response_type", "response_type must be code")
	case state == "" || len(state) > 1024:
		back("invalid_request", "state is required (at most 1024 characters)")
	case q.Get("code_challenge_method") != "S256" || !validVerifier(q.Get("code_challenge")):
		back("invalid_request", "PKCE is required: code_challenge with code_challenge_method S256")
	case q.Get("resource") != "" && !sameResource(q.Get("resource"), s.mcpResource(r)):
		back("invalid_target", "resource must be "+s.mcpResource(r))
	default:
		id, err := randomHex(16)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		req := &oauthRequest{id: id, clientID: c.ID, clientName: c.Name, redirectURI: redirect, state: state,
			challenge: q.Get("code_challenge"), created: time.Now()}
		s.oauth.mu.Lock()
		s.oauth.clean(time.Now())
		if len(s.oauth.reqs) >= oauthMaxPending {
			s.oauth.mu.Unlock()
			back("temporarily_unavailable", "too many sign-ins waiting; try again in a few minutes")
			return
		}
		s.oauth.reqs[id] = req
		s.oauth.mu.Unlock()
		_ = s.Store.TouchOAuthClient(r.Context(), c.ID)
		http.Redirect(w, r, "/oauth-consent?request="+id, http.StatusFound)
	}
}

func (s *Server) pendingOAuth(id string) *oauthRequest {
	s.oauth.clean(time.Now())
	return s.oauth.reqs[id]
}

// getOAuthRequest shows a waiting request to the person about to answer it.
func (s *Server) getOAuthRequest(w http.ResponseWriter, r *http.Request) {
	s.oauth.mu.Lock()
	req := s.pendingOAuth(chi.URLParam(r, "id"))
	s.oauth.mu.Unlock()
	if req == nil {
		writeError(w, http.StatusNotFound, "not_found", "no sign-in request with this id is waiting (it lasts 10 minutes)")
		return
	}
	u, _ := url.Parse(req.redirectURI)
	writeJSON(w, http.StatusOK, map[string]any{
		"clientName":   req.clientName,
		"redirectUri":  req.redirectURI,
		"redirectHost": u.Host,
		"loopback":     isLoopback(u),
		"expiresAt":    req.created.Add(oauthRequestTTL).UTC(),
	})
}

// answerOAuthRequest allows (an authorization code for the chosen workspace)
// or refuses a request, and returns where the browser goes next. Every
// request needs its own answer: nothing is approved on its own, not even
// for a client allowed before.
func (s *Server) answerOAuthRequest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve   bool   `json:"approve"`
		Workspace string `json:"workspace"`
		ReadOnly  bool   `json:"readOnly"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := userFrom(r)
	_, memberErr := s.Store.MemberRole(r.Context(), in.Workspace, u.ID)
	if in.Approve && memberErr != nil {
		s.fail(w, r, domain.Invalid("workspace", "choose one of your workspaces"))
		return
	}
	auditWS := ""
	if memberErr == nil {
		auditWS = in.Workspace // where the answer shows in the activity log
	}
	s.oauth.mu.Lock()
	req := s.pendingOAuth(chi.URLParam(r, "id"))
	if req == nil {
		s.oauth.mu.Unlock()
		writeError(w, http.StatusNotFound, "not_found", "no sign-in request with this id is waiting (it lasts 10 minutes)")
		return
	}
	delete(s.oauth.reqs, req.id) // one answer per request
	iss := s.publicOrigin(r)
	ru, _ := url.Parse(req.redirectURI)
	details := map[string]any{"client": req.clientName, "clientId": req.clientID, "redirectHost": ru.Host}
	if !in.Approve {
		s.oauth.mu.Unlock()
		s.auditEvent(r, domain.AuditEvent{WorkspaceID: auditWS, Action: "oauth.deny", Target: req.clientID, TargetName: req.clientName, Details: details})
		writeJSON(w, http.StatusOK, map[string]any{"status": "denied",
			"redirect": withParams(req.redirectURI, "error", "access_denied", "error_description", "the person refused", "state", req.state, "iss", iss)})
		return
	}
	code, err := randomHex(32)
	if err != nil {
		s.oauth.mu.Unlock()
		s.fail(w, r, err)
		return
	}
	if len(s.oauth.codes) >= oauthMaxPending {
		s.oauth.mu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "busy", "too many sign-ins at once; try again in a minute")
		return
	}
	s.oauth.codes[auth.HashToken(code)] = &oauthCode{clientID: req.clientID, redirectURI: req.redirectURI, challenge: req.challenge,
		userID: u.ID, ws: in.Workspace, readOnly: in.ReadOnly, keyName: req.clientName + " (MCP sign-in)", created: time.Now()}
	s.oauth.mu.Unlock()
	details["readOnly"] = in.ReadOnly
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: in.Workspace, Action: "oauth.approve", Target: req.clientID, TargetName: req.clientName, Details: details})
	writeJSON(w, http.StatusOK, map[string]any{"status": "approved",
		"redirect": withParams(req.redirectURI, "code", code, "state", req.state, "iss", iss)})
}

// --- token ------------------------------------------------------------------------

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	if !s.MCP {
		oauthError(w, http.StatusNotFound, "invalid_request", "the MCP endpoint is turned off (mcp.enabled)")
		return
	}
	if !s.oauthTok.allow(clientIP(r)) {
		oauthError(w, http.StatusTooManyRequests, "slow_down", "too many token requests; wait a minute")
		return
	}
	if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/x-www-form-urlencoded" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the request form-encoded")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the form could not be read")
		return
	}
	f := r.PostForm
	s.purgeStored(r)
	if res := f.Get("resource"); res != "" && !sameResource(res, s.mcpResource(r)) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "resource must be "+s.mcpResource(r))
		return
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, f)
	case "refresh_token":
		s.refreshGrant(w, r, f)
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type: authorization_code or refresh_token")
	}
}

// newAccess makes a new secret for a key of MCP sign-in.
func newAccess(name string) (token string, k store.NewKey, err error) {
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		return "", k, err
	}
	return token, store.NewKey{Name: name, Prefix: token[:10], Hash: hash, ExpiresAt: time.Now().Add(oauthAccessTTL)}, nil
}

// Refresh tokens carry the id of their grant, so a second use of an old
// one is recognised and revokes the grant: lfr_<grant>.<secret>.
func newRefresh(grantID string) (token, hash string, err error) {
	sec, err := randomHex(32)
	if err != nil {
		return "", "", err
	}
	token = "lfr_" + grantID + "." + sec
	return token, auth.HashToken(token), nil
}

func writeTokens(w http.ResponseWriter, access, refresh string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer",
		"expires_in": int(oauthAccessTTL.Seconds()), "refresh_token": refresh, "scope": "mcp"})
}

func (s *Server) exchangeCode(w http.ResponseWriter, r *http.Request, f url.Values) {
	h := auth.HashToken(f.Get("code"))
	s.oauth.mu.Lock()
	s.oauth.clean(time.Now())
	c := s.oauth.codes[h]
	if c == nil {
		s.oauth.mu.Unlock()
		oauthError(w, http.StatusBadRequest, "invalid_grant", "unknown or expired code")
		return
	}
	if c.used {
		// A code used twice was stolen or replayed: what it gave is revoked.
		grant := c.grantID
		s.oauth.mu.Unlock()
		if grant != "" {
			s.revokeGrant(r, grant, "code_reuse")
		}
		oauthError(w, http.StatusBadRequest, "invalid_grant", "this code was already used")
		return
	}
	// The code is spent by this attempt, right or wrong: whoever holds a
	// stolen code gets one try.
	c.used = true
	ok := time.Since(c.created) <= oauthCodeTTL && c.clientID == f.Get("client_id") && c.redirectURI == f.Get("redirect_uri") &&
		pkceMatches(f.Get("code_verifier"), c.challenge)
	grantID := domain.NewID()
	if ok {
		c.grantID = grantID
	}
	code := *c
	s.oauth.mu.Unlock()
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the code, client_id, redirect_uri or code_verifier does not match, or the code expired")
		return
	}
	ctx := r.Context()
	if _, err := s.Store.MemberRole(ctx, code.ws, code.userID); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the account can no longer use that workspace")
		return
	}
	access, key, err := newAccess(code.keyName)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	refresh, refreshHash, err := newRefresh(grantID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	k, err := s.Store.CreateOAuthGrant(ctx, key, store.OAuthGrant{ID: grantID, ClientID: code.clientID, UserID: code.userID,
		WorkspaceID: code.ws, RefreshHash: refreshHash, ReadOnly: code.readOnly, ExpiresAt: time.Now().Add(oauthRefreshTTL)})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_ = s.Store.TouchOAuthClient(ctx, code.clientID)
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: code.ws, UserID: code.userID, Via: "mcp", Action: "apikey.create", Target: k.ID, TargetName: k.Name,
		Details: map[string]any{"scopes": k.Scopes, "readOnly": k.ReadOnly, "via": "MCP sign-in", "clientId": code.clientID}})
	writeTokens(w, access, refresh)
}

func (s *Server) refreshGrant(w http.ResponseWriter, r *http.Request, f url.Values) {
	ctx := r.Context()
	rt := f.Get("refresh_token")
	rest, ok := strings.CutPrefix(rt, "lfr_")
	grantID, _, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 || len(grantID) > 64 {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "unknown refresh token")
		return
	}
	g, err := s.Store.OAuthGrant(ctx, grantID)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "unknown refresh token")
		return
	}
	if g.ClientID != f.Get("client_id") {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token belongs to another client")
		return
	}
	given := auth.HashToken(rt)
	if subtle.ConstantTimeCompare([]byte(given), []byte(g.RefreshHash)) != 1 {
		// An older refresh token of this grant: it leaked, or the client is
		// replaying it. Both ends lose access; the person signs in again.
		s.revokeGrant(r, g.ID, "refresh_reuse")
		oauthError(w, http.StatusBadRequest, "invalid_grant", "this refresh token was already used; the sign-in was revoked")
		return
	}
	if time.Now().After(g.ExpiresAt) {
		s.revokeGrant(r, g.ID, "expired")
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token expired; sign in again")
		return
	}
	if u, err := s.Store.UserByID(ctx, g.UserID); err != nil || u.Disabled() {
		s.revokeGrant(r, g.ID, "account")
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the account cannot sign in")
		return
	}
	if _, err := s.Store.MemberRole(ctx, g.WorkspaceID, g.UserID); err != nil {
		s.revokeGrant(r, g.ID, "workspace")
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the account can no longer use that workspace")
		return
	}
	access, key, err := newAccess("")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	refresh, refreshHash, err := newRefresh(g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	k, err := s.Store.RotateOAuthGrant(ctx, g.ID, g.RefreshHash, refreshHash, key, time.Now().Add(oauthRefreshTTL))
	switch {
	case errors.Is(err, store.ErrStaleRefresh):
		s.revokeGrant(r, g.ID, "refresh_reuse") // used twice at once
		oauthError(w, http.StatusBadRequest, "invalid_grant", "this refresh token was already used; the sign-in was revoked")
		return
	case errors.Is(err, domain.ErrNotFound):
		s.revokeGrant(r, g.ID, "key_revoked") // the key was deleted in Settings
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the key was revoked; sign in again")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: g.WorkspaceID, UserID: g.UserID, Via: "mcp", Action: "oauth.refresh", Target: k.ID, TargetName: k.Name,
		Details: map[string]any{"clientId": g.ClientID}})
	writeTokens(w, access, refresh)
}

// revokeGrant ends a grant and its key, and notes why.
func (s *Server) revokeGrant(r *http.Request, id, reason string) {
	g, err := s.Store.RevokeOAuthGrant(r.Context(), id)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			s.Log.Warn("revoke MCP sign-in", "error", err)
		}
		return
	}
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: g.WorkspaceID, UserID: g.UserID, Via: "mcp", Action: "oauth.revoke", Target: g.KeyID,
		Details: map[string]any{"reason": reason, "clientId": g.ClientID}})
}
