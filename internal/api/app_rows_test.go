package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// An editable table block changes rows only for members of the workspace,
// only what its author turned on, only its columns and only rows it shows;
// and what comes back never carries the columns it hides.
func TestEditableTableBlock(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctlOK(t, "apply", "-f", write("t.yaml", "table: products\ncolumns:\n  - { name: name, type: text }\n  - { name: price, type: number }\n  - { name: cost, type: number }\n"))
	ctlOK(t, "table", "row", "create", "products", "--set", "name=Chair", "--set", "price=120", "--set", "cost=70")
	ctlOK(t, "table", "row", "create", "products", "--set", "name=Hidden", "--set", "price=-5")
	ctlOK(t, "apply", "-f", write("a.yaml", `app: Stock
slug: stock
access: public
pages:
  - title: Stock
    blocks:
      - { type: table, x: 0, y: 0, w: 12, h: 6, with: { table: products, columns: "name, price", edit: true, add: true, where: [{ column: price, op: gte, value: 0 }] } }
`))
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	block := apps[0].Pages[0].Sections[0].Blocks[0].ID
	base := f.server + "/api/v1/apps/" + apps[0].ID + "/blocks/" + block
	stranger := &domain.User{Email: "other@example.com", Name: "Other"}
	if err := f.st.CreateUser(t.Context(), stranger); err != nil {
		t.Fatal(err)
	}
	member, outsider := os.Getenv("CAPIVARAFLOW_TOKEN"), f.key(t, stranger.ID, "other")

	call := func(token, method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		return res.StatusCode, buf.String()
	}
	rights := func(token string) any {
		_, body := call(token, "GET", "/data", "")
		var d map[string]any
		json.Unmarshal([]byte(body), &d)
		return d["can"]
	}
	if got := rights(""); got != nil {
		t.Errorf("a visitor was offered %v", got)
	}
	if got := rights(outsider); got != nil {
		t.Errorf("someone from outside the workspace was offered %v", got)
	}
	if got, _ := json.Marshal(rights(member)); string(got) != `["edit","add"]` {
		t.Errorf("a member was offered %s", got)
	}

	for _, who := range []string{"", outsider} {
		for _, c := range [][3]string{{"PATCH", "/rows/1", `{"values":{"price":1}}`}, {"POST", "/rows", `{"values":{"name":"x"}}`}} {
			if code, body := call(who, c[0], c[1], c[2]); code != http.StatusForbidden {
				t.Errorf("%s %s by a non-member: %d %s", c[0], c[1], code, body)
			}
		}
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"PATCH", "/rows/1", `{"values":{"cost":1}}`, http.StatusBadRequest}, // a column the block does not show
		{"PATCH", "/rows/1", `{"values":{"id":9}}`, http.StatusBadRequest},   // what capivaraflow fills in
		{"PATCH", "/rows/2", `{"values":{"price":3}}`, http.StatusNotFound},  // a row its conditions hide
		{"DELETE", "/rows/1", ``, http.StatusForbidden},                      // deleting was not turned on
		{"POST", "/rows", `{"values":{"name":"x","cost":1}}`, http.StatusBadRequest},
		{"PATCH", "/rows/1", `{"values":{"price":150}}`, http.StatusOK},
		{"POST", "/rows", `{"values":{"name":"Table","price":300}}`, http.StatusCreated},
	} {
		code, body := call(member, c.method, c.path, c.body)
		if code != c.want {
			t.Errorf("%s %s %s: %d %s, want %d", c.method, c.path, c.body, code, body, c.want)
		}
		if strings.Contains(body, "cost") && code < 300 {
			t.Errorf("the answer carries a hidden column: %s", body)
		}
	}
	// A saved row the conditions hide is said so, not shown.
	if code, body := call(member, "POST", "/rows", `{"values":{"name":"No price"}}`); code != http.StatusCreated || !strings.Contains(body, `"shown":false`) {
		t.Errorf("a row outside the conditions: %d %s", code, body)
	}
	out := ctlOK(t, "table", "row", "ls", "products")
	has(t, out, "Chair", "150", "70", "Hidden", "-5", "Table", "300")
}

