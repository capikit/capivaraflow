package modules

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

type memChoices struct {
	on              map[string]bool
	used            map[string]int
	loadErr, useErr error
	saves           int
}

func (c *memChoices) Load() (map[string]bool, error) { return maps.Clone(c.on), c.loadErr }
func (c *memChoices) Save(m map[string]bool) error   { c.on, c.saves = m, c.saves+1; return nil }
func (c *memChoices) Used() (map[string]int, error)  { return c.used, c.useErr }

func shelfOf(t *testing.T, c Choices, names ...string) *Manager {
	t.Helper()
	files := fstest.MapFS{}
	for _, n := range names {
		files[n+"/module.yaml"] = &fstest.MapFile{Data: []byte("module: " + n + "\nversion: 1.0.0\nname: " + strings.ToUpper(n) +
			"\nhosts: [example.com]\nnodes:\n  - {type: say, displayName: Say, description: Says., request: {method: GET, url: 'https://example.com/'}}\n")}
	}
	m := &Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second), Included: files, Choices: c}
	if err := m.LoadAll(); err != nil {
		t.Fatal(err)
	}
	return m
}

func on(m *Manager) string {
	var out []string
	for _, in := range m.List() {
		_, there := m.Registry.Get(in.Module + ".say")
		if there != in.Installed {
			return in.Module + " says one thing and does another"
		}
		if in.Installed {
			out = append(out, in.Module)
		}
	}
	return strings.Join(out, " ")
}

// A server starts with the official modules something saved on it uses: none
// on a new one, and none lost on one that is updated.
func TestOfficialModulesWaitForAChoice(t *testing.T) {
	c := &memChoices{used: map[string]int{"echo.say": 1, "bird.say": 2, "echoes.say": 1}}
	m := shelfOf(t, c, "bird", "echo", "wind")
	if on(m) != "bird echo" {
		t.Fatalf("at the first start: %q", on(m))
	}
	// Once decided, what is used later changes nothing at a start; a module
	// that is new in this version is decided then.
	c.used = map[string]int{"wind.say": 1, "zoo.say": 1}
	if m = shelfOf(t, c, "bird", "echo", "wind", "zoo"); on(m) != "bird echo zoo" {
		t.Fatalf("after an update: %q", on(m))
	}
	saves := c.saves
	if m = shelfOf(t, c, "bird", "echo", "wind", "zoo"); c.saves != saves || on(m) != "bird echo zoo" {
		t.Fatalf("a plain restart decided again: %q", on(m))
	}
}

func TestOfficialModulesAreNotLostToAnError(t *testing.T) {
	for _, c := range []*memChoices{{loadErr: errors.New("busy")}, {useErr: errors.New("busy")}} {
		if m := shelfOf(t, c, "bird", "echo"); on(m) != "bird echo" || c.saves != 0 {
			t.Errorf("%v: %q, %d saves", c, on(m), c.saves)
		}
	}
}

func TestInstallAndRemoveOfficial(t *testing.T) {
	c := &memChoices{used: map[string]int{}}
	m := shelfOf(t, c, "bird", "echo")
	err := m.Registry.UnknownType("bird.say")
	if on(m) != "" || !strings.Contains(err.Error(), "BIRD, which is not installed") {
		t.Fatalf("%q %v", on(m), err)
	}
	if found := m.Registry.SearchShelved("says"); len(found) != 2 || found[0].Module != "BIRD" {
		t.Errorf("search: %v", found)
	}
	if _, err := m.InstallOfficial("cat"); err == nil {
		t.Error("installed a module that does not exist")
	}
	in, err := m.InstallOfficial("bird")
	if err != nil || !in.Installed || len(in.Adds) != 1 || on(m) != "bird" || !c.on["bird"] {
		t.Fatalf("install: %+v %v", in, err)
	}
	c.used["bird.say"] = 3
	if err := m.Remove("bird"); err == nil || !strings.Contains(err.Error(), "3 workflow(s)") {
		t.Fatalf("one in use was removed: %v", err)
	}
	delete(c.used, "bird.say")
	if err := m.Remove("bird"); err != nil || on(m) != "" || c.on["bird"] {
		t.Fatalf("remove: %v %q", err, on(m))
	}
	c.useErr = errors.New("busy")
	if _, err := m.InstallOfficial("echo"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("echo"); err == nil {
		t.Error("removed without knowing whether it is used")
	}
	c.loadErr = errors.New("busy")
	if _, err := m.InstallOfficial("bird"); err == nil || on(m) != "echo" {
		t.Errorf("installed without saving the choice: %v", err)
	}
}
