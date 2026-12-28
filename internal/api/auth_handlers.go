package api

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

const sessionTTL = 30 * 24 * time.Hour

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.CountUsers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"needed": n == 0, "version": s.Version,
		"legal": map[string]string{"operator": s.LegalOperator, "contact": s.LegalContact}})
}

// setupPage serves the setup screen only while no account exists; after
// that it redirects to sign-in, so the form is never sent.
func (s *Server) setupPage(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.CountUsers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if n > 0 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.SPA.ServeHTTP(w, r)
}

type credentialsInput struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Workspace string `json:"workspace"`
	Locale    string `json:"locale"`
}

// hashPasswordFunc is the password hasher; tests replace it to count calls.
var hashPasswordFunc = auth.HashPassword

// hashPassword hashes a new password under the same semaphore as sign-in
// checks: argon2id takes memory on purpose, so only a few run at once.
func (s *Server) hashPassword(ctx context.Context, pw string) (string, error) {
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return hashPasswordFunc(pw)
}

// checkPassword compares a password with a stored hash under the hashing
// semaphore.
func (s *Server) checkPassword(ctx context.Context, hash, pw string) bool {
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
	case <-ctx.Done():
		return false
	}
	return auth.CheckPassword(hash, pw)
}

// validateAccount checks a new account's fields; the password's length is
// capped (auth.MaxPasswordBytes) before anything hashes it.
func validateAccount(in credentialsInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return domain.Invalid("name", "required")
	}
	if _, err := mail.ParseAddress(in.Email); err != nil {
		return domain.Invalid("email", "invalid e-mail address")
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return domain.Invalid("password", err.Error())
	}
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in credentialsInput
	if !decode(w, r, &in) {
		return
	}
	// Setup is done once: refuse before the costly hash, so a flood of
	// anonymous requests costs nothing. Bootstrap checks again for a race.
	if n, err := s.Store.CountUsers(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	} else if n > 0 {
		writeError(w, http.StatusConflict, "already_setup", "setup was already completed; sign in instead")
		return
	}
	if err := validateAccount(in); err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := s.hashPassword(r.Context(), in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Workspace == "" {
		in.Workspace = "My workspace"
	}
	u := &domain.User{Name: strings.TrimSpace(in.Name), Email: in.Email, PasswordHash: hash, Locale: in.Locale}
	if _, err := s.Store.Bootstrap(r.Context(), u, in.Workspace); err != nil {
		if err == domain.ErrConflict {
			writeError(w, http.StatusConflict, "already_setup", "setup was already completed; sign in instead")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r, u.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID string) {
	token, hash, err := auth.NewToken("")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	exp := time.Now().Add(sessionTTL)
	if err := s.Store.CreateSession(r.Context(), hash, userID, r.UserAgent(), exp); err != nil {
		s.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", Expires: exp, HttpOnly: true,
		Secure: s.secureRequest(r), SameSite: http.SameSiteLaxMode})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in credentialsInput
	if !decode(w, r, &in) {
		return
	}
	// Guessing passwords is slowed down per address and per account, and
	// only a few password checks run at once: each takes memory on purpose,
	// so a flood of them would otherwise exhaust the server.
	ip, mail := clientIP(r), strings.ToLower(strings.TrimSpace(in.Email))
	if len(mail) > 320 || len(in.Password) > 1024 {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "wrong e-mail or password")
		return
	}
	if !s.loginIP.allow(ip) || !s.loginUser.allow(mail) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; wait a minute and try again")
		return
	}
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
	case <-r.Context().Done():
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), in.Email)
	if err != nil || !auth.CheckPassword(u.PasswordHash, in.Password) {
		// Same answer and similar timing whether the user exists or not.
		if err != nil {
			auth.CheckPassword("$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g", in.Password)
		}
		if err == nil {
			_ = s.Store.Audit(r.Context(), domain.AuditEvent{UserID: u.ID, Actor: domain.ActorUser, Action: "auth.login.failed", Target: u.Email, IP: ip, Via: "ui"})
		}
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "wrong e-mail or password")
		return
	}
	if u.Disabled() {
		// Said only to who knows the password, so it tells nobody else that
		// the account exists.
		_ = s.Store.Audit(r.Context(), domain.AuditEvent{UserID: u.ID, Actor: domain.ActorUser, Action: "auth.login.disabled", Target: u.Email, IP: ip, Via: "ui"})
		writeError(w, http.StatusForbidden, "account_disabled", "this account was disabled; ask an administrator of this server")
		return
	}
	s.startSession(w, r, u.ID)
	_ = s.Store.TouchLogin(r.Context(), u.ID)
	_ = s.Store.Audit(r.Context(), domain.AuditEvent{UserID: u.ID, Actor: domain.ActorUser, Action: "auth.login", Target: u.Email, IP: clientIP(r), Via: "ui"})
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.Store.DeleteSession(r.Context(), auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secureRequest(r), SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	wss, err := s.workspacesOf(r.Context(), u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"user": u, "workspaces": wss}
	if s.Paused {
		out["paused"] = true
	}
	writeJSON(w, http.StatusOK, out)
}

