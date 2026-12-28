package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// memberOf creates an account, puts it in the fixture's workspace with a
// role and returns it with an API key.
func memberOf(t *testing.T, f *ctlFixture, email string, role domain.Role) (domain.User, string) {
	t.Helper()
	name, _, _ := strings.Cut(email, "@")
	u := &domain.User{Email: email, Name: strings.ToUpper(name[:1]) + name[1:]}
	if err := f.st.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := f.st.UpsertMember(context.Background(), f.ws, u.ID, role); err != nil {
		t.Fatal(err)
	}
	return *u, f.key(t, u.ID, name)
}

// Whoever manages the members of a workspace adds people, changes roles and
// removes people; the owner stays the owner through all of it.
func TestMembersAndTheOwner(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	_, asAna := memberOf(t, f, "ana@example.com", domain.RoleAdmin)
	bruno, asBruno := memberOf(t, f, "bruno@example.com", domain.RoleEditor)
	base := f.server + "/api/v1/workspaces/" + f.ws + "/members"
	call := func(key, method, path, body string) (int, string) {
		t.Helper()
		return send(t, method, base+path, body, map[string]string{"Authorization": "Bearer " + key})
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "", `{"email":"ADMIN@example.com","role":"viewer"}`},
		{"PATCH", "/" + f.admin.ID, `{"role":"viewer"}`},
		{"DELETE", "/" + f.admin.ID, ``},
	} {
		if code, body := call(asAna, c.method, c.path, c.body); code != http.StatusBadRequest || !strings.Contains(body, "owns the workspace") {
			t.Errorf("%s about the owner: %d %s", c.method, code, body)
		}
	}
	ctlFails(t, "owns the workspace", "workspace", "member", "add", "admin@example.com", "--role", "viewer")
	if role, err := f.st.MemberRole(ctx, f.ws, f.admin.ID); err != nil || role != domain.RoleOwner {
		t.Fatalf("the owner after all of it: %v %v", role, err)
	}

	// Somebody who is in already gets the role asked for, recorded as that.
	if code, body := call(asAna, "POST", "", `{"email":"bruno@example.com","role":"viewer"}`); code != http.StatusCreated {
		t.Fatalf("adding a member again: %d %s", code, body)
	}
	if role, _ := f.st.MemberRole(ctx, f.ws, bruno.ID); role != domain.RoleViewer {
		t.Fatalf("their role: %v", role)
	}
	if code, _ := call(asBruno, "POST", "", `{"email":"ana@example.com","role":"viewer"}`); code != http.StatusForbidden {
		t.Fatalf("a viewer adding members: %d", code)
	}
	if code, body := call(asAna, "DELETE", "/"+bruno.ID, ``); code != http.StatusNoContent {
		t.Fatalf("removing: %d %s", code, body)
	}
	if code, _ := call(asAna, "PATCH", "/"+bruno.ID, `{"role":"editor"}`); code != http.StatusNotFound {
		t.Fatalf("the role of somebody who left: %d", code)
	}
	log, err := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws, ActionPrefix: "member."})
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range log {
		actions = append(actions, e.Action+" "+e.TargetName)
	}
	if got := strings.Join(actions, ", "); got != "member.remove bruno@example.com, member.role bruno@example.com" {
		t.Fatalf("recorded: %s", got)
	}
}

// Whoever may not do something is told who may.
func TestTheAnswerSaysWhoMay(t *testing.T) {
	f := ctlServer(t)
	_, admin := memberOf(t, f, "ana@example.com", domain.RoleAdmin)
	_, editor := memberOf(t, f, "bruno@example.com", domain.RoleEditor)
	_, viewer := memberOf(t, f, "carla@example.com", domain.RoleViewer)
	base := f.server + "/api/v1/workspaces/" + f.ws
	for _, c := range []struct{ key, method, path, says string }{
		{viewer, "POST", "/workflows", "an editor, an admin or the owner can do this"},
		{editor, "DELETE", "/credentials/any", "only an admin or the owner of the workspace"},
		{editor, "POST", "/members", "only an admin or the owner of the workspace"},
		{admin, "POST", "/providers", "only the owner of the workspace"},
	} {
		code, body := send(t, c.method, base+c.path, `{}`, map[string]string{"Authorization": "Bearer " + c.key})
		if code != http.StatusForbidden || !strings.Contains(body, c.says) {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
}
