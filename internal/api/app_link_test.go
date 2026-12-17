package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// A restricted app opens for the holder of a personal link and for nobody
// else outside the workspace; taking the link back closes it again.
func TestRestrictedAppOpensWithAPersonalLink(t *testing.T) {
	f := ctlServer(t)
	do := func(method, path string, body any, hdr map[string]string) (*http.Response, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, bytes.NewReader(b))
		req.Header.Set("X-Requested-With", "capivaraflow")
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res, out
	}
	admin := map[string]string{"Authorization": "Bearer " + os.Getenv("CAPIVARAFLOW_TOKEN")}
	ws := "/workspaces/" + f.ws
	res, app := do("POST", ws+"/apps", map[string]any{"name": "Orders", "access": "restricted"}, admin)
	if res.StatusCode != 201 {
		t.Fatalf("create app: %d %v", res.StatusCode, app)
	}
	id := app["id"].(string)

	if res, _ := do("GET", "/apps/"+id, nil, nil); res.StatusCode != 403 {
		t.Fatalf("a stranger: %d", res.StatusCode)
	}
	if res, _ := do("GET", "/apps/"+id, nil, admin); res.StatusCode != 200 {
		t.Fatalf("a member: %d", res.StatusCode)
	}
	res, made := do("POST", ws+"/apps/"+id+"/links", map[string]any{"label": "Maria"}, admin)
	if res.StatusCode != 201 {
		t.Fatalf("create link: %d %v", res.StatusCode, made)
	}
	key := made["key"].(string)
	if !strings.HasSuffix(made["path"].(string), "#key="+key) {
		t.Fatalf("path: %v", made["path"])
	}
	_, list := do("GET", ws+"/apps/"+id+"/links", nil, admin)
	_ = list
	if res, _ := do("POST", "/apps/"+id+"/enter", map[string]any{"key": "app_wrong"}, nil); res.StatusCode != 403 {
		t.Fatalf("a wrong key: %d", res.StatusCode)
	}
	res, _ = do("POST", "/apps/"+id+"/enter", map[string]any{"key": key}, nil)
	if res.StatusCode != 204 || len(res.Cookies()) != 1 || !res.Cookies()[0].HttpOnly {
		t.Fatalf("enter: %d %v", res.StatusCode, res.Cookies())
	}
	c := res.Cookies()[0]
	visitor := map[string]string{"Cookie": c.Name + "=" + c.Value}
	res, seen := do("GET", "/apps/"+id, nil, visitor)
	if res.StatusCode != 200 || seen["canEdit"] == true {
		t.Fatalf("the link's holder: %d %v", res.StatusCode, seen)
	}
	// The key of one app opens no other.
	_, other := do("POST", ws+"/apps", map[string]any{"name": "Other", "access": "restricted"}, admin)
	oid := other["id"].(string)
	if res, _ := do("POST", "/apps/"+oid+"/enter", map[string]any{"key": key}, nil); res.StatusCode != 403 {
		t.Fatalf("the key on another app: %d", res.StatusCode)
	}
	linkID := made["link"].(map[string]any)["id"].(string)
	if res, _ := do("DELETE", ws+"/apps/"+id+"/links/"+linkID, nil, admin); res.StatusCode != 204 {
		t.Fatalf("delete link: %d", res.StatusCode)
	}
	if res, _ := do("GET", "/apps/"+id, nil, visitor); res.StatusCode != 403 {
		t.Fatalf("after the link was taken back: %d", res.StatusCode)
	}
}
