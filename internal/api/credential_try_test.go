package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/netguard"
)

// A connection is tried where it is: saved, before it is saved, and before a
// change to it is.
func TestConnectionsAreTried(t *testing.T) {
	f := ctlServer(t)
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	red := miniredis.RunT(t)
	red.RequireAuth("test-only")
	_, admin := memberOf(t, f, "ana@example.com", domain.RoleAdmin)
	_, editor := memberOf(t, f, "bruno@example.com", domain.RoleEditor)
	_, viewer := memberOf(t, f, "carla@example.com", domain.RoleViewer)
	base := f.server + "/api/v1/workspaces/" + f.ws + "/credentials"
	call := func(key, path string, body map[string]any) (int, string) {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return send(t, "POST", base+path, string(raw), map[string]string{"Authorization": "Bearer " + key})
	}
	good := map[string]any{"host": red.Host(), "port": red.Port(), "password": "test-only"}
	wrong := map[string]any{"host": red.Host(), "port": red.Port(), "password": "another"}

	if code, body := call(editor, "/test", map[string]any{"type": "redis", "data": good}); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("before it is saved: %d %s", code, body)
	}
	if code, body := call(editor, "/test", map[string]any{"type": "redis", "data": wrong}); code != http.StatusBadGateway || !strings.Contains(body, `"problem":"login"`) {
		t.Fatalf("a wrong password: %d %s", code, body)
	}
	if code, body := call(editor, "/test", map[string]any{"type": "redis", "data": map[string]any{}}); code != http.StatusBadRequest || !strings.Contains(body, "host") {
		t.Fatalf("without an address: %d %s", code, body)
	}
	if code, body := call(editor, "/test", map[string]any{"type": "httpBearer", "data": map[string]any{"token": "x"}}); code != http.StatusBadRequest {
		t.Fatalf("a key for any address: %d %s", code, body)
	}
	if code, _ := call(viewer, "/test", map[string]any{"type": "redis", "data": good}); code != http.StatusForbidden {
		t.Fatalf("a viewer: %d", code)
	}

	code, body := call(admin, "", map[string]any{"type": "redis", "name": "Shop cache", "data": wrong})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	var made domain.Credential
	if err := json.Unmarshal([]byte(body), &made); err != nil {
		t.Fatal(err)
	}
	if code, body := call(editor, "/"+made.ID+"/test", map[string]any{}); code != http.StatusBadGateway || !strings.Contains(body, `"problem":"login"`) {
		t.Fatalf("the saved one: %d %s", code, body)
	}
	fix := map[string]any{"data": map[string]any{"password": "test-only"}}
	if code, body := call(editor, "/"+made.ID+"/test", fix); code != http.StatusForbidden || !strings.Contains(body, "only an admin or the owner") {
		t.Fatalf("an editor trying a change: %d %s", code, body)
	}
	if code, body := call(admin, "/"+made.ID+"/test", fix); code != http.StatusOK {
		t.Fatalf("an admin trying a change: %d %s", code, body)
	}
	// Trying a change saves nothing.
	ctlFails(t, "WRONGPASS", "workspace", "connection", "test", "Shop cache")
	ctlOK(t, "workspace", "connection", "edit", "Shop cache", "--set", "password=test-only")
	has(t, ctlOK(t, "workspace", "connection", "test", "Shop cache"), `"Shop cache" works.`)
	if code, _ := call(admin, "/none/test", map[string]any{}); code != http.StatusNotFound {
		t.Fatalf("a connection that is not there: %d", code)
	}
	has(t, ctlOK(t, "workspace", "audit", "--action", "credential.test"), "credential.test", "Shop cache")
}

// A list nobody touched is saved as the form shows it.
func TestConnectionsKeepTheChoicesShown(t *testing.T) {
	f := ctlServer(t)
	_, admin := memberOf(t, f, "ana@example.com", domain.RoleAdmin)
	base := f.server + "/api/v1/workspaces/" + f.ws + "/credentials"
	as := map[string]string{"Authorization": "Bearer " + admin}
	for given, want := range map[string]string{`{}`: "starttls", `{"security":"none"}`: "none"} {
		data := map[string]any{"host": "mail.example.com", "username": "ana", "password": "test-only", "from": "ana@example.com"}
		if err := json.Unmarshal([]byte(given), &data); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"type": "smtp", "name": "Mail " + want, "data": data})
		code, body := send(t, "POST", base, string(raw), as)
		var made domain.Credential
		if err := json.Unmarshal([]byte(body), &made); err != nil || code != http.StatusCreated {
			t.Fatalf("create: %d %s", code, body)
		}
		code, body = send(t, "GET", base+"/"+made.ID, "", as)
		if code != http.StatusOK || !strings.Contains(body, `"security":"`+want+`"`) {
			t.Errorf("saved with %s: %d %s", given, code, body)
		}
	}
}
