package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Running and publishing need no body. One that is not JSON is refused with
// nothing done: the caller meant to say something with it.
func TestOptionalBody(t *testing.T) {
	f := ctlServer(t)
	file := filepath.Join(t.TempDir(), "greet.yaml")
	if err := os.WriteFile(file, []byte(`workflow: Greet
steps:
  - name: Start
    type: trigger.manual
  - name: Hello
    type: core.noop
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", file)
	var list []struct {
		ID string `json:"id"`
	}
	if f.get(t, "/workflows", &list); len(list) != 1 {
		t.Fatalf("workflows: %+v", list)
	}
	token := f.key(t, f.admin.ID, "ci")
	base := f.server + "/api/v1/workspaces/" + f.ws + "/workflows/" + list[0].ID
	for _, path := range []string{"/run", "/publish"} {
		for _, body := range []string{`{"triggerData": {"name": "Ana"`, `name=Ana`, `[1]`} {
			code, out, _ := doReq(t, "POST", base+path, token, strings.NewReader(body))
			if code != http.StatusBadRequest || !strings.Contains(out, "invalid JSON body") {
				t.Errorf("POST %s with %s: %d %s", path, body, code, out)
			}
		}
	}
	if _, out, _ := doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/executions", token, nil); strings.Contains(out, list[0].ID) {
		t.Errorf("a run started from a body that was refused: %s", out)
	}
	if _, out, _ := doReq(t, "GET", base+"/versions", token, nil); strings.Contains(out, `"version"`) {
		t.Errorf("published from a body that was refused: %s", out)
	}
	if code, out, _ := doReq(t, "POST", base+"/run", token, nil); code != http.StatusAccepted {
		t.Errorf("a run without a body: %d %s", code, out)
	}
	if code, out, _ := doReq(t, "POST", base+"/run", token, strings.NewReader(`{"triggerData": {"name": "Ana"}}`)); code != http.StatusAccepted {
		t.Errorf("a run with data: %d %s", code, out)
	}
	if code, out, _ := doReq(t, "POST", base+"/publish", token, nil); code != http.StatusOK {
		t.Errorf("publishing without a body: %d %s", code, out)
	}
}

func TestDecodeOptional(t *testing.T) {
	var v struct {
		Name string `json:"name"`
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(""))
	if !decodeOptional(w, r, &v) || v.Name != "" {
		t.Errorf("an empty body: %+v %d", v, w.Code)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"Ana"}`))
	r.Header.Set("Content-Type", "application/json")
	if !decodeOptional(w, r, &v) || v.Name != "Ana" {
		t.Errorf("a body: %+v %d", v, w.Code)
	}
}
