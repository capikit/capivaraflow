package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/modules"
	"capivaraflow/internal/update"
)

// A module that changed without a new version, or whose version was not
// recorded, would not reach any server.
func TestVersionsAreRecorded(t *testing.T) {
	b, err := os.ReadFile("../../modules/versions.json")
	if err != nil {
		t.Fatal(err)
	}
	var l modules.Ledger
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	templates, err := readTemplates("../../templates")
	if err != nil || len(templates) == 0 {
		t.Fatalf("templates: %v %v", templates, err)
	}
	changed, err := l.Note(os.DirFS("../../modules"), templates)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) > 0 {
		t.Fatalf("run make modules: %s changed", strings.Join(changed, ", "))
	}
}

func TestNotePackAndDev(t *testing.T) {
	tree, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	_ = os.Mkdir(tree+"/bird", 0o755)
	write := func(version string) {
		_ = os.WriteFile(tree+"/bird/module.yaml", []byte("module: bird\nversion: "+version+"\nname: Bird\nhosts: [example.com]\nnodes:\n  - {type: say, displayName: Say, description: Says., request: {method: GET, url: 'https://example.com/'}}\n"), 0o644)
	}
	write("1.0.0")
	if err := run(tree, []string{"pack", out}); err == nil {
		t.Error("packed a version that is not recorded")
	}
	if err := run(tree, []string{"note"}); err != nil {
		t.Fatal(err)
	}
	if err := run(tree, []string{"pack", out}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"bird-1.0.0.zip", ListFile} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Error(err)
		}
	}
	write("1.1.0")
	if err := run(tree, []string{"dev", out}); err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(out + "/key.pub")
	key, err := update.PublicKey(string(pub))
	if err != nil {
		t.Fatal(err)
	}
	signed, _ := os.ReadFile(filepath.Join(out, modules.CatalogFile))
	c, err := modules.OpenCatalog(key, signed)
	if err != nil || c.Modules[0].Versions[0].Version != "1.1.0" {
		t.Errorf("%+v %v", c, err)
	}
	if err := run(tree, nil); err == nil {
		t.Error("no command")
	}
	// The templates beside the modules go in the same list, each in a file
	// of its name.
	folder := filepath.Join(filepath.Dir(tree), "templates")
	_ = os.Mkdir(folder, 0o755)
	postgres, err := os.ReadFile("../../templates/postgres.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(folder+"/postgres.yaml", postgres, 0o644)
	if err := run(tree, []string{"pack", out}); err == nil {
		t.Error("packed templates that are not recorded")
	}
	if err := run(tree, []string{"note"}); err != nil {
		t.Fatal(err)
	}
	if err := run(tree, []string{"pack", out}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, ListFile)); !strings.Contains(string(b), `"templates":{"postgres":"`) {
		t.Errorf("the list has no templates: %.200s", b)
	}
	_ = os.WriteFile(folder+"/other.yaml", postgres, 0o644)
	if err := run(tree, []string{"note"}); err == nil {
		t.Error("a file with another name than its template's was taken")
	}
	_ = os.Remove(folder + "/other.yaml")
	_ = os.WriteFile(tree+"/versions.json", []byte("{"), 0o644)
	if err := run(tree, []string{"note"}); err == nil {
		t.Error("a broken record was read")
	}
}
