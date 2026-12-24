package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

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
	session := func(email string, admin bool) string {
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
	call := func(cookie, method, path string, body any, want int) map[string]any {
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
