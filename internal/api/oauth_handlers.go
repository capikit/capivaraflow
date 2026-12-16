package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/oauthconn"
)

const oauthCallbackPath = "/api/v1/oauth/callback"

// oauthRedirect is this server's callback address as the person's browser
// reaches it. It comes from the caller (the panel sends its own origin) and
// must be the address the request itself arrived at, so a token is never
// sent to another site.
func oauthRedirect(r *http.Request, origin string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", domain.Invalid("origin", "give this server's address, such as https://flows.example.com")
	}
	if !strings.EqualFold(u.Host, r.Host) {
		return "", domain.Invalid("origin", "must be the address this request was sent to")
	}
	return u.Scheme + "://" + u.Host + oauthCallbackPath, nil
}

// startOAuth answers with the address to open to connect a connection to an account.
func (s *Server) startOAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin string `json:"origin"`
	}
	if !decode(w, r, &in) {
		return
	}
	redirect, err := oauthRedirect(r, in.Origin)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	u, err := s.OAuth.Start(r.Context(), wsID(r), id, userFrom(r).ID, redirect)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": u, "redirectUri": redirect})
}

// disconnectOAuth forgets the tokens of a connection.
func (s *Server) disconnectOAuth(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Credential(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.OAuth.Disconnect(r.Context(), c.WorkspaceID, c.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "credential.oauth.disconnect", Target: c.ID, TargetName: c.Name})
	w.WriteHeader(http.StatusNoContent)
}

// oauthCallback is where the outside service sends the person back. The
// state it carries is the proof: random, single use, ten minutes, and tied
// to the connection it was started for. No session is needed, so the
// address printed by the CLI works in any browser.
func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back := func(id, problem string) {
		v := url.Values{}
		if id != "" {
			v.Set("connected", id)
		}
		if problem != "" {
			v.Set("oauthError", problem)
		}
		http.Redirect(w, r, "/credentials?"+v.Encode(), http.StatusSeeOther)
	}
	if e := q.Get("error"); e != "" {
		// The person said no, or the service refused: nothing was traded.
		msg := e
		if d := q.Get("error_description"); d != "" {
			msg += ": " + d
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		back("", msg)
		return
	}
	done, err := s.OAuth.Finish(r.Context(), q.Get("state"), q.Get("code"))
	if err != nil {
		if !errors.Is(err, oauthconn.ErrState) {
			s.Log.Warn("oauth authorization failed", "credential", done.Credential, "err", err)
		}
		back("", err.Error())
		return
	}
	_ = s.Store.Audit(r.Context(), domain.AuditEvent{WorkspaceID: done.Workspace, UserID: done.User, Actor: domain.ActorUser,
		Action: "credential.oauth.connect", Target: done.Credential, Via: "ui", IP: clientIP(r)})
	back(done.Credential, "")
}