// workspacesOf lists the workspaces a user is a member of and, for an
// instance administrator, capivaraflow's own workspace last.
func (s *Server) workspacesOf(ctx context.Context, u domain.User) ([]domain.WorkspaceWithRole, error) {
	wss, err := s.Store.UserWorkspaces(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if u.IsAdmin {
		if sys, err := s.Store.SystemWorkspace(ctx); err == nil {
			wss = append(wss, domain.WorkspaceWithRole{Workspace: sys, Role: domain.RoleOwner})
		}
	}
	return wss, nil
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name            *string `json:"name"`
		Locale          *string `json:"locale"`
		Welcomed        *bool   `json:"welcomed"`
		CurrentPassword string  `json:"currentPassword"`
		NewPassword     string  `json:"newPassword"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := userFrom(r)
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Locale != nil {
		u.Locale = *in.Locale
	}
	if in.Welcomed != nil {
		u.Welcomed = *in.Welcomed
	}
	if in.NewPassword != "" {
		if err := auth.ValidatePassword(in.NewPassword); err != nil {
			s.fail(w, r, domain.Invalid("newPassword", err.Error()))
			return
		}
		// Guessing the current password with a stolen session is slowed
		// down like signing in: the same per-account limit, by user id.
		if !s.loginUser.allow("me|" + u.ID) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many password attempts; wait a minute and try again")
			return
		}
		if len(in.CurrentPassword) > 1024 || !s.checkPassword(r.Context(), u.PasswordHash, in.CurrentPassword) {
			s.fail(w, r, domain.Invalid("currentPassword", "wrong password"))
			return
		}
		h, err := s.hashPassword(r.Context(), in.NewPassword)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		u.PasswordHash = h
	}
	if err := s.Store.UpdateUser(r.Context(), u); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.NewPassword != "" {
		// Whoever else holds a session of this account is signed out.
		keep := ""
		if c, err := r.Cookie(sessionCookie); err == nil {
			keep = auth.HashToken(c.Value)
		}
		if err := s.Store.DeleteOtherSessions(r.Context(), u.ID, keep); err != nil {
			s.Log.Warn("sessions were not ended after a password change", "error", err)
		}
		s.auditEvent(r, domain.AuditEvent{Action: "auth.password", Target: u.Email})
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.Store.ListAPIKeys(r.Context(), userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string   `json:"name"`
		Scopes   []string `json:"scopes"`
		ReadOnly bool     `json:"readOnly"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		s.fail(w, r, domain.Invalid("name", "required"))
		return
	}
	if len(in.Scopes) == 0 {
		in.Scopes = []string{"api"}
	}
	seen := map[string]bool{}
	var scopes []string
	for _, sc := range in.Scopes {
		if sc != "api" && sc != "mcp" {
			s.fail(w, r, domain.Invalid("scopes", "use api and/or mcp"))
			return
		}
		if !seen[sc] {
			seen[sc] = true
			scopes = append(scopes, sc)
		}
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	k, err := s.Store.CreateAPIKey(r.Context(), userFrom(r).ID, in.Name, token[:10], hash, scopes, in.ReadOnly)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "apikey.create", Target: k.ID, TargetName: k.Name,
		Details: map[string]any{"scopes": k.Scopes, "readOnly": k.ReadOnly}})
	writeJSON(w, http.StatusCreated, map[string]any{"key": k, "token": token})
}

