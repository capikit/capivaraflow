package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

func put(t *testing.T, dir, id, text string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(dir, id), 0o755)
	if err := os.WriteFile(filepath.Join(dir, id, "module.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A module written by hand in the folder is used without a restart, changes
// with its files, and what works is never lost to a mistake.
func TestFolderIsLoadedByItself(t *testing.T) {
	c := &memChoices{used: map[string]int{}}
	m := &Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second), Choices: c}
	if err := m.LoadAll(); err != nil {
		t.Fatal(err)
	}
	info := func() Info {
		if l := m.List(); len(l) == 1 {
			return l[0]
		}
		return Info{}
	}
	text := func(v string) string { return string(say("bird", v).Data) }

	put(t, m.Dir, "bird", text("1.0.0"))
	if m.Scan(false) || len(m.List()) != 0 {
		t.Fatal("taken while it may still be being copied")
	}
	put(t, m.Dir, "bird", text("1.0.0")+"# more\n")
	if m.Scan(false) {
		t.Fatal("taken while it was changing")
	}
	if !m.Scan(false) || info().Version != "1.0.0" || !info().Community {
		t.Fatalf("not taken: %+v", info())
	}
	if _, ok := m.Registry.Get("bird.say"); !ok {
		t.Fatal("its step cannot be used")
	}
	if m.Scan(false) || m.Scan(true) {
		t.Error("nothing changed")
	}

	put(t, m.Dir, "bird", "module: bird\nversion: [")
	if !m.Scan(true) || info().Version != "1.0.0" || !strings.Contains(info().Error, "still running") {
		t.Fatalf("a mistake: %+v", info())
	}
	if _, ok := m.Registry.Get("bird.say"); !ok || m.Scan(true) {
		t.Fatal("a mistake took the step away, or is told again and again")
	}
	put(t, m.Dir, "bird", strings.Replace(text("1.1.0"), "type: say", "type: sing", 1))
	if !m.Scan(true) || info().Version != "1.1.0" || info().Error != "" {
		t.Fatalf("mended: %+v", info())
	}
	_, old := m.Registry.Get("bird.say")
	if _, ok := m.Registry.Get("bird.sing"); !ok || old {
		t.Error("the steps are not those of the new version")
	}

	// Deleted while a workflow uses it, and then with nothing using it.
	c.used["bird.sing"] = 1
	aside := t.TempDir() + "/bird"
	_ = os.Rename(filepath.Join(m.Dir, "bird"), aside)
	if m.Scan(false) || !m.Scan(false) || !strings.Contains(info().Error, "deleted") || m.Scan(false) || m.Scan(true) {
		t.Fatalf("deleted while in use: %+v", info())
	}
	_ = os.Rename(aside, filepath.Join(m.Dir, "bird"))
	if m.Scan(false); !m.Scan(false) || info().Error != "" {
		t.Fatalf("put back: %+v", info())
	}
	c.used = map[string]int{}
	_ = os.RemoveAll(filepath.Join(m.Dir, "bird"))
	if m.Scan(false); !m.Scan(false) || len(m.List()) != 0 {
		t.Fatalf("deleted: %+v", m.List())
	}

	// One that never worked says why, and is forgotten with its folder.
	put(t, m.Dir, "cat", "module: dog")
	if !m.Scan(true) || info().Error == "" || m.Scan(true) {
		t.Fatalf("%+v", info())
	}
	_ = os.RemoveAll(filepath.Join(m.Dir, "cat"))
	if !m.Scan(true) || len(m.List()) != 0 {
		t.Fatalf("%+v", m.List())
	}
	if m.Dir += "/none"; m.Scan(true) {
		t.Error("a folder that is not there changed something")
	}
}

// A trigger an active workflow starts with is not taken away by an edit.
func TestFolderKeepsTriggersInUse(t *testing.T) {
	m := &Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second), InUse: func([]string) int { return 2 }}
	put(t, m.Dir, "bird", string(say("bird", "1.0.0").Data)+"triggers:\n  - {type: sung, displayName: Sung, description: d, signature: {scheme: none}, output: [{name: a}], events: e.js}\n")
	_ = os.WriteFile(m.Dir+"/bird/e.js", []byte("function execute() { return [] }"), 0o644)
	if err := m.LoadAll(); err != nil || len(m.List()) != 1 || m.List()[0].Error != "" {
		t.Fatalf("%+v", m.List())
	}
	put(t, m.Dir, "bird", string(say("bird", "1.1.0").Data))
	if m.Scan(true); !strings.Contains(m.List()[0].Error, "2 active workflow(s)") || m.List()[0].Version != "1.0.0" {
		t.Errorf("%+v", m.List()[0])
	}
}

// Files changed under an official module are not the official module.
func TestFolderOfAnOfficialModule(t *testing.T) {
	s := newShop(t, "", "bird", "echo")
	c := &memChoices{on: map[string]bool{"echo": false}, used: map[string]int{}}
	s.Choices = c
	s.install("bird")
	put(t, s.Dir, "bird", strings.Replace(string(say("bird", "1.0.0").Data), "Says.", "Says more.", 1))
	if !s.Scan(true) || !strings.Contains(s.info("bird").Error, "signed list") {
		t.Fatalf("%+v", s.info("bird"))
	}
	if n, _ := s.reg.Get("bird.say"); n.Descriptor().Description != "Says." {
		t.Error("the changed files are used")
	}
	// A newer list meanwhile does not take it away, and brings it whole again.
	s.files["echo/module.yaml"] = say("echo", "1.1.0")
	s.publish()
	if changed, err := s.Sync(t.Context()); err != nil || !changed || s.info("bird").Error != "" || !s.info("bird").Installed {
		t.Fatalf("%+v %v", s.info("bird"), err)
	}
	if _, err := os.Stat(s.Dir + "/.replaced-bird/module.yaml"); err != nil {
		t.Error("the person's files were thrown away")
	}

	// A folder of one's own under an official name is told, and can be removed.
	put(t, s.Dir, "echo", string(say("echo", "9.0.0").Data))
	s.Scan(true)
	told := false
	for _, in := range s.List() {
		told = told || in.Module == "echo" && strings.Contains(in.Error, "signed list")
	}
	if _, ok := s.reg.Get("echo.say"); ok || !told {
		t.Errorf("used: %v, told: %v", ok, told)
	}
	if err := s.Remove("echo"); err != nil || s.info("echo").Error != "" {
		t.Errorf("%+v %v", s.info("echo"), err)
	}

	// Its folder deleted with nothing using it: back to the list.
	_ = os.RemoveAll(s.Dir + "/bird")
	if !s.Scan(true) || s.info("bird").Installed || c.on["bird"] || s.reg.ShelvedModule("bird.say") != "BIRD" {
		t.Errorf("%+v", s.info("bird"))
	}
}
