package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Administrators switch accounts off and on with a key of capi ctl; a
// disabled account's own key stops working; making an administrator is left
// to a person; the last administrator cannot be switched off.
func TestAccountsManagedWithAKey(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	call := func(token, method, path, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	admin := os.Getenv("CAPIVARAFLOW_TOKEN")
	ana := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(ctx, ana); err != nil {
		t.Fatal(err)
	}
	anaKey := f.key(t, ana.ID, "ana")

	if code := call(anaKey, "PATCH", "/users/"+f.admin.ID, `{"disabled":true}`); code != http.StatusForbidden {
		t.Fatalf("not an administrator: %d", code)
	}
	if code := call(anaKey, "GET", "/auth/me", ""); code != http.StatusOK {
		t.Fatalf("ana's key before: %d", code)
	}
	if code := call(admin, "PATCH", "/users/ana@example.com", `{"disabled":true}`); code != http.StatusOK {
		t.Fatalf("disable by e-mail: %d", code)
	}
	if code := call(anaKey, "GET", "/auth/me", ""); code != http.StatusUnauthorized {
		t.Fatalf("a disabled account's key: %d", code)
	}
	if code := call(admin, "PATCH", "/users/"+ana.ID, `{"disabled":false,"name":"Ana Souza"}`); code != http.StatusOK {
		t.Fatalf("enable: %d", code)
	}
	if u, _ := f.st.UserByID(ctx, ana.ID); u.Disabled() || u.Name != "Ana Souza" {
		t.Fatalf("after enabling: %+v", u)
	}
	if code := call(admin, "PATCH", "/users/"+ana.ID, `{"isAdmin":true}`); code != http.StatusForbidden {
		t.Fatalf("an administrator made with a key: %d", code)
	}
	if code := call(admin, "POST", "/users/"+ana.ID+"/password", `{"password":"a-long-new-password"}`); code != http.StatusForbidden {
		t.Fatalf("a password set with a key: %d", code)
	}
	if code := call(admin, "PATCH", "/users/"+f.admin.ID, `{"disabled":true}`); code != http.StatusBadRequest {
		t.Fatalf("disabling yourself: %d", code)
	}
	if code := call(admin, "POST", "/users/"+ana.ID+"/signout", `{}`); code != http.StatusNoContent {
		t.Fatalf("sign out: %d", code)
	}
}