func (s *Server) deleteAPIKey(w http.ResponseWriter, r *http.Request) {
	k, err := s.Store.APIKeyOf(r.Context(), userFrom(r).ID, chi.URLParam(r, "id"))
	if errors.Is(err, domain.ErrNotFound) {
		w.WriteHeader(http.StatusNoContent) // already gone
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Revoking a key of MCP sign-in ends its grant too: the agent cannot
	// renew it with its refresh token.
	if err := s.Store.DeleteAPIKey(r.Context(), userFrom(r).ID, k.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: k.WorkspaceID, Action: "apikey.delete", Target: k.ID, TargetName: k.Name,
		Details: map[string]any{"scopes": k.Scopes, "signIn": k.SignIn}})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server can list users")
		return
	}
	us, err := s.Store.ListUsers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, us)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server can create users")
		return
	}
	var in credentialsInput
	if !decode(w, r, &in) {
		return
	}
	if err := validateAccount(in); err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := s.hashPassword(r.Context(), in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	u := &domain.User{Name: in.Name, Email: in.Email, PasswordHash: hash, Locale: in.Locale}
	if err := s.Store.CreateUser(r.Context(), u); err != nil {
		s.fail(w, r, err)
		return
	}
	_, _ = s.Store.CreateWorkspace(r.Context(), u.Name+"'s workspace", u.ID)
	writeJSON(w, http.StatusCreated, u)
}

// --- workspaces & members -------------------------------------------------

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	wss, err := s.workspacesOf(r.Context(), userFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	reached := wss[:0:0]
	for _, ws := range wss {
		if keyReaches(r, ws.ID) {
			reached = append(reached, ws)
		}
	}
	writeJSON(w, http.StatusOK, reached)
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		s.fail(w, r, domain.Invalid("name", "required"))
		return
	}
	ws, err := s.Store.CreateWorkspace(r.Context(), strings.TrimSpace(in.Name), userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, domain.WorkspaceWithRole{Workspace: ws, Role: domain.RoleOwner})
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Store.ListMembers(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string      `json:"email"`
		Role  domain.Role `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if wsID(r) == domain.SystemWorkspaceID {
		s.fail(w, r, domain.Invalid("email", "the system workspace has no members: every administrator of the server manages it"))
		return
	}
	if !in.Role.Valid() || in.Role == domain.RoleOwner {
		s.fail(w, r, domain.Invalid("role", "choose admin, editor or viewer"))
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), in.Email)
	if err != nil {
		s.fail(w, r, domain.Invalid("email", "no user with this e-mail; ask an administrator to create the account first"))
		return
	}
	if err := s.Store.UpsertMember(r.Context(), wsID(r), u.ID, in.Role); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "member.add", u.Email, map[string]any{"role": in.Role})
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role domain.Role `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !in.Role.Valid() || in.Role == domain.RoleOwner {
		s.fail(w, r, domain.Invalid("role", "choose admin, editor or viewer"))
		return
	}
	target := chi.URLParam(r, "userId")
	cur, err := s.Store.MemberRole(r.Context(), wsID(r), target)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if cur == domain.RoleOwner {
		s.fail(w, r, domain.Invalid("role", "the owner's role cannot be changed"))
		return
	}
	if err := s.Store.UpsertMember(r.Context(), wsID(r), target, in.Role); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "member.role", target, map[string]any{"role": in.Role})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	target := chi.URLParam(r, "userId")
	if cur, err := s.Store.MemberRole(r.Context(), wsID(r), target); err == nil && cur == domain.RoleOwner {
		s.fail(w, r, domain.Invalid("userId", "the owner cannot be removed"))
		return
	}
	if err := s.Store.RemoveMember(r.Context(), wsID(r), target); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "member.remove", target, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	s.writeAudit(w, r, domain.AuditQuery{WorkspaceID: wsID(r), ProjectID: r.URL.Query().Get("projectId")})
}
