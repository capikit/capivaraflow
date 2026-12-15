package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// fill turns a documented path into one that can be requested: the real
// workspace, and an id that names nothing for every other parameter.
func fill(path, ws string) string {
	p := strings.ReplaceAll(path, "{ws}", ws)
	p = pathParam.ReplaceAllString(p, "01a27a21-dc30-7ac8-9b97-e061272acd26")
	return strings.ReplaceAll(p, "*", "x")
}

func status(t *testing.T, method, url string, headers map[string]string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// Whatever a page shows or a proxy rewrites, the server decides: every route
// that is not public refuses a request that carries no valid session or key.
func TestNothingWithoutSigningIn(t *testing.T) {
	f := ctlServer(t)
	attempts := []map[string]string{
		{},
		{"X-Requested-With": "capivaraflow"},
		{"X-Requested-With": "capivaraflow", "Cookie": sessionCookie + "=made-up"},
		{"Authorization": "Bearer lf_made-up-made-up-made-up"},
	}
	for _, e := range reference {
		if e.Access == "public" {
			continue
		}
		for _, h := range attempts {
			if got := status(t, e.Method, f.server+"/api/v1"+fill(e.Path, f.ws), h); got != http.StatusUnauthorized {
				t.Errorf("%s %s answered %d to a visitor (headers %v), want 401", e.Method, e.Path, got, h)
			}
		}
	}
}

// A member who may only look changes nothing, and someone outside a
// workspace does not reach it at all.
func TestRolesAreEnforcedOnEveryRoute(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	viewer := &domain.User{Email: "viewer@example.com", Name: "Viewer"}
	outsider := &domain.User{Email: "outsider@example.com", Name: "Outsider"}
	for _, u := range []*domain.User{viewer, outsider} {
		if err := f.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.st.UpsertMember(ctx, f.ws, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	asViewer := map[string]string{"Authorization": "Bearer " + f.key(t, viewer.ID, "viewer")}
	asOutsider := map[string]string{"Authorization": "Bearer " + f.key(t, outsider.ID, "outsider")}
	changes := map[string]bool{"edit": true, "manageMembers": true, "manageWorkspace": true, "manageConnections": true, "instance administrator": true}
	for _, e := range reference {
		if strings.Contains(e.Path, "{action:") {
			continue // a pattern, not a path: the routes it stands for share the group's check
		}
		url := f.server + "/api/v1" + fill(e.Path, f.ws)
		if changes[e.Access] {
			if got := status(t, e.Method, url, asViewer); got != http.StatusForbidden {
				t.Errorf("%s %s answered %d to a viewer, want 403", e.Method, e.Path, got)
			}
		}
		if strings.Contains(e.Path, "{ws}") {
			if got := status(t, e.Method, url, asOutsider); got != http.StatusNotFound && got != http.StatusForbidden {
				t.Errorf("%s %s answered %d to someone outside the workspace, want 404 or 403", e.Method, e.Path, got)
			}
		}
	}
}
