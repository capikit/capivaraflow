package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// What a page was written from is for those who write the app: visitors, and
// members who open it, get the page without it.
func TestVisitorsDoNotGetTheSourceOfAPage(t *testing.T) {
	f := ctlServer(t)
	do := func(method, path, token string, body any) (int, string) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, bytes.NewReader(b))
		req.Header.Set("X-Requested-With", "capivaraflow")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	token := os.Getenv("CAPIVARAFLOW_TOKEN")
	apps := "/workspaces/" + f.ws + "/apps"
	status, made := do("POST", apps, token, map[string]any{"name": "Handbook", "access": "public", "pages": []any{
		map[string]any{"title": "Opening", "group": "Every day", "summary": "The first coffee.", "source": "guide/opening-hours"}}})
	var app struct{ ID string }
	if err := json.Unmarshal([]byte(made), &app); status != 201 || err != nil {
		t.Fatalf("%d %s", status, made)
	}
	if _, whole := do("GET", apps+"/"+app.ID, token, nil); !strings.Contains(whole, "guide/opening-hours") {
		t.Errorf("who writes the app reads: %s", whole)
	}
	for who, c := range map[string]struct {
		token string
		whole bool
	}{"a visitor": {"", false}, "who writes it": {token, true}} {
		status, page := do("GET", "/apps/"+app.ID, c.token, nil)
		if status != 200 || !strings.Contains(page, "The first coffee.") || strings.Contains(page, "opening-hours") != c.whole {
			t.Errorf("%s reads: %d %s", who, status, page)
		}
	}
	// A mark is short: a long one is refused rather than kept.
	if status, out := do("POST", apps, token, map[string]any{"name": "Long", "pages": []any{map[string]any{"title": "P", "source": strings.Repeat("x", 401)}}}); status != 422 && status != 400 {
		t.Errorf("a long source: %d %s", status, out)
	}
}
