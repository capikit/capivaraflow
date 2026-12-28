package api

import (
	"net/http"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// A block being edited shows its rows before its app is saved: the server
// answers for the block as it is sent, narrowed by the filters sent along,
// and keeps the app as it was.
func TestPreviewOfABlockNotSaved(t *testing.T) {
	s := newAppServer(t)
	a := s.app("internal")
	path := "/workspaces/" + s.ws + "/apps/" + a.ID + "/preview"
	block := func(typ string, props map[string]any) map[string]any {
		return map[string]any{"block": map[string]any{"id": "new", "type": typ, "props": props},
			"filters": []map[string]any{{"id": "f1", "kind": "search", "column": "item"}, {"id": "f2", "kind": "select", "column": ""}}}
	}
	for _, c := range []struct {
		name, query string
		body        any
		code        int
		want        string
	}{
		{"a table", "", block("table", map[string]any{"table": "orders", "columns": "item"}), 200, "Cheese bread"},
		{"with a filter of its page", "?f.f1=espresso", block("table", map[string]any{"table": "orders", "columns": "item"}), 200, `"total":1`},
		{"what people may do in it", "", block("table", map[string]any{"table": "orders", "edit": true}), 200, `"can":["edit"]`},
		{"a number", "", block("stat", map[string]any{"table": "orders", "op": "sum", "column": "amount"}), 200, `"value":20`},
		{"no table yet", "", block("list", nil), 200, `"empty":true`},
		{"a table that is not there", "", block("table", map[string]any{"table": "orderz"}), 404, "orderz"},
		{"the choices of a filter", "", map[string]any{"filter": domain.AppFilter{Kind: "select", Column: "item", Table: "orders"}}, 200, "Filter coffee"},
		{"a filter with no column yet", "", map[string]any{"filter": domain.AppFilter{Kind: "select", Table: "orders"}}, 200, `"options":null`},
		{"a video", "", block("video", map[string]any{"volume": "films", "file": "a.mp4"}), 400, "saved app"},
		{"nothing", "", map[string]any{}, 400, "send the block"},
	} {
		if code, body := s.do(s.member, "POST", path+c.query, c.body); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s; want %d with %s", c.name, code, body, c.code, c.want)
		}
	}
	if code, body := s.do(s.member, "POST", "/workspaces/"+s.ws+"/apps/other/preview", block("table", nil)); code != http.StatusNotFound {
		t.Errorf("an app that is not there: %d %s", code, body)
	}
	// Members of the workspace only, whoever may open the app.
	s.ok("PUT", "/apps/"+a.ID, domain.App{Name: a.Name, Slug: a.Slug, Access: "public", Pages: a.Pages}, nil)
	stranger := &domain.User{Email: "other@example.com", Name: "Other"}
	if err := s.st.CreateUser(t.Context(), stranger); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]int{"": http.StatusUnauthorized, s.key(t, stranger.ID, "other"): http.StatusNotFound} {
		if code, body := s.do(who, "POST", path, block("table", map[string]any{"table": "orders"})); code != want {
			t.Errorf("someone from outside: %d %s, want %d", code, body, want)
		}
	}
	var now domain.App
	s.ok("GET", "/apps/"+a.ID, nil, &now)
	if n := len(now.Pages[0].AllBlocks()); n != 0 {
		t.Errorf("a preview saved %d blocks", n)
	}
}
