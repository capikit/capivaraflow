package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Every setting of a block is either one its picture on the page is made of
// or one the server keeps: a new one has to be put on one of the two sides.
func TestSettingsOfABlockAreOnOneSide(t *testing.T) {
	kept := map[string][]string{
		"stat":   {"table", "op", "column", "spark", "where"},
		"gauge":  {"table", "op", "column", "where"},
		"table":  {"table", "columns", "sort", "desc", "limit", "where", "edit", "add", "remove"},
		"chart":  {"table", "x", "by", "y", "op", "series", "limit", "where"},
		"list":   {"table", "sort", "desc", "limit", "where"},
		"form":   {"fields", "table", "workflow", "success"}, // each field goes without what is not drawn
		"button": {"workflow", "success"},
		"video":  {"volume", "file", "table", "column", "titleColumn", "where", "list", "download"},
	}
	for _, typ := range domain.AppBlockTypes {
		drawn, ok := drawnFrom[typ]
		if !ok {
			t.Errorf("%s: say in drawnFrom what its picture is made of", typ)
		}
		for _, k := range domain.AppBlockProps[typ] {
			if slices.Contains(drawn, k) == slices.Contains(kept[typ], k) {
				t.Errorf("%s: the setting %q is drawn or kept by the server, one of the two", typ, k)
			}
		}
	}
}

