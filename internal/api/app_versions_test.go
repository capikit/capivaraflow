package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// TestAppVersions changes an app the ways people do and goes back to what it
// was, over the API and with capi.
func TestAppVersions(t *testing.T) {
	s := newAppServer(t)
	text := func(words string) domain.AppBlock {
		return domain.AppBlock{Type: "text", W: 6, H: 3, Props: map[string]any{"text": words}}
	}
	a := s.app("restricted", text("Open from seven"))
	at := "/apps/" + a.ID
	list := func() []domain.AppVersion {
		t.Helper()
		var out []domain.AppVersion
		s.ok("GET", at+"/versions", nil, &out)
		return out
	}
	if v := list(); len(v) != 1 || v[0].Number != 1 || !v[0].Current || v[0].Source != domain.RevisionAPI || v[0].ActorName == "" || v[0].App != nil {
		t.Fatalf("a new app has its first version: %+v", v)
	}

	// The same person saves again the same way: still one version. With capi,
	// another way, it is the next one.
	a.Pages[0].Sections[0].Blocks[0].Props["text"] = "Open from eight"
	s.ok("PUT", at, a, &a)
	if v := list(); len(v) != 1 {
		t.Fatalf("saves of one piece of work make %d versions", len(v))
	}
	file := filepath.Join(t.TempDir(), "app.yaml")
	if err := os.WriteFile(file, []byte("app: Harbor Coffee\nslug: "+a.Slug+"\naccess: restricted\npages:\n  - title: Home\n    blocks:\n      - {type: text, w: 6, h: 3, with: {text: Closed on Mondays}}\n  - {title: Prices, path: prices}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", file)
	v := list()
	if len(v) != 2 || v[0].Number != 2 || v[0].Source != domain.RevisionCLI || !v[0].Current || v[1].Current {
		t.Fatalf("a change made with capi is another version: %+v", v)
	}
	if c := v[0].Changes; fmt.Sprint(c.Added, c.Changed) != "[Prices] [Home]" {
		t.Errorf("it says what changed: %+v", c)
	}
	out := ctlOK(t, "app", "versions", a.Slug)
	for _, want := range []string{"VERSION", "capi", "new: Prices; changed: Home", "*"} {
		if !strings.Contains(out, want) {
			t.Errorf("capi app versions lacks %q:\n%s", want, out)
		}
	}

	// One version, whole; the app keeps who can open it and its address.
	s.ok("PUT", at, map[string]any{"access": "internal", "slug": "coffee", "name": "Harbor Coffee", "pages": []any{map[string]any{"title": "New", "path": "new"}}}, nil)
	var one domain.AppVersion
	s.ok("GET", at+"/versions/1", nil, &one)
	if one.App == nil || one.App.Pages[0].Sections[0].Blocks[0].Props["text"] != "Open from eight" || one.App.Access != "internal" || one.App.Slug != "coffee" || one.Current {
		t.Fatalf("the first version: %+v", one)
	}

	// Going back is a new version, by whoever asked for it.
	var back domain.App
	s.ok("POST", at+"/versions/1/restore", map[string]any{}, &back)
	if back.ID != a.ID || back.Pages[0].Title != "Home" || back.Slug != "coffee" || back.Access != "internal" {
		t.Fatalf("the app after going back: %+v", back)
	}
	v = list()
	if len(v) != 4 || v[0].RestoredFrom != 1 || !v[0].Current || fmt.Sprint(v[0].Changes.Added, v[0].Changes.Removed) != "[Home] [New]" {
		t.Fatalf("going back makes a version of its own: %+v", v)
	}
	if evs, err := s.st.ListAudit(t.Context(), domain.AuditQuery{WorkspaceID: s.ws, ActionPrefix: "app.restore"}); err != nil || len(evs) != 1 || evs[0].TargetName != "Harbor Coffee" {
		t.Errorf("going back is audited: %+v (%v)", evs, err)
	}
	if out := ctlOK(t, "app", "restore", "coffee", "2"); !strings.Contains(out, `App "Harbor Coffee" is again what it was in version 2.`) {
		t.Errorf("capi app restore: %s", out)
	}
	if v := list(); len(v) != 5 || v[0].RestoredFrom != 2 || v[0].Source != domain.RevisionCLI {
		t.Errorf("after capi app restore: %+v", v[0])
	}
	if out := ctlOK(t, "app", "versions", "coffee"); !strings.Contains(out, "back to version 2") {
		t.Errorf("capi app versions says where a version came from:\n%s", out)
	}

	// What cannot be done, and by whom. Who only looks at the workspace sees
	// the versions and does not go back to one.
	viewer := &domain.User{Email: "ana@example.com", Name: "Ana Lima"}
	if err := s.st.CreateUser(t.Context(), viewer); err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertMember(t.Context(), s.ws, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	ana := s.key(t, viewer.ID, "ana")
	for _, c := range []struct {
		who, method, path string
		code              int
		says              string
	}{
		{s.member, "POST", at + "/versions/5/restore", 400, "is what the app is now"},
		{s.member, "GET", at + "/versions/77", 404, ""},
		{s.member, "GET", at + "/versions/none", 404, ""},
		{s.member, "GET", "/apps/nowhere/versions", 404, ""},
		{s.member, "POST", "/apps/nowhere/versions/1/restore", 404, ""},
		{ana, "GET", at + "/versions", 200, `"number":5`},
		{ana, "GET", at + "/versions/1", 200, "Open from eight"},
		{ana, "POST", at + "/versions/1/restore", 403, ""},
		{"", "GET", at + "/versions", 401, ""},
		{"", "GET", at + "/versions/1", 401, ""},
		{"", "POST", at + "/versions/1/restore", 401, ""},
	} {
		if code, raw := s.do(c.who, c.method, "/workspaces/"+s.ws+c.path, map[string]any{}); code != c.code || !strings.Contains(raw, c.says) {
			t.Errorf("%s %s as %q: %d %s", c.method, c.path, c.who, code, raw)
		}
	}
	for _, args := range [][]string{{"app", "restore", "coffee", "last"}, {"app", "restore", "coffee", "77"}, {"app", "restore", "nowhere", "1"}, {"app", "versions", "nowhere"}} {
		if _, err := ctlCLI(t, "", args...); err == nil {
			t.Errorf("capi %v worked", args)
		}
	}
}