// The first-visit tour is remembered per account.
func TestWelcomedIsKept(t *testing.T) {
	f := ctlServer(t)
	// The profile is changed by the person, signed in, not by an API key.
	cookie := "welcome-session"
	if err := f.st.CreateSession(t.Context(), auth.HashToken(cookie), f.admin.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	me := func(method, body string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1/auth/me", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s /auth/me: %d", method, res.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		if u, ok := out["user"].(map[string]any); ok {
			return u
		}
		return out
	}
	if me("GET", "")["welcomed"] != false {
		t.Fatal("a new account starts as already welcomed")
	}
	me("PATCH", `{"welcomed":true}`)
	if u := me("GET", ""); u["welcomed"] != true || u["name"] != "Admin" {
		t.Fatalf("after the tour: %v", u)
	}
	me("PATCH", `{"name":"Ana"}`)
	if u := me("GET", ""); u["welcomed"] != true || u["name"] != "Ana" {
		t.Fatalf("changing the name lost it: %v", u)
	}
}

// A read-only API key reads an app but never writes through it: rows,
// forms and buttons all refuse it, even for a member and a public app.
func TestReadOnlyKeyCannotWriteThroughApps(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctlOK(t, "apply", "-f", write("t.yaml", "table: notes\ncolumns:\n  - { name: name, type: text }\n"))
	ctlOK(t, "table", "row", "create", "notes", "--set", "name=Keep")
	ctlOK(t, "apply", "-f", write("a.yaml", `app: Notes
slug: notes
access: public
pages:
  - title: Notes
    blocks:
      - { type: table, x: 0, y: 0, w: 12, h: 6, with: { table: notes, columns: "name", edit: true, add: true, delete: true } }
`))
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(t.Context(), f.admin.ID, "reader", token[:10], hash, []string{"api"}, true); err != nil {
		t.Fatal(err)
	}
	base := f.server + "/api/v1/apps/" + apps[0].ID
	block := base + "/blocks/" + apps[0].Pages[0].Sections[0].Blocks[0].ID
	call := func(method, url, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := call("GET", base, ""); code != http.StatusOK {
		t.Errorf("reading the app with a read-only key: %d", code)
	}
	for _, c := range [][3]string{
		{"DELETE", block + "/rows/1", ""},
		{"PATCH", block + "/rows/1", `{"values":{"name":"x"}}`},
		{"POST", block + "/rows", `{"values":{"name":"x"}}`},
		{"POST", block + "/submit", `{"values":{}}`},
		{"POST", block + "/press", `{}`},
	} {
		if code := call(c[0], c[1], c[2]); code != http.StatusForbidden {
			t.Errorf("%s %s with a read-only key: %d, want 403", c[0], c[1], code)
		}
	}
	has(t, ctlOK(t, "table", "row", "ls", "notes"), "Keep")
}

// The columns of a table block go with the titles its author gave, and only
// they can be changed there.
func TestTitlesOfColumns(t *testing.T) {
	s := newAppServer(t)
	a := s.app("internal", domain.AppBlock{ID: "b1", Type: "table", Props: map[string]any{"table": "orders", "edit": true, "columns": []any{"item", map[string]any{"column": "amount", "label": "Price"}}}},
		domain.AppBlock{ID: "b2", Type: "table", Props: map[string]any{"table": "orders", "columns": "item, paid"}})
	at := "/apps/" + a.ID + "/blocks/"
	if _, raw := s.do(s.member, "GET", at+"b1/data", nil); !strings.Contains(raw, `"columns":[{"name":"item","type":"text"},{"name":"amount","title":"Price","type":"number"}]`) || strings.Contains(raw, "paid") {
		t.Errorf("columns with a title: %s", raw)
	}
	if _, raw := s.do(s.member, "GET", at+"b2/data", nil); !strings.Contains(raw, `"columns":[{"name":"item","type":"text"},{"name":"paid","type":"boolean"}]`) {
		t.Errorf("columns by name: %s", raw)
	}
	if code, raw := s.do(s.member, "PATCH", at+"b1/rows/1", map[string]any{"values": map[string]any{"amount": 7}}); code != 200 {
		t.Errorf("a column with a title is changed: %d %s", code, raw)
	}
	if code, raw := s.do(s.member, "PATCH", at+"b1/rows/1", map[string]any{"values": map[string]any{"paid": false}}); code != 400 {
		t.Errorf("one the table does not show: %d %s", code, raw)
	}
}
