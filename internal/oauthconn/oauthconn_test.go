package oauthconn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

type memStore struct{ c domain.Credential }

func (m *memStore) Credential(_ context.Context, ws, id string) (domain.Credential, error) {
	if ws != m.c.WorkspaceID || id != m.c.ID {
		return domain.Credential{}, domain.ErrNotFound
	}
	return m.c, nil
}
func (m *memStore) UpdateCredential(_ context.Context, c domain.Credential) error {
	m.c = c
	return nil
}

// plain keeps values as JSON: the sealing itself is the vault's own test.
type plain struct{}

func (plain) EncryptJSON(_ context.Context, _ string, v any) ([]byte, error) { return json.Marshal(v) }
func (plain) DecryptJSON(_ context.Context, _ string, d []byte, out any) error {
	return json.Unmarshal(d, out)
}

// A connection is authorized, its step gets the access token, and a token
// about to end is renewed once and kept.
func TestAuthorizeUseAndRenew(t *testing.T) {
	ctx := context.Background()
	var issued atomic.Int32
	var sawVerifier, sawSecret string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sawSecret = r.Form.Get("client_secret")
		n := issued.Add(1)
		out := map[string]any{"token_type": "Bearer", "expires_in": 3600, "scope": "read write"}
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != "the-code" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "bad code"})
				return
			}
			sawVerifier = r.Form.Get("code_verifier")
			out["access_token"], out["refresh_token"], out["expires_in"] = "access-1", "refresh-1", 30 // ends soon
		case "refresh_token":
			if r.Form.Get("refresh_token") != "refresh-1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			out["access_token"] = "access-" + string(rune('0'+n))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer provider.Close()

	ct := nodes.CredentialType{Name: "demo.account", OAuth: &nodes.OAuthSpec{
		AuthURL: provider.URL + "/{tenant}/authorize", TokenURL: provider.URL + "/{tenant}/token",
		Scopes: []string{"read", "write"}, Params: map[string]string{"access_type": "offline"}}}
	data, _ := json.Marshal(map[string]any{"clientId": "cid", "clientSecret": "shh", "tenant": "acme"})
	st := &memStore{c: domain.Credential{ID: "c1", WorkspaceID: "w1", Name: "Demo", Type: ct.Name, Data: data}}
	svc := &Service{Store: st, Vault: plain{}, Type: func(n string) (nodes.CredentialType, bool) { return ct, n == ct.Name }}

	// Not connected yet: the step is told what to do.
	cur := map[string]any{}
	_ = json.Unmarshal(st.c.Data, &cur)
	if _, err := svc.Resolve(ctx, st.c, cur); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("before connecting: %v", err)
	}

	raw, err := svc.Start(ctx, "w1", "c1", "u1", "https://flows.example.com/api/v1/oauth/callback")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if u.Path != "/acme/authorize" || q.Get("client_id") != "cid" || q.Get("scope") != "read write" || q.Get("access_type") != "offline" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("redirect_uri") == "" {
		t.Fatalf("authorization address: %s", raw)
	}
	if strings.Contains(raw, "shh") {
		t.Fatal("the client secret is in the authorization address")
	}
	state := q.Get("state")

	if _, err := svc.Finish(ctx, "made-up", "the-code"); err != ErrState {
		t.Fatalf("an unknown state: %v", err)
	}
	done, err := svc.Finish(ctx, state, "the-code")
	if err != nil || done.Credential != "c1" || done.User != "u1" {
		t.Fatalf("finish: %+v %v", done, err)
	}
	if sawVerifier == "" || sawSecret != "shh" {
		t.Fatalf("token request: verifier %q secret %q", sawVerifier, sawSecret)
	}
	if _, err := svc.Finish(ctx, state, "the-code"); err != ErrState {
		t.Fatalf("a state used twice: %v", err)
	}

	cur = map[string]any{}
	_ = json.Unmarshal(st.c.Data, &cur)
	if s := StatusOf(cur); !s.Connected || !s.Renews {
		t.Fatalf("status: %+v", s)
	}
	// It ends in 30 s, so using it renews it first.
	out, err := svc.Resolve(ctx, st.c, cur)
	if err != nil {
		t.Fatal(err)
	}
	if out["accessToken"] != "access-2" || out[Key] != nil || out["tenant"] != "acme" {
		t.Fatalf("what the step gets: %v", out)
	}
	// The renewed token was kept, with the refresh token the service sent once.
	cur = map[string]any{}
	_ = json.Unmarshal(st.c.Data, &cur)
	tok, _ := Read(cur)
	if tok.AccessToken != "access-2" || tok.RefreshToken != "refresh-1" || time.Until(tok.ExpiresAt) < 50*time.Minute {
		t.Fatalf("kept: %+v", tok)
	}
	// Still good: no more requests to the service.
	before := issued.Load()
	if out, err = svc.Resolve(ctx, st.c, cur); err != nil || out["accessToken"] != "access-2" || issued.Load() != before {
		t.Fatalf("second use: %v %v", out, err)
	}

	if err := svc.Disconnect(ctx, "w1", "c1"); err != nil {
		t.Fatal(err)
	}
	cur = map[string]any{}
	_ = json.Unmarshal(st.c.Data, &cur)
	if StatusOf(cur).Connected || cur["clientId"] != "cid" {
		t.Fatalf("after disconnecting: %v", cur)
	}
}

