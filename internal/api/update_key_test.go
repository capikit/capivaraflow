package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// An administrator's key of capi may ask for an update; a read-only key
// and someone who is not an administrator may not.
func TestUpdateAskedWithAKey(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	post := func(token string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", f.server+"/api/v1/update", strings.NewReader(`{"version":"v9.9.9"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	// The test server has no updater: the request is let in and then told so.
	if code := post(os.Getenv("CAPIVARAFLOW_TOKEN")); code != http.StatusBadRequest {
		t.Fatalf("an administrator's key: %d", code)
	}
	token, hash, _ := auth.NewToken("lf_")
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "reader", token[:10], hash, []string{"api"}, true); err != nil {
		t.Fatal(err)
	}
	if code := post(token); code != http.StatusForbidden {
		t.Fatalf("a read-only key: %d", code)
	}
	mcp, hash, _ := auth.NewToken("lf_")
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "agent", mcp[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	if code := post(mcp); code != http.StatusForbidden && code != http.StatusUnauthorized {
		t.Fatalf("an MCP key: %d", code)
	}
	ana := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(ctx, ana); err != nil {
		t.Fatal(err)
	}
	if code := post(f.key(t, ana.ID, "ana")); code != http.StatusForbidden {
		t.Fatalf("not an administrator: %d", code)
	}
}

// The server's version goes only to callers who are signed in: anonymous
// requests, refused or public, never see it in the header.
func TestVersionHeaderOnlyWhenSignedIn(t *testing.T) {
	f := ctlServer(t)
	f.api.Version = "v1.2.3"
	get := func(method, path, token string) http.Header {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header
	}
	if v := get("GET", "/auth/me", os.Getenv("CAPIVARAFLOW_TOKEN")).Get(VersionHeader); v != "v1.2.3" {
		t.Fatalf("signed in: %q", v)
	}
	for _, c := range []struct{ method, path, token string }{
		{"GET", "/auth/me", ""}, {"GET", "/auth/me", "lf_wrong"}, {"GET", "/health", ""}, {"GET", "/setup", ""},
		{"POST", "/cli-auth/poll", ""}, {"GET", "/update", ""}, {"GET", "/no-such-route", ""},
	} {
		if v := get(c.method, c.path, c.token).Get(VersionHeader); v != "" {
			t.Errorf("%s %s anonymous: got the version %q", c.method, c.path, v)
		}
	}
}

// Releases are listed for administrators only; without an updater the
// answer says so.
func TestUpdateReleasesRoute(t *testing.T) {
	f := ctlServer(t)
	get := func(token string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", f.server+"/api/v1/update/releases", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := get(os.Getenv("CAPIVARAFLOW_TOKEN")); code != http.StatusOK {
		t.Fatalf("administrator: %d", code)
	}
	ana := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(context.Background(), ana); err != nil {
		t.Fatal(err)
	}
	if code := get(f.key(t, ana.ID, "ana")); code != http.StatusForbidden {
		t.Fatalf("not an administrator: %d", code)
	}
}