// Whoever only opens an app gets its page as it is drawn; whoever edits it
// gets it as it was saved.
func TestAppAsItsVisitorsSeeIt(t *testing.T) {
	s := newAppServer(t)
	hidden := domain.AppStyle{Hide: []string{"desktop", "phone", "tablet"}}
	where := []any{map[string]any{"column": "paid", "op": "ne", "value": true}}
	var a domain.App
	s.ok("POST", "/apps", domain.App{Name: "Harbor Coffee", Slug: "inner-name", Access: domain.AppPublic, Pages: []domain.AppPage{{
		Title: "Home", Group: "Shop", Summary: "What is open",
		Filters: []domain.AppFilter{{Kind: "select", Column: "item", Table: "orders"}, {Kind: "period"}},
		Sections: []domain.AppSection{
			{Name: "Top of the shop", Blocks: []domain.AppBlock{
				{ID: "b-open", Type: "stat", X: 0, W: 3, H: 3, Props: map[string]any{"table": "orders", "where": where, "prefix": "R$ "}},
				{ID: "b-list", Type: "table", X: 3, W: 9, H: 6, Props: map[string]any{"table": "orders", "columns": "item, amount", "title": "Orders"}},
				{ID: "b-form", Type: "form", Y: 6, W: 6, H: 6, Props: map[string]any{"table": "orders", "workflow": "inner-sync", "success": "Thank you",
					"fields": []any{map[string]any{"column": "item", "type": "text", "required": true, "note": "ask Bruno Reis"}}}},
				{ID: "b-press", Type: "button", Y: 12, W: 3, H: 2, Props: map[string]any{"label": "Call", "workflow": "inner-sync"}},
				{ID: "b-half", Type: "chart", Y: 14, W: 6, H: 6, Props: map[string]any{"table": "orders"}},
				{ID: "b-draft", Type: "text", Y: 20, W: 6, H: 2, Props: map[string]any{"text": "for later"}, Style: hidden},
				{ID: "b-away", Type: "table", Y: 22, W: 6, H: 2, Props: map[string]any{"table": "orders"}, Style: hidden},
			}},
			{Name: "Next year", Style: hidden, Blocks: []domain.AppBlock{{ID: "b-next", Type: "heading", Props: map[string]any{"text": "next year"}}}},
		}}}}, &a)

	code, raw := s.do("", "GET", "/apps/"+a.ID, nil)
	if code != http.StatusOK {
		t.Fatalf("a visitor: %d %s", code, raw)
	}
	for _, kept := range []string{"where", "paid", "inner-sync", "inner-name", `"orders"`, "for later", "next year", "Next year", "Top of the shop", "ask Bruno", "Thank you", "b-draft", "b-away"} {
		if strings.Contains(raw, kept) {
			t.Errorf("the page of a visitor has %q: %s", kept, raw)
		}
	}
	type block struct {
		ID    string         `json:"id"`
		Props map[string]any `json:"props"`
		Ready *bool          `json:"ready"`
	}
	var seen struct {
		Name    string `json:"name"`
		CanEdit bool   `json:"canEdit"`
		Pages   []struct {
			Title, Group, Summary string
			Filters               []domain.AppFilter
			Sections              []struct{ Blocks []block }
		} `json:"pages"`
	}
	if err := json.Unmarshal([]byte(raw), &seen); err != nil || len(seen.Pages) != 1 || len(seen.Pages[0].Sections) != 1 {
		t.Fatalf("%v: %s", err, raw)
	}
	p := seen.Pages[0]
	if seen.Name != "Harbor Coffee" || seen.CanEdit || p.Group != "Shop" || p.Summary != "What is open" {
		t.Errorf("the page: %+v", seen)
	}
	if len(p.Filters) != 2 || p.Filters[0].Label != "Item" || p.Filters[1].Default != "30d" {
		t.Errorf("the filters: %+v", p.Filters)
	}
	blocks := map[string]block{}
	for _, b := range p.Sections[0].Blocks {
		blocks[b.ID] = b
	}
	if b := blocks["b-open"]; b.Props["label"] != "Orders" || b.Props["prefix"] != "R$ " || b.Ready == nil || !*b.Ready {
		t.Errorf("the number: %+v", b)
	}
	if b := blocks["b-half"]; b.Ready == nil || *b.Ready {
		t.Errorf("a block that is not finished says so: %+v", b)
	}
	if f, _ := blocks["b-form"].Props["fields"].([]any); len(f) != 1 || f[0].(map[string]any)["column"] != "item" || f[0].(map[string]any)["required"] != true {
		t.Errorf("the form: %+v", blocks["b-form"])
	}

	// The page still works from it: what a block shows is asked for by its id.
	if code, raw := s.do("", "GET", "/apps/"+a.ID+"/blocks/b-open/data", nil); code != http.StatusOK || !strings.Contains(raw, `"value":2`) {
		t.Errorf("the number: %d %s", code, raw)
	}
	if code, raw := s.do("", "GET", "/apps/"+a.ID+"/filters/"+p.Filters[0].ID+"/options", nil); code != http.StatusOK || !strings.Contains(raw, "Espresso") {
		t.Errorf("the choices of the filter: %d %s", code, raw)
	}
	// What is hidden everywhere is there for its authors alone.
	for who, want := range map[string]int{"": http.StatusNotFound, s.member: http.StatusOK} {
		if code, raw := s.do(who, "GET", "/apps/"+a.ID+"/blocks/b-away/data", nil); code != want {
			t.Errorf("the block hidden on every screen: %d, want %d: %s", code, want, raw)
		}
	}

	// A member who edits gets the whole of it.
	_, raw = s.do(s.member, "GET", "/apps/"+a.ID, nil)
	for _, want := range []string{"where", "inner-sync", "for later", "Next year", `"canEdit":true`, `"signedIn":true`} {
		if !strings.Contains(raw, want) {
			t.Errorf("who edits the app does not get %q: %s", want, raw)
		}
	}
	// One who only looks gets the page of a visitor.
	viewer := &domain.User{Email: "ana@example.com", Name: "Ana Lima"}
	if err := s.st.CreateUser(t.Context(), viewer); err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertMember(t.Context(), s.ws, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	_, raw = s.do(s.key(t, viewer.ID, "ana"), "GET", "/apps/"+a.ID, nil)
	if strings.Contains(raw, "inner-sync") || !strings.Contains(raw, `"signedIn":true`) {
		t.Errorf("a member who does not edit: %s", raw)
	}
}

// A block whose data cannot be read says why to the members of the workspace
// and only that to a visitor.
func TestVisitorDoesNotReadDataErrors(t *testing.T) {
	s := newAppServer(t)
	a := s.app(domain.AppPublic, domain.AppBlock{ID: "b1", Type: "table", Props: map[string]any{"table": "orders", "columns": "margin"}},
		domain.AppBlock{ID: "b2", Type: "form", Props: map[string]any{"table": "orders", "fields": []any{map[string]any{"column": "amount"}}}})
	read := func(who string) (int, string) { return s.do(who, "GET", "/apps/"+a.ID+"/blocks/b1/data", nil) }
	if code, raw := read(s.member); code != http.StatusBadRequest || !strings.Contains(raw, "margin") {
		t.Errorf("a member: %d %s", code, raw)
	}
	if code, raw := read(""); code != http.StatusServiceUnavailable || strings.Contains(raw, "margin") || !strings.Contains(raw, `"unavailable"`) {
		t.Errorf("a visitor: %d %s", code, raw)
	}
	send := func(who string) (int, string) {
		return s.do(who, "POST", "/apps/"+a.ID+"/blocks/b2/submit", map[string]any{"values": map[string]any{"amount": "a lot"}})
	}
	if code, raw := send(s.member); code != http.StatusBadRequest || !strings.Contains(raw, "amount") {
		t.Errorf("a member's form: %d %s", code, raw)
	}
	if code, raw := send(""); code != http.StatusServiceUnavailable || strings.Contains(raw, "amount") {
		t.Errorf("a visitor's form: %d %s", code, raw)
	}
}
