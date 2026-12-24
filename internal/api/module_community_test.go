package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/modules"
)

// modulePeople signs people in and calls the API as them ("": with the API key).
func modulePeople(t *testing.T, f *hookFixture) (session func(email string, admin bool) string, call func(cookie, method, path string, body any, want int) map[string]any) {
	ctx := t.Context()
	session = func(email string, admin bool) string {
		u, err := f.st.UserByEmail(ctx, email)
		if err != nil {
			u = domain.User{Email: email, Name: "Person", IsAdmin: admin}
			if err := f.st.CreateUser(ctx, &u); err != nil {
				t.Fatal(err)
			}
		}
		cookie := "session-of-" + email
		if err := f.st.CreateSession(ctx, auth.HashToken(cookie), u.ID, "test", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return cookie
	}
	call = func(cookie, method, path string, body any, want int) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		if cookie == "" {
			req.Header.Set("Authorization", "Bearer "+f.token)
		} else {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
		out := map[string]any{}
		_ = json.Unmarshal(b, &out)
		return out
	}
	return session, call
}

// Community modules are off until an administrator allows them, only a
// signed-in administrator installs one, and only what was shown is installed.
func TestCommunityModules(t *testing.T) {
	f := hookServer(t)
	ctx := t.Context()
	version := "1.0.0"
	f.api.Modules.Fetch = func(context.Context, string) ([]byte, error) {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		w, _ := zw.Create("module.yaml")
		_, _ = w.Write([]byte("module: shop\nversion: " + version + "\nname: Shop\nhosts: [shop.example.com]\nnodes:\n  - {type: ping, displayName: Ping, description: Pings., request: {method: GET, url: 'https://shop.example.com'}}\n"))
		_ = zw.Close()
		return b.Bytes(), nil
	}
	session, call := modulePeople(t, f)
	admin, member := session("admin@example.com", true), session("member@example.com", false)
	src := map[string]any{"source": "owner/repo"}

	if call(admin, "GET", "/modules/options", nil, 200)["community"] != false {
		t.Error("community modules are on without anyone having asked")
	}
	call(admin, "POST", "/modules/preview", src, 403)
	call(admin, "POST", "/modules", src, 403)
	call(member, "PUT", "/modules/options", map[string]any{"community": true}, 403)
	call("", "PUT", "/modules/options", map[string]any{"community": true}, 403) // an API key
	call(admin, "PUT", "/modules/options", map[string]any{"community": true}, 200)
	call(member, "POST", "/modules/preview", src, 403)
	call("", "POST", "/modules", src, 403)

	seen := call(admin, "POST", "/modules/preview", src, 200)
	call(admin, "POST", "/modules", src, 400) // nothing accepted
	accept := map[string]any{"source": "owner/repo", "digest": seen["digest"]}
	version = "1.0.1"
	call(admin, "POST", "/modules", accept, 400) // not what was shown
	version = "1.0.0"
	if got := call(admin, "POST", "/modules", accept, 200); got["community"] != true {
		t.Errorf("installed: %v", got)
	}
	// A newer version, and back to the one before.
	version = "1.0.1"
	seen = call(admin, "POST", "/modules/preview", src, 200)
	accept["digest"] = seen["digest"]
	if got := call(admin, "POST", "/modules", accept, 200); got["previous"] != "1.0.0" {
		t.Errorf("updated: %v", got)
	}
	if got := call(admin, "POST", "/modules/shop/rollback", nil, 200); got["version"] != "1.0.0" || got["community"] != true {
		t.Errorf("back: %v", got)
	}
	// Turning it off keeps what is installed.
	call(admin, "PUT", "/modules/options", map[string]any{"community": false}, 200)
	found := false
	for _, m := range f.api.Modules.List() {
		found = found || m.Module == "shop"
	}
	if !found {
		t.Error("the installed module is gone")
	}
	events, err := f.st.ListAudit(ctx, domain.AuditQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range events {
		actions = append(actions, e.Action)
	}
	if all := strings.Join(actions, " "); !strings.Contains(all, "module.community") || !strings.Contains(all, "module.install") {
		t.Errorf("the activity does not say it: %s", all)
	}
}

type memChoices struct {
	on   map[string]bool
	used map[string]int
}

func (c *memChoices) Load() (map[string]bool, error) { return maps.Clone(c.on), nil }
func (c *memChoices) Save(m map[string]bool) error   { c.on = m; return nil }
func (c *memChoices) Used() (map[string]int, error)  { return c.used, nil }

// Official modules wait in the list until a signed-in administrator installs
// one, and a step of one that is not installed says which module it needs.
func TestOfficialModulesAreInstalled(t *testing.T) {
	f := hookServer(t)
	choices := &memChoices{on: map[string]bool{}, used: map[string]int{}}
	f.api.Modules.Choices = choices
	if err := f.api.Modules.Remove("notion"); err != nil {
		t.Fatal(err)
	}
	session, call := modulePeople(t, f)
	admin, member := session("admin@example.com", true), session("member@example.com", false)
	reg := f.api.Engine.Registry()
	if _, ok := reg.Get("notion.queryDatabase"); ok || reg.ShelvedModule("notion.queryDatabase") != "Notion" {
		t.Fatalf("before: %q", reg.ShelvedModule("notion.queryDatabase"))
	}
	call(member, "PUT", "/modules/notion", nil, 403)
	call("", "PUT", "/modules/notion", nil, 403) // an API key
	call(admin, "PUT", "/modules/nothing", nil, 400)
	if got := call(admin, "PUT", "/modules/notion", nil, 200); got["installed"] != true {
		t.Errorf("installed: %v", got)
	}
	if _, ok := reg.Get("notion.queryDatabase"); !ok || !choices.on["notion"] {
		t.Error("its steps are not there")
	}
	call(admin, "POST", "/modules/notion/rollback", nil, 400) // nothing to go back to
	call(member, "POST", "/modules/notion/rollback", nil, 403)
	call(member, "POST", "/modules/refresh", nil, 403)
	files := f.api.Modules.Source.(modules.MemSource)
	list := files[modules.CatalogFile]
	delete(files, modules.CatalogFile)
	call(admin, "POST", "/modules/refresh", nil, 502)
	if got := call(admin, "GET", "/modules/options", nil, 200); got["problem"] == nil {
		t.Error("the interface does not hear why")
	}
	files[modules.CatalogFile] = list
	if _, err := f.api.Modules.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := call(admin, "GET", "/modules/options", nil, 200); got["problem"] != nil {
		t.Errorf("still a problem: %v", got)
	}
	choices.used["notion.integration"] = 2
	call(admin, "DELETE", "/modules/notion", nil, 400) // in use
	delete(choices.used, "notion.integration")
	call(member, "DELETE", "/modules/notion", nil, 403)
	call(admin, "DELETE", "/modules/notion", nil, 204)
	if _, ok := reg.Get("notion.queryDatabase"); ok || choices.on["notion"] {
		t.Error("its steps are still there")
	}
}
