package modules

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"aead.dev/minisign"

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

// official makes m install from a signed list of the modules in files, as a
// server that already downloaded it, and answers what the source serves.
func official(t *testing.T, m *Manager, files fs.FS) MemSource {
	t.Helper()
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	src := MemSource{}
	m.Key, m.Source = pub, src
	publish(t, src, priv, files, &Ledger{})
	return src
}

func publish(t *testing.T, src MemSource, key minisign.PrivateKey, files fs.FS, l *Ledger) {
	t.Helper()
	if _, err := l.Note(files, nil); err != nil {
		t.Fatal(err)
	}
	c, packages, err := Pack(files, nil, *l)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(src, packages)
	if src[CatalogFile], err = c.Sign(key); err != nil {
		t.Fatal(err)
	}
}

func say(name, version string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("module: " + name + "\nversion: " + version + "\nname: " + strings.ToUpper(name) +
		"\nhosts: [example.com]\nnodes:\n  - {type: say, displayName: Say, description: Says., request: {method: GET, url: 'https://example.com/'}}\n")}
}

func shelfOf(t *testing.T, dir string, c Choices, names ...string) *Manager {
	t.Helper()
	files := fstest.MapFS{}
	for _, n := range names {
		files[n+"/module.yaml"] = say(n, "1.0.0")
	}
	m := &Manager{Dir: dir, Registry: nodes.NewRegistry(), JS: script.New(time.Second), Choices: c}
	official(t, m, files)
	if err := m.LoadAll(); err != nil {
		t.Fatal(err)
	}
	return m
}

func syncNow(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := m.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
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
// on a new one, and none lost on one that had them built in.
func TestOfficialModulesWaitForAChoice(t *testing.T) {
	dir := t.TempDir()
	c := &memChoices{used: map[string]int{"echo.say": 1, "bird.say": 2, "echoes.say": 1}}
	m := shelfOf(t, dir, c, "bird", "echo", "wind")
	if !m.Waiting() || len(m.List()) != 0 {
		t.Fatalf("before the list: %+v", m.List())
	}
	if err := m.Registry.UnknownType("echo.say"); !strings.Contains(err.Error(), "not downloaded yet") {
		t.Errorf("before the list: %v", err)
	}
	if syncNow(t, m); on(m) != "bird echo" {
		t.Fatalf("at the first start: %q", on(m))
	}
	// Once decided, what is used later changes nothing; a module that is new
	// in the list is decided then.
	c.used = map[string]int{"wind.say": 1, "zoo.say": 1}
	os.Remove(dir + "/" + CatalogFile) // the other key of this test's next list
	m = shelfOf(t, dir, c, "bird", "echo", "wind", "zoo")
	if syncNow(t, m); on(m) != "bird echo zoo" {
		t.Fatalf("after an update: %q", on(m))
	}
	saves := c.saves
	again := &Manager{Dir: dir, Registry: nodes.NewRegistry(), JS: m.JS, Source: MemSource{}, Key: m.Key, Choices: c}
	if err := again.LoadAll(); err != nil || on(again) != "bird echo zoo" {
		t.Fatalf("a restart without a source: %q %v", on(again), err)
	}
	if again.Waiting() {
		// wind.say is used, but was left out on purpose
		delete(c.used, "wind.say")
	}
	if again.Waiting() {
		t.Error("it waits for something it has")
	}
	if _, err := again.Sync(t.Context()); err == nil || again.Problem() == "" || on(again) != "bird echo zoo" || c.saves != saves {
		t.Fatalf("an unreachable source: %v %q", err, on(again))
	}
}

func TestOfficialModulesAreNotDecidedOnAnError(t *testing.T) {
	for _, c := range []*memChoices{{loadErr: errors.New("busy")}, {useErr: errors.New("busy")}} {
		m := shelfOf(t, t.TempDir(), c, "bird", "echo")
		if _, err := m.Sync(t.Context()); err == nil || c.saves != 0 {
			t.Errorf("%v: %v, %d saves", c, err, c.saves)
		}
	}
	if m := shelfOf(t, t.TempDir(), &memChoices{useErr: errors.New("busy")}, "bird"); !m.Waiting() {
		t.Error("not knowing what is used, it does not wait")
	}
}

func TestInstallAndRemoveOfficial(t *testing.T) {
	c, ctx := &memChoices{used: map[string]int{}}, t.Context()
	m := shelfOf(t, t.TempDir(), c, "bird", "echo")
	if _, err := m.InstallOfficial(ctx, "bird"); !errors.Is(err, errNoList) {
		t.Fatalf("installed without the list: %v", err)
	}
	syncNow(t, m)
	err := m.Registry.UnknownType("bird.say")
	if on(m) != "" || !strings.Contains(err.Error(), "BIRD, which is not installed") {
		t.Fatalf("%q %v", on(m), err)
	}
	if found := m.Registry.SearchShelved("says"); len(found) != 2 || found[0].Module != "BIRD" {
		t.Errorf("search: %v", found)
	}
	if _, err := m.InstallOfficial(ctx, "cat"); err == nil {
		t.Error("installed a module that does not exist")
	}
	if err := m.Remove("bird"); err == nil {
		t.Error("removed one that is not installed")
	}
	in, err := m.InstallOfficial(ctx, "bird")
	if err != nil || !in.Installed || !in.Included || in.Community || len(in.Adds) != 1 || on(m) != "bird" || !c.on["bird"] {
		t.Fatalf("install: %+v %v", in, err)
	}
	if again, err := m.InstallOfficial(ctx, "bird"); err != nil || again.InstalledAt != in.InstalledAt || again.Previous != "" {
		t.Errorf("installing it twice: %+v %v", again, err)
	}
	c.used["bird.say"] = 3
	if err := m.Remove("bird"); err == nil || !strings.Contains(err.Error(), "3 workflow(s)") {
		t.Fatalf("one in use was removed: %v", err)
	}
	delete(c.used, "bird.say")
	if err := m.Remove("bird"); err != nil || on(m) != "" || c.on["bird"] || len(m.List()) != 2 {
		t.Fatalf("remove: %v %q", err, on(m))
	}
	if m.Registry.ShelvedModule("bird.say") != "BIRD" {
		t.Error("it is not back in the list")
	}
	c.useErr = errors.New("busy")
	if _, err := m.InstallOfficial(ctx, "echo"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("echo"); err == nil {
		t.Error("removed without knowing whether it is used")
	}
	c.loadErr = errors.New("busy")
	if _, err := m.InstallOfficial(ctx, "bird"); err == nil || on(m) != "echo" {
		t.Errorf("installed without saving the choice: %v", err)
	}
}
