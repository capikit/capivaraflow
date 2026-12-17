package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// An instance administrator sets the quota of a workspace they are not a
// member of; its members only read it, and strangers learn nothing.
func TestQuotaOfAnotherWorkspace(t *testing.T) {
	f := ctlServer(t)
	bob := &domain.User{Email: "bob@example.com", Name: "Bob"}
	if err := f.st.CreateUser(t.Context(), bob); err != nil {
		t.Fatal(err)
	}
	wsB, err := f.st.CreateWorkspace(t.Context(), "Bob's", bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	carol := &domain.User{Email: "carol@example.com", Name: "Carol"}
	if err := f.st.CreateUser(t.Context(), carol); err != nil {
		t.Fatal(err)
	}
	admin, owner, stranger := os.Getenv("CAPIVARAFLOW_TOKEN"), f.key(t, bob.ID, "bob"), f.key(t, carol.ID, "carol")
	call := func(token, method, ws, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1/workspaces/"+ws+"/quota", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, c := range []struct {
		who, token, method, ws string
		want                   int
	}{
		{"admin, not a member", admin, "PUT", wsB.ID, http.StatusOK},
		{"admin, not a member", admin, "GET", wsB.ID, http.StatusOK},
		{"admin, unknown workspace", admin, "PUT", "nope", http.StatusNotFound},
		{"the workspace's owner", owner, "GET", wsB.ID, http.StatusOK},
		{"the workspace's owner", owner, "PUT", wsB.ID, http.StatusForbidden},
		{"a stranger", stranger, "GET", wsB.ID, http.StatusNotFound},
		{"a stranger", stranger, "PUT", wsB.ID, http.StatusNotFound},
	} {
		if got := call(c.token, c.method, c.ws, `{"replicas":3}`); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.who, c.method, got, c.want)
		}
	}
	if q, err := f.st.Quota(t.Context(), wsB.ID); err != nil || q.Replicas != 3 {
		t.Fatalf("quota: %+v %v", q, err)
	}
}
