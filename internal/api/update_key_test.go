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

// An administrator's key of capi ctl may ask for an update; a read-only key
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
