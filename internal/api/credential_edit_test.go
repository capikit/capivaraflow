package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// Changing a connection as its form does: what is not secret comes back
// filled in, a secret comes back as a mask, and the mask sent again keeps
// the secret that is saved.
func TestEditingAConnectionKeepsItsSecrets(t *testing.T) {
	f := ctlServer(t)
	call := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %v", method, path, res.StatusCode, out)
		}
		return out
	}
	made := call("POST", "/credentials", map[string]any{"type": "smtp", "name": "mail",
		"data": map[string]any{"host": "a.example.test", "port": 587, "username": "ana", "password": "first-secret", "from": "ana@example.com", "security": "starttls"}})
	id := made["id"].(string)
	got := call("GET", "/credentials/"+id, nil)["fields"].(map[string]any)
	if got["host"] != "a.example.test" || got["password"] == "first-secret" || got["password"] == nil {
		t.Fatalf("fields shown: %v", got)
	}
	got["host"] = "b.example.test"
	call("PATCH", "/credentials/"+id, map[string]any{"name": "mail", "data": got})
	data, err := f.api.Engine.CredentialData(context.Background(), f.ws, id)
	if err != nil {
		t.Fatal(err)
	}
	if data["host"] != "b.example.test" || data["password"] != "first-secret" {
		t.Fatalf("saved: url %v, secret kept: %v", data["host"], data["password"] == "first-secret")
	}
}
