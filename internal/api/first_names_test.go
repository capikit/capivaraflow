package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// What an account starts with is named in its language, whoever makes it.
func TestAccountStartsInItsLanguage(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	starts := func(email string) (string, string) {
		t.Helper()
		u, err := f.st.UserByEmail(ctx, email)
		if err != nil {
			t.Fatal(err)
		}
		wss, err := f.st.UserWorkspaces(ctx, u.ID)
		if err != nil || len(wss) != 1 || wss[0].Role != domain.RoleOwner {
			t.Fatalf("%s starts with %+v (%v)", email, wss, err)
		}
		p, err := f.st.DefaultProject(ctx, wss[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return wss[0].Name, p.Name
	}
	head := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID), "X-Requested-With": "capivaraflow"}
	for _, c := range []struct{ email, locale, workspace, project string }{
		{"ana@example.com", "pt-BR", "Workspace de Ana Lima", "Geral"},
		{"bruno@example.com", "es", "Espacio de trabajo de Ana Lima", "General"},
		{"carla@example.com", "", "Ana Lima's workspace", "General"},
	} {
		body := `{"name":" Ana Lima ","email":"` + c.email + `","password":"a-long-password","locale":"` + c.locale + `"}`
		if code, out := send(t, "POST", f.server+"/api/v1/users", body, head); code != http.StatusCreated {
			t.Fatalf("creating %s: %d %s", c.email, code, out)
		}
		if ws, project := starts(c.email); ws != c.workspace || project != c.project {
			t.Errorf("in %q an account starts with %q and %q", c.locale, ws, project)
		}
	}
	// A language the interface does not have is refused, and nothing is made.
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/users", `{"name":"Dora","email":"dora@example.com","password":"a-long-password","locale":"fr"}`},
		{"PATCH", "/auth/me", `{"locale":"fr"}`},
	} {
		if code, out := send(t, c.method, f.server+"/api/v1"+c.path, c.body, head); code != http.StatusBadRequest || !strings.Contains(out, "en, pt-BR or es") {
			t.Errorf("%s %s with another language: %d %s", c.method, c.path, code, out)
		}
	}
	if _, err := f.st.UserByEmail(ctx, "dora@example.com"); err == nil {
		t.Error("the account was made all the same")
	}
	// A workspace made later follows the language the person has then.
	if code, out := send(t, "PATCH", f.server+"/api/v1/auth/me", `{"locale":"pt-BR"}`, head); code != http.StatusOK {
		t.Fatalf("changing the language: %d %s", code, out)
	}
	ws, err := f.st.CreateWorkspace(ctx, "Harbor Coffee", f.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := f.st.DefaultProject(ctx, ws.ID); err != nil || p.Name != "Geral" {
		t.Errorf("its first project: %q %v", p.Name, err)
	}
	// The accounts and invites made are in the server's own record.
	if code, out := send(t, "POST", f.server+"/api/v1/invites", `{"label":"Dora"}`, head); code != http.StatusCreated {
		t.Fatalf("inviting: %d %s", code, out)
	}
	inv, err := f.st.Invites(ctx)
	if err != nil || len(inv) != 1 {
		t.Fatalf("invites: %+v %v", inv, err)
	}
	if code, out := send(t, "DELETE", f.server+"/api/v1/invites/"+inv[0].ID, ``, head); code != http.StatusNoContent {
		t.Fatalf("cancelling the invite: %d %s", code, out)
	}
	log, err := f.st.ListAudit(ctx, domain.AuditQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var did []string
	for _, e := range log {
		did = append(did, e.Action+" "+e.TargetName+" "+e.Via)
	}
	if got := strings.Join(did, ", "); got != "invite.delete Dora ui, invite.create Dora ui, user.create carla@example.com ui, user.create bruno@example.com ui, user.create ana@example.com ui" {
		t.Errorf("recorded: %s", got)
	}
}
