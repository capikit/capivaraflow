package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A form with a choice takes only the answers it offers, and keeps the one
// that was picked.
func TestFormWithAChoice(t *testing.T) {
	f := ctlServer(t)
	p := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(p, []byte(`app: Quotes
slug: quotes
access: public
pages:
  - title: Home
    blocks:
      - type: form
        with:
          table: quotes
          fields:
            - { label: Name, column: name, required: true }
            - { label: Service, column: service, type: select, required: true, options: [Site, "Shop, with stock"] }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	send := func(values string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", f.server+"/api/v1/apps/"+apps[0].ID+"/blocks/"+apps[0].Pages[0].Sections[0].Blocks[0].ID+"/submit",
			strings.NewReader(`{"values":`+values+`}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for values, want := range map[string]string{
		`{"name":"Ana"}`:                          "fill in Service",
		`{"name":"Ana","service":"Site; Shop"}`:   "choose one of the answers of Service",
		`{"name":"Ana","service":["Site"]}`:       "choose one of the answers of Service",
		`{"service":"Site"}`:                      "fill in Name",
		`{"name":"Ana","service":"with stock"}`:   "choose one of the answers of Service",
		`{"name":"Ana","service":"Shop","x":"y"}`: "choose one of the answers of Service",
	} {
		if code, body := send(values); code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", values, code, body)
		}
	}
	if code, body := send(`{"name":"Ana","service":"Shop, with stock"}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if out := ctlOK(t, "table", "row", "list", "quotes", "-o", "json"); !strings.Contains(out, "Shop, with stock") || strings.Count(out, "Ana") != 1 {
		t.Errorf("rows: %s", out)
	}
}
