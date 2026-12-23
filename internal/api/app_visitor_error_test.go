package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// When the workflow behind a public app's button fails, a member reads why
// and a visitor who is not signed in reads only that it failed.
func TestVisitorDoesNotReadWorkflowErrors(t *testing.T) {
	f := ctlServer(t)
	p := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(p, []byte(`app: Site
slug: site
access: public
pages:
  - title: Home
    blocks:
      - { type: button, x: 0, y: 0, w: 4, h: 2, with: { label: Go, workflow: inner-billing-sync } }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	url := f.server + "/api/v1/apps/" + apps[0].ID + "/blocks/" + apps[0].Pages[0].Sections[0].Blocks[0].ID + "/press"
	press := func(token string) string {
		t.Helper()
		req, _ := http.NewRequest("POST", url, strings.NewReader("{}"))
		req.Header.Set("X-Requested-With", "capivaraflow")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusBadGateway {
			t.Fatalf("status %d, want 502", res.StatusCode)
		}
		var out struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out.Error.Message
	}
	member := press(os.Getenv("CAPIVARAFLOW_TOKEN"))
	if !strings.Contains(member, "inner-billing-sync") {
		t.Fatalf("a member should read the reason, got %q", member)
	}
	if visitor := press(""); visitor == "" || strings.Contains(visitor, "inner-billing-sync") || visitor == member {
		t.Fatalf("a visitor read %q", visitor)
	}
}
