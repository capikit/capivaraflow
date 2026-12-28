package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// Invites: an instance administrator makes a link, hands it over however
// they like (no e-mail is sent), and whoever opens it creates their own
// account with a workspace of their own. The link works once.

const inviteMaxDays = 30

func (s *Server) listInvites(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage invites")
		return
	}
	list, err := s.Store.Invites(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// createInvite answers with the token, the only time it is ever shown.
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage invites")
		return
	}
	var in struct {
		Label string `json:"label"`
		Days  int    `json:"days"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	if in.Label == "" || len(in.Label) > 200 {
		s.fail(w, r, domain.Invalid("label", "say who the invite is for (up to 200 characters)"))
		return
	}
	if in.Days == 0 {
		in.Days = 7
	}
	if in.Days < 1 || in.Days > inviteMaxDays {
		s.fail(w, r, domain.Invalid("days", "an invite lasts from 1 to 30 days"))
		return
	}
	token, hash, err := auth.NewToken("inv_")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	inv, err := s.Store.CreateInvite(r.Context(), hash, in.Label, userFrom(r).ID, time.Now().Add(time.Duration(in.Days)*24*time.Hour))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditServer(r, domain.AuditEvent{Action: "invite.create", Target: inv.ID, TargetName: inv.Label, Details: map[string]any{"days": in.Days}})
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv, "token": token, "path": "/invite/" + token})
}

func (s *Server) deleteInvite(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage invites")
		return
	}
	inv, err := s.Store.DeleteInvite(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditServer(r, domain.AuditEvent{Action: "invite.delete", Target: inv.ID, TargetName: inv.Label})
	w.WriteHeader(http.StatusNoContent)
}

// openInvite tells the invite page whether the link still works. It says
// the same for a link that never existed, was used or expired.
func (s *Server) openInvite(w http.ResponseWriter, r *http.Request) {
	if !s.cliLimiter.allow("invite|" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; wait a minute")
		return
	}
	inv, err := s.Store.InviteByToken(r.Context(), auth.HashToken(chi.URLParam(r, "token")))
	if err != nil || !inv.Open(time.Now()) {
		writeError(w, http.StatusNotFound, "invite_closed", "this invite is no longer valid; ask for a new one")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"label": inv.Label, "expiresAt": inv.ExpiresAt})
}

// acceptInvite creates the account and signs it in.
func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) {
	if !s.cliLimiter.allow("invite|" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; wait a minute")
		return
	}
	if r.Header.Get("X-Requested-With") != "capivaraflow" {
		writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With header")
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
	// The link is checked before the costly hash; AcceptInvite checks it
	// again in its transaction.
	if inv, err := s.Store.InviteByToken(r.Context(), auth.HashToken(chi.URLParam(r, "token"))); err != nil || !inv.Open(time.Now()) {
		writeError(w, http.StatusNotFound, "invite_closed", "this invite is no longer valid; ask for a new one")
		return
	}
	hash, err := s.hashPassword(r.Context(), in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	u := &domain.User{Name: strings.TrimSpace(in.Name), Email: in.Email, PasswordHash: hash, Locale: in.Locale}
	err = s.Store.AcceptInvite(r.Context(), auth.HashToken(chi.URLParam(r, "token")), u, in.Workspace)
	if err == domain.ErrNotFound {
		writeError(w, http.StatusNotFound, "invite_closed", "this invite is no longer valid; ask for a new one")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditServer(r, domain.AuditEvent{UserID: u.ID, Action: "invite.accept", Target: u.ID, TargetName: u.Email})
	s.startSession(w, r, u.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}
