package app

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/modules"
	"capivaraflow/internal/modules/modulestest"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
)

// Every official module loads next to its own steps:
// none is refused, and none takes a name the built-in steps use.
func TestOfficialModulesLoad(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	reg.RegisterCredential(native.Credentials()...)
	reg.RegisterCredential(core.Credentials()...)
	own := ownNames(reg)
	m := &modules.Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second),
		Reserved: func(id string) bool { return own[id] }}
	modulestest.InstallAll(t, m, os.DirFS("../../modules"))
	list := m.List()
	if len(list) == 0 {
		t.Fatal("there is no official module")
	}
	for _, in := range list {
		if in.Error != "" {
			t.Errorf("%s: %s", in.Module, in.Error)
		}
	}
}

// Every text a person reads from an official module (step names, help,
// settings, options, connection fields) has a pt-BR and an es version.
// The module brings them itself (locales/), so it needs nothing of the
// interface. Product names read the same everywhere: a text equal to its module's
// product or name needs none.
func TestOfficialModulesTranslated(t *testing.T) {
	reg := nodes.NewRegistry()
	m := &modules.Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second)}
	modulestest.InstallAll(t, m, os.DirFS("../../modules"))
	tr := map[string][]string{}
	pt, es := m.Texts("pt-BR"), m.Texts("es")
	for en := range pt {
		tr[en] = []string{pt[en], es[en]}
	}
	same := map[string]bool{}
	want := map[string]string{}
	add := func(s, where string) {
		if strings.TrimSpace(s) != "" && want[s] == "" {
			want[s] = where
		}
	}
	prose := func(s string) bool { return strings.Contains(s, " ") && !strings.ContainsAny(s, "{}/<*[,=!@") }
	var params func(ps []nodes.ParamSpec, where string)
	params = func(ps []nodes.ParamSpec, where string) {
		for _, p := range ps {
			w := where + "." + p.Name
			add(p.Label, w+" label")
			add(p.Description, w+" description")
			for _, o := range p.Options {
				add(o.Label, w+" option")
			}
			if prose(p.Placeholder) {
				add(p.Placeholder, w+" placeholder")
			}
			params(p.Fields, w)
		}
	}
	for _, in := range m.List() {
		same[in.Name], same[in.Product] = true, true
		add(in.Description, in.Module+" description")
	}
	for _, d := range reg.List() {
		add(d.DisplayName, d.Type+" name")
		add(d.Description, d.Type+" description")
		params(d.Params, d.Type)
	}
	for _, c := range reg.Credentials() {
		add(c.DisplayName, c.Name+" name")
		params(c.Fields, c.Name)
		if c.OAuth != nil {
			add(c.OAuth.Help, c.Name+" help")
		}
	}
	var missing []string
	for s, where := range want {
		if v := tr[s]; same[s] || (len(v) == 2 && v[0] != "" && v[1] != "") {
			continue
		}
		missing = append(missing, where+"\t"+s)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		if out := os.Getenv("MISSING_TEXTS"); out != "" {
			_ = os.WriteFile(out, []byte(strings.Join(missing, "\n")), 0o644)
		}
		t.Errorf("%d texts of official modules lack [pt-BR, es] versions in their locales/ folder:\n%s", len(missing), strings.Join(missing, "\n"))
	}
}