// An account whose access ended shows as not connected, so that somebody
// signs in again; one whose service is down for a while does not.
func TestAccessThatEnded(t *testing.T) {
	ctx := context.Background()
	answer := http.StatusServiceUnavailable
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer)
		if answer == http.StatusBadRequest {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "the access was taken back"})
		}
	}))
	defer provider.Close()
	ct := nodes.CredentialType{Name: "demo.account", OAuth: &nodes.OAuthSpec{AuthURL: provider.URL, TokenURL: provider.URL}}
	values := func(tok Tokens) []byte {
		data, _ := json.Marshal(map[string]any{"clientId": "cid", "clientSecret": "shh", Key: tok})
		return data
	}
	past := time.Now().Add(-time.Hour)
	st := &memStore{c: domain.Credential{ID: "c1", WorkspaceID: "w1", Name: "Demo", Type: ct.Name,
		Data: values(Tokens{AccessToken: "a", RefreshToken: "r", ExpiresAt: past, ConnectedAt: past})}}
	svc := &Service{Store: st, Vault: plain{}, Type: func(n string) (nodes.CredentialType, bool) { return ct, n == ct.Name }}
	use := func() (Status, error) {
		cur := map[string]any{}
		_ = json.Unmarshal(st.c.Data, &cur)
		_, err := svc.Resolve(ctx, st.c, cur)
		cur = map[string]any{}
		_ = json.Unmarshal(st.c.Data, &cur)
		return StatusOf(cur), err
	}
	if s, err := use(); err == nil || !s.Connected || s.Ended {
		t.Fatalf("the service is down: %+v %v", s, err)
	}
	answer = http.StatusBadRequest
	if s, err := use(); err == nil || !strings.Contains(err.Error(), "connect the account again") || s.Connected || !s.Ended || s.Renews {
		t.Fatalf("the access was taken back: %+v %v", s, err)
	}
	st.c.Data = values(Tokens{AccessToken: "a", ExpiresAt: past, ConnectedAt: past})
	if s, err := use(); err == nil || s.Connected || !s.Ended {
		t.Fatalf("it ended and cannot be renewed: %+v %v", s, err)
	}
	st.c.Data = values(Tokens{AccessToken: "a", ExpiresAt: time.Now().Add(time.Hour), ConnectedAt: past})
	if s, err := use(); err != nil || !s.Connected || s.Ended {
		t.Fatalf("still good: %+v %v", s, err)
	}
}

// A field an address needs must be filled in, and cannot smuggle a path.
func TestAddressFields(t *testing.T) {
	if _, err := fill("https://x.example/{tenant}/a", map[string]any{}); err == nil {
		t.Fatal("a missing field passed")
	}
	if _, err := fill("https://x.example/{tenant}/a", map[string]any{"tenant": "a/../b"}); err == nil {
		t.Fatal("a path in a field passed")
	}
}
