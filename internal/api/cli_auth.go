package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// Signing in a terminal through the browser (capi auth login URL), like
// gh auth login: the terminal asks for a request with a short code and a
// secret only it knows, a person signed in to the panel sees the code and
// authorizes it, and the terminal collects a new API key with its secret.
// The key reaches only the terminal; the page never sees it.

const cliAuthTTL = 10 * time.Minute

type cliRequest struct {
	code     string
	secret   string
	name     string // the terminal's machine, as it says
	ip       string
	created  time.Time
	denied   bool
	token    string // the new key, until the terminal collects it
	ws       string
	userName string
}

type cliRequests struct {
	mu   sync.Mutex
	byID map[string]*cliRequest // by code
}

func (c *cliRequests) clean(now time.Time) {
	for k, r := range c.byID {
		if now.Sub(r.created) > cliAuthTTL {
			delete(c.byID, k)
		}
	}
}

// Codes avoid letters and digits that look alike.
const codeAlphabet = "BCDFGHJKLMNPQRSTVWXZ23456789"

func newCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b[:4]) + "-" + string(b[4:]), nil
}

func normCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// cleanName keeps a short printable machine name.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(s))
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	if s == "" {
		s = "a terminal"
	}
	return s
}

// startCLIAuth begins a request (public: the terminal has no key yet).
func (s *Server) startCLIAuth(w http.ResponseWriter, r *http.Request) {
	if !s.cliLimiter.allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in requests; wait a minute")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	code, err := newCode()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sec := make([]byte, 32)
	if _, err := rand.Read(sec); err != nil {
		s.fail(w, r, err)
		return
	}
	req := &cliRequest{code: code, secret: hex.EncodeToString(sec), name: cleanName(in.Name), ip: clientIP(r), created: time.Now()}
	s.cli.mu.Lock()
	s.cli.clean(time.Now())
	if len(s.cli.byID) >= 200 {
		s.cli.mu.Unlock()
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in requests waiting; try again in a few minutes")
		return
	}
	s.cli.byID[code] = req
	s.cli.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"code": code, "secret": req.secret,
		"path": "/cli-login?code=" + code, "expiresIn": int(cliAuthTTL.Seconds()), "interval": 2})
}

// pollCLIAuth is how the terminal learns the answer; the key is handed out
// once, to the holder of the secret.
func (s *Server) pollCLIAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code   string `json:"code"`
		Secret string `json:"secret"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.cli.mu.Lock()
	defer s.cli.mu.Unlock()
	s.cli.clean(time.Now())
	req := s.cli.byID[normCode(in.Code)]
	if req == nil || subtle.ConstantTimeCompare([]byte(req.secret), []byte(in.Secret)) != 1 {
		writeError(w, http.StatusGone, "expired", "the sign-in request expired; run capi auth login again")
		return
	}
	switch {
	case req.denied:
		delete(s.cli.byID, req.code)
		writeJSON(w, http.StatusOK, map[string]any{"status": "denied"})
	case req.token != "":
		delete(s.cli.byID, req.code)
		writeJSON(w, http.StatusOK, map[string]any{"status": "approved", "token": req.token, "workspace": req.ws, "user": req.userName})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
	}
}

// getCLIAuth shows a request to the person about to answer it.
func (s *Server) getCLIAuth(w http.ResponseWriter, r *http.Request) {
	s.cli.mu.Lock()
	defer s.cli.mu.Unlock()
	s.cli.clean(time.Now())
	req := s.cli.byID[normCode(chi.URLParam(r, "code"))]
	if req == nil || req.denied || req.token != "" {
		writeError(w, http.StatusNotFound, "not_found", "no sign-in request with this code is waiting (it lasts 10 minutes)")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": req.code, "name": req.name, "ip": req.ip,
		"createdAt": req.created.UTC(), "expiresAt": req.created.Add(cliAuthTTL).UTC()})
}

// answerCLIAuth authorizes (a new API key of the person, for the chosen
// workspace) or refuses a request. Only a person signed in to the panel.
func (s *Server) answerCLIAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve   bool   `json:"approve"`
		Workspace string `json:"workspace"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := userFrom(r)
	code := normCode(chi.URLParam(r, "code"))
	s.cli.mu.Lock()
	s.cli.clean(time.Now())
	req := s.cli.byID[code]
	if req == nil || req.denied || req.token != "" {
		s.cli.mu.Unlock()
		writeError(w, http.StatusNotFound, "not_found", "no sign-in request with this code is waiting (it lasts 10 minutes)")
		return
	}
	if !in.Approve {
		req.denied = true
		s.cli.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "denied"})
		return
	}
	s.cli.mu.Unlock()
	if _, err := s.Store.MemberRole(r.Context(), in.Workspace, u.ID); err != nil {
		s.fail(w, r, domain.Invalid("workspace", "choose one of your workspaces"))
		return
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.cli.mu.Lock()
	if cur := s.cli.byID[code]; cur != req || req.denied || req.token != "" {
		s.cli.mu.Unlock()
		writeError(w, http.StatusConflict, "conflict", "this request was already answered")
		return
	}
	k, err := s.Store.CreateAPIKey(r.Context(), u.ID, "Terminal: "+req.name, token[:10], hash, []string{"api"}, false)
	if err != nil {
		s.cli.mu.Unlock()
		s.fail(w, r, err)
		return
	}
	req.token, req.ws, req.userName = token, in.Workspace, u.Name
	s.cli.mu.Unlock()
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: in.Workspace, Action: "apikey.create", Target: k.ID, TargetName: k.Name,
		Details: map[string]any{"scopes": k.Scopes, "via": "terminal sign-in", "terminalIp": req.ip}})
	writeJSON(w, http.StatusOK, map[string]any{"status": "approved"})
}
