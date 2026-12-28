// Package oauthconn connects a connection to an account at an outside
// service through OAuth 2 (authorization code, with PKCE): it builds the
// address the person opens to give access, trades the code that comes back
// for tokens, keeps them sealed with the connection and renews the access
// token when it is about to end. The protocol itself is golang.org/x/oauth2.
package oauthconn

import (
	"capivaraflow/internal/netguard"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Key is where a connection's values keep its tokens. A leading underscore
// keeps it out of what the API shows and what a form sends back.
const Key = "_oauth"

const (
	pendingFor = 10 * time.Minute
	// A token this close to its end is renewed before use.
	renewBefore = 2 * time.Minute
)

// Tokens is what an authorization left with a connection.
type Tokens struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	TokenType    string    `json:"tokenType,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ConnectedAt  time.Time `json:"connectedAt"`
	// Ended: the service refused to renew the access. A new sign-in clears it.
	Ended bool `json:"ended,omitempty"`
}

// Status is what may be shown about them.
type Status struct {
	Connected   bool       `json:"connected"`
	Ended       bool       `json:"ended,omitempty"` // it was connected, and somebody has to sign in again
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	Renews      bool       `json:"renews"` // it has a refresh token: no need to authorize again
	ConnectedAt *time.Time `json:"connectedAt,omitempty"`
}

// Store reads and saves connections.
type Store interface {
	Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error)
	UpdateCredential(ctx context.Context, c domain.Credential) error
}

// Vault seals a connection's values.
type Vault interface {
	EncryptJSON(ctx context.Context, ws string, val any) ([]byte, error)
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

// Service runs the authorizations of one server.
type Service struct {
	Store Store
	Vault Vault
	// Type finds a connection type (the registry).
	Type func(name string) (nodes.CredentialType, bool)
	// HTTP makes the token requests (a client through the outbound guard,
	// internal/netguard, when nil: token addresses can hold connection fields).
	HTTP *http.Client

	mu      sync.Mutex
	pending map[string]pending
	renew   map[string]*sync.Mutex
}

type pending struct {
	ws, cred, user, verifier, redirect string
	until                              time.Time
}

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return netguard.Client(30 * time.Second)
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// fill puts a connection's own values in an address ({tenant}, {shop}).
func fill(tpl string, data map[string]any) (string, error) {
	out := tpl
	for strings.Contains(out, "{") {
		i := strings.Index(out, "{")
		j := strings.Index(out[i:], "}")
		if j < 0 {
			break
		}
		name := out[i+1 : i+j]
		v := text(data[name])
		if v == "" || strings.ContainsAny(v, "/?#@ ") {
			return "", domain.Invalid(name, "fill this in before connecting the account")
		}
		out = out[:i] + v + out[i+j+1:]
	}
	return out, nil
}

func (s *Service) config(ct nodes.CredentialType, data map[string]any, redirect string) (*oauth2.Config, error) {
	o := ct.OAuth
	if o == nil {
		return nil, domain.Invalid("type", "this kind of connection does not sign in to an account")
	}
	id := text(data["clientId"])
	if id == "" {
		return nil, domain.Invalid("clientId", "save the client ID before connecting the account")
	}
	auth, err := fill(o.AuthURL, data)
	if err != nil {
		return nil, err
	}
	token, err := fill(o.TokenURL, data)
	if err != nil {
		return nil, err
	}
	style := oauth2.AuthStyleInParams
	if o.ClientAuth == "header" {
		style = oauth2.AuthStyleInHeader
	}
	return &oauth2.Config{ClientID: id, ClientSecret: text(data["clientSecret"]), RedirectURL: redirect, Scopes: o.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: token, AuthStyle: style}}, nil
}

func (s *Service) open(ctx context.Context, ws, id string) (domain.Credential, nodes.CredentialType, map[string]any, error) {
	c, err := s.Store.Credential(ctx, ws, id)
	if err != nil {
		return c, nodes.CredentialType{}, nil, err
	}
	ct, ok := s.Type(c.Type)
	if !ok {
		return c, ct, nil, domain.Invalid("type", "the module of this connection is not installed")
	}
	data := map[string]any{}
	if err := s.Vault.DecryptJSON(ctx, c.WorkspaceID, c.Data, &data); err != nil {
		return c, ct, nil, err
	}
	return c, ct, data, nil
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Start returns the address a person opens to give the connection access.
// redirect is this server's callback address, which the service must know.
func (s *Service) Start(ctx context.Context, ws, credID, userID, redirect string) (string, error) {
	_, ct, data, err := s.open(ctx, ws, credID)
	if err != nil {
		return "", err
	}
	conf, err := s.config(ct, data, redirect)
	if err != nil {
		return "", err
	}
	state, verifier := random(), oauth2.GenerateVerifier()
	s.mu.Lock()
	if s.pending == nil {
		s.pending = map[string]pending{}
	}
	now := time.Now()
	for k, p := range s.pending {
		if now.After(p.until) {
			delete(s.pending, k)
		}
	}
	s.pending[state] = pending{ws: ws, cred: credID, user: userID, verifier: verifier, redirect: redirect, until: now.Add(pendingFor)}
	s.mu.Unlock()
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	for k, v := range ct.OAuth.Params {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	return conf.AuthCodeURL(state, opts...), nil
}

// ErrState means the answer matches no authorization that is waiting: it
// was used already, took more than ten minutes, or did not start here.
var ErrState = errors.New("this authorization is no longer waiting; start it again from the connection")

// Done says which connection an answer was for.
type Done struct{ Workspace, Credential, User string }

// Finish trades the code that came back for tokens and keeps them.
func (s *Service) Finish(ctx context.Context, state, code string) (Done, error) {
	s.mu.Lock()
	p, ok := s.pending[state]
	delete(s.pending, state) // one use
	s.mu.Unlock()
	if !ok || time.Now().After(p.until) {
		return Done{}, ErrState
	}
	done := Done{Workspace: p.ws, Credential: p.cred, User: p.user}
	c, ct, data, err := s.open(ctx, p.ws, p.cred)
	if err != nil {
		return done, err
	}
	conf, err := s.config(ct, data, p.redirect)
	if err != nil {
		return done, err
	}
	tok, err := conf.Exchange(context.WithValue(ctx, oauth2.HTTPClient, s.client()), code, oauth2.VerifierOption(p.verifier))
	if err != nil {
		return done, fmt.Errorf("the service refused the authorization: %w", short(err))
	}
	t := fromToken(tok, Tokens{})
	t.ConnectedAt = time.Now().UTC()
	return done, s.save(ctx, c, data, t)
}

// short keeps a token error to what helps (never the request it was for).
func short(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		msg := re.ErrorCode
		if re.ErrorDescription != "" {
			msg += ": " + re.ErrorDescription
		}
		if msg == "" && re.Response != nil {
			msg = re.Response.Status
		}
		return errors.New(msg)
	}
	return err
}

func fromToken(tok *oauth2.Token, old Tokens) Tokens {
	t := old
	t.AccessToken, t.TokenType, t.ExpiresAt, t.Ended = tok.AccessToken, tok.TokenType, tok.Expiry.UTC(), false
	if tok.RefreshToken != "" {
		t.RefreshToken = tok.RefreshToken // some services send it only the first time
	}
	if sc, ok := tok.Extra("scope").(string); ok && sc != "" {
		t.Scope = sc
	}
	return t
}

func (s *Service) save(ctx context.Context, c domain.Credential, data map[string]any, t Tokens) error {
	data[Key] = t
	enc, err := s.Vault.EncryptJSON(ctx, c.WorkspaceID, data)
	if err != nil {
		return err
	}
	c.Data = enc
	return s.Store.UpdateCredential(ctx, c)
}

// Read takes the tokens out of a connection's values.
func Read(data map[string]any) (Tokens, bool) {
	m, ok := data[Key].(map[string]any)
	if !ok {
		return Tokens{}, false
	}
	t := Tokens{AccessToken: text(m["accessToken"]), RefreshToken: text(m["refreshToken"]), TokenType: text(m["tokenType"]), Scope: text(m["scope"])}
	t.ExpiresAt, _ = time.Parse(time.RFC3339Nano, text(m["expiresAt"]))
	t.ConnectedAt, _ = time.Parse(time.RFC3339Nano, text(m["connectedAt"]))
	t.Ended, _ = m["ended"].(bool)
	return t, t.AccessToken != ""
}

// StatusOf says what may be shown about a connection's authorization.
func StatusOf(data map[string]any) Status {
	t, ok := Read(data)
	if !ok {
		return Status{}
	}
	ended := t.Ended || t.RefreshToken == "" && !t.ExpiresAt.IsZero() && time.Now().After(t.ExpiresAt)
	st := Status{Connected: !ended, Ended: ended, Renews: t.RefreshToken != "" && !ended, ConnectedAt: &t.ConnectedAt}
	if !t.ExpiresAt.IsZero() {
		st.ExpiresAt = &t.ExpiresAt
	}
	return st
}

// Disconnect forgets a connection's tokens.
func (s *Service) Disconnect(ctx context.Context, ws, credID string) error {
	c, _, data, err := s.open(ctx, ws, credID)
	if err != nil {
		return err
	}
	delete(data, Key)
	enc, err := s.Vault.EncryptJSON(ctx, c.WorkspaceID, data)
	if err != nil {
		return err
	}
	c.Data = enc
	return s.Store.UpdateCredential(ctx, c)
}

// Resolve gives a step the values of its connection. For a connection that
// signs in to an account it adds accessToken, renewed first when it is about
// to end; other connections come back as they are.
func (s *Service) Resolve(ctx context.Context, c domain.Credential, data map[string]any) (map[string]any, error) {
	ct, ok := s.Type(c.Type)
	if !ok || ct.OAuth == nil {
		return data, nil
	}
	t, ok := Read(data)
	if !ok {
		return nil, fmt.Errorf("the connection %q is not connected to an account yet: open it under Connections and connect it", c.Name)
	}
	if !t.ExpiresAt.IsZero() && time.Until(t.ExpiresAt) < renewBefore {
		var err error
		if t, data, err = s.renewed(ctx, c.WorkspaceID, c.ID); err != nil {
			return nil, err
		}
	}
	out := make(map[string]any, len(data)+1)
	for k, v := range data {
		if k != Key {
			out[k] = v
		}
	}
	out["accessToken"] = t.AccessToken
	return out, nil
}

// renewed trades the refresh token for a new access token. One renewal per
// connection runs at a time; the others wait and use its result.
func (s *Service) renewed(ctx context.Context, ws, credID string) (Tokens, map[string]any, error) {
	s.mu.Lock()
	if s.renew == nil {
		s.renew = map[string]*sync.Mutex{}
	}
	l := s.renew[credID]
	if l == nil {
		l = &sync.Mutex{}
		s.renew[credID] = l
	}
	s.mu.Unlock()
	l.Lock()
	defer l.Unlock()
	c, ct, data, err := s.open(ctx, ws, credID)
	if err != nil {
		return Tokens{}, nil, err
	}
	t, _ := Read(data)
	if t.ExpiresAt.IsZero() || time.Until(t.ExpiresAt) >= renewBefore {
		return t, data, nil // another step renewed it while this one waited
	}
	if t.RefreshToken == "" {
		return t, nil, fmt.Errorf("the access of the connection %q ended and the service gave no way to renew it: connect the account again under Connections", c.Name)
	}
	conf, err := s.config(ct, data, "")
	if err != nil {
		return t, nil, err
	}
	src := conf.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, s.client()), &oauth2.Token{RefreshToken: t.RefreshToken})
	tok, err := src.Token()
	if err != nil {
		// Refused for good (taken back, or unused for too long), not a service
		// that is down for a while: the connection shows as not connected.
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) && refused.ErrorCode == "invalid_grant" {
			t.Ended = true
			_ = s.save(ctx, c, data, t)
		}
		return t, nil, fmt.Errorf("could not renew the access of the connection %q (%w): connect the account again under Connections", c.Name, short(err))
	}
	t = fromToken(tok, t)
	if err := s.save(ctx, c, data, t); err != nil {
		return t, nil, err
	}
	return t, data, nil
}
