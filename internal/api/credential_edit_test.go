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
	made := call("POST", "/credentials", map[string]any{"type": "awx", "name": "awx",
		"data": map[string]any{"url": "https://a.example.test", "token": "first-secret"}})
	id := made["id"].(string)
	got := call("GET", "/credentials/"+id, nil)["fields"].(map[string]any)
	if got["url"] != "https://a.example.test" || got["token"] == "first-secret" || got["token"] == nil {
		t.Fatalf("fields shown: %v", got)
	}
	got["url"] = "https://b.example.test"
	call("PATCH", "/credentials/"+id, map[string]any{"name": "awx", "data": got})
	data, err := f.api.Engine.CredentialData(context.Background(), f.ws, id)
	if err != nil {
		t.Fatal(err)
	}
	if data["url"] != "https://b.example.test" || data["token"] != "first-secret" {
		t.Fatalf("saved: url %v, secret kept: %v", data["url"], data["token"] == "first-secret")
	}
}
