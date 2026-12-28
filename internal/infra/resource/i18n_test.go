package resource

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// infraI18nFile holds the pt-BR and es translations of the catalog's texts
// (kind, field, action and argument help, field labels), keyed by the
// English text; the interface reads it to show forms and actions.
const infraI18nFile = "../../ui/web/src/lib/i18n/infra.json"

// catalogTexts returns every text of the catalog the interface shows.
func catalogTexts() map[string]string {
	out := map[string]string{}
	add := func(s, where string) {
		if strings.TrimSpace(s) != "" {
			if _, ok := out[s]; !ok {
				out[s] = where
			}
		}
	}
	for _, k := range Kinds() {
		add(k.Help, k.Name)
		for _, f := range k.Fields {
			add(f.Label, k.Name+"."+f.Name+" label")
			add(f.Help, k.Name+"."+f.Name)
		}
		for _, a := range k.Actions {
			add(a.Help, k.Name+" "+a.Name)
			for _, f := range a.Args {
				add(f.Label, k.Name+" "+a.Name+"."+f.Name+" label")
				add(f.Help, k.Name+" "+a.Name+"."+f.Name)
			}
		}
	}
	files, _ := filepath.Glob("../../../templates/*.yaml")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		tpl, err := ParseTemplate(raw)
		if err != nil {
			panic(err)
		}
		add(tpl.Help, "template "+tpl.Name)
		for name, ask := range tpl.With {
			add(ask.Help, "template "+tpl.Name+"."+name)
		}
	}
	return out
}

func TestCatalogTextsAreTranslated(t *testing.T) {
	raw, err := os.ReadFile(infraI18nFile)
	if err != nil {
		t.Fatal(err)
	}
	var tr map[string][2]string
	if err := json.Unmarshal(raw, &tr); err != nil {
		t.Fatal(err)
	}
	texts := catalogTexts()
	var missing []string
	for s, where := range texts {
		if v, ok := tr[s]; !ok || v[0] == "" || v[1] == "" {
			missing = append(missing, where+": "+s)
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("no pt-BR/es text in infra.json for %s", m)
	}
	for s := range tr {
		if _, ok := texts[s]; !ok {
			t.Errorf("infra.json has a text the catalog no longer has: %q", s)
		}
	}
	for _, k := range Kinds() {
		for _, f := range k.Fields {
			if f.Label == "" {
				t.Errorf("%s.%s has no label", k.Name, f.Name)
			}
		}
		for _, a := range k.Actions {
			for _, f := range a.Args {
				if f.Label == "" {
					t.Errorf("%s %s.%s has no label", k.Name, a.Name, f.Name)
				}
			}
		}
	}
}

// The page names every kind (its tab, the "New …" button, its help) with
// texts of the interface's dictionary.
func TestKindsAreNamedInTheInterface(t *testing.T) {
	raw, err := os.ReadFile("../../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	dict := string(raw)
	for _, k := range Kinds() {
		for _, key := range []string{"kind." + k.Name, "kind." + k.Name + ".plural", "kind." + k.Name + ".help", "kind." + k.Name + ".new", "kind." + k.Name + ".none"} {
			if !strings.Contains(dict, `"`+key+`":`) {
				t.Errorf("dict.ts has no %s", key)
			}
		}
	}
}

// Every action's name (a button and a menu item) and every kind's plural (a
// menu item) has a label in the interface's dictionary.
func TestCatalogNamesHaveLabels(t *testing.T) {
	raw, err := os.ReadFile("../../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	dict := string(raw)
	has := func(key string) bool {
		return strings.Contains(dict, `"`+key+`":`) || strings.Contains(dict, `'`+key+`':`)
	}
	for _, k := range Kinds() {
		if !has("kind." + k.Name + ".plural") {
			t.Errorf("no label kind.%s.plural", k.Name)
		}
		for _, a := range k.Actions {
			if !has("infra.action." + a.Name) {
				t.Errorf("no label infra.action.%s (%s)", a.Name, k.Name)
			}
		}
	}
}

// Every reason a status may have is said in words by the interface.
func TestReasonsAreNamedInTheInterface(t *testing.T) {
	raw, err := os.ReadFile("../../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	reason := regexp.MustCompile(`(?:Reason: |Reason = |Reason, [\w.]+ = |State\w+, )"([A-Z]\w+)"|return "([A-Z]\w+)"$`)
	seen := 0
	err = filepath.WalkDir("..", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		for _, line := range strings.Split(string(src), "\n") {
			if m := reason.FindStringSubmatch(line); m != nil {
				seen++
				if code := m[1] + m[2]; !strings.Contains(string(raw), `"infra.reason.`+code+`":`) {
					t.Errorf("dict.ts has no infra.reason.%s (%s)", code, path)
				}
			}
		}
		return err
	})
	if err != nil || seen < 20 {
		t.Fatalf("read %d reasons: %v", seen, err)
	}
}
