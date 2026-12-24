package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checked = `module: shop
version: 1.0.0
name: Shop
description: Orders.
hosts: [api.example.com]
nodes:
  - type: list
    displayName: List orders
    description: The orders.
    params:
      - {name: page, label: Page, type: number}
    request: {method: GET, url: "https://api.example.com/orders"}
  - type: sum
    displayName: Sum orders
    description: Their total.
    script: sum.js
`

func TestCheckDir(t *testing.T) {
	good := map[string]string{"module.yaml": checked, "sum.js": "function execute(input) { return {} }"}
	with := func(from, to string) map[string]string {
		if !strings.Contains(checked, from) {
			t.Fatalf("%q is not in the example", from)
		}
		return map[string]string{"module.yaml": strings.Replace(checked, from, to, 1), "sum.js": good["sum.js"]}
	}
	none := func(string) bool { return false }
	for _, c := range []struct {
		folder string
		files  map[string]string
		want   string
	}{
		{"shop", good, ""},
		{"store", good, "same name"},
		{"shop", map[string]string{}, "no module.yaml"},
		{"shop", map[string]string{"module.yaml": checked}, "sum.js"},
		{"shop", map[string]string{"module.yaml": checked, "sum.js": "function execute( {"}, "syntax error"},
		{"shop", map[string]string{"module.yaml": checked, "sum.js": "function run() {}"}, "no function execute"},
		{"shop", with("displayName: Sum", "displayNmae: Sum"), `line 14, step "sum": unknown field "displayNmae"; did you mean "displayName"?`},
		{"shop", with("label: Page", "wrongest: Page"), `line 11, step "list": unknown field "wrongest"; it takes `},
		{"shop", with("version: 1.0.0", "version: 1.0"), `line 2: 1.0 must be text: write it in quotes, "1.0"`},
		{"shop", with("hosts: [api.example.com]", "hosts: api.example.com"), "line 5: this must be a list"},
		{"shop", with("hosts: [api.example.com]", "hosts: [[api.example.com]]"), "line 5: this must be text"},
		{"shop", with(`{method: GET, url: "https://api.example.com/orders"}`, "GET"), `line 12, step "list": this must be a group`},
		{"shop", with("type: number", "type: number, required: 3"), "line 11, step \"list\": this must be true or false"},
		{"shop", with("    script: sum.js", "    script: sum.js\n    maxMinutes: long"), "this must be a whole number"},
		{"shop", with("    description: Their total.\n", ""), `node "sum" (line 13): displayName and description`},
		{"shop", with("    script: sum.js", "    script: sum.js\n    as: old.sum"), "only for official"},
		{"notion", with("module: shop", "module: notion"), "official module"},
	} {
		dir := filepath.Join(t.TempDir(), c.folder)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for f, text := range c.files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, err := CheckDir(dir, none, []byte(`{"modules":{"notion":[]}}`))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	if _, err := CheckDir(filepath.Join(t.TempDir(), "none"), none, nil); err == nil {
		t.Error("a folder that does not exist")
	}
	dir := filepath.Join(t.TempDir(), "shop")
	_ = os.Mkdir(dir, 0o755)
	for f, text := range good {
		_ = os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644)
	}
	if _, err := CheckDir(dir, func(id string) bool { return id == "shop" }, []byte("{}")); err == nil || !strings.Contains(err.Error(), "own steps") {
		t.Error(err)
	}
}
