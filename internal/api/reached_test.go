package api

import (
	"net/http"
	"slices"
	"testing"

	"capivaraflow/internal/domain"
)

// The server learns the address its administrators open it at, and nobody
// else's.
func TestReachedByAnAdministrator(t *testing.T) {
	f := ctlServer(t)
	var seen []string
	f.api.Reached = func(base string) { seen = append(seen, base) }
	other := &domain.User{ID: domain.NewID(), Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	ask := func(host string, headers map[string]string) {
		t.Helper()
		req, _ := http.NewRequest("GET", f.server+"/api/v1/workspaces", nil)
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	ask("flows.lan:7731", map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID)})
	ask("other.lan", map[string]string{"Cookie": sessionCookie + "=" + f.session(t, other.ID)})
	ask("key.lan", bearer(f.key(t, f.admin.ID, "key")))
	ask("nobody.lan", nil)
	if !slices.Equal(seen, []string{"http://flows.lan:7731"}) {
		t.Errorf("seen: %v", seen)
	}
}
