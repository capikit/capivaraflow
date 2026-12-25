package modules

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"aead.dev/minisign"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

type shop struct {
	*Manager
	t     *testing.T
	src   MemSource
	key   minisign.PrivateKey
	led   Ledger
	files fstest.MapFS
	reg   *nodes.Registry
}

// newShop is a server and the source of its official modules.
func newShop(t *testing.T, version string, names ...string) *shop {
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := &shop{t: t, src: MemSource{}, key: priv, files: fstest.MapFS{}, reg: nodes.NewRegistry()}
	s.Manager = &Manager{Dir: t.TempDir(), Registry: s.reg, JS: script.New(time.Second), Source: s.src, Key: pub, Version: version}
	for _, n := range names {
		s.files[n+"/module.yaml"] = say(n, "1.0.0")
	}
	s.publish()
	syncNow(t, s.Manager)
	return s
}

func (s *shop) publish() { publish(s.t, s.src, s.key, s.files, &s.led) }

func (s *shop) info(id string) Info {
	for _, in := range s.List() {
		if in.Module == id {
			return in
		}
	}
	return Info{}
}

func (s *shop) install(id string) Info {
	s.t.Helper()
	in, err := s.InstallOfficial(s.t.Context(), id)
	if err != nil {
		s.t.Fatal(err)
	}
	return in
}

// A module gets a new version without a new capivaraflow, and goes back.
func TestUpdateAndRollBackOfficial(t *testing.T) {
	s := newShop(t, "v0.2.0", "bird")
	s.install("bird")
	s.files["bird/module.yaml"] = say("bird", "1.1.0")
	s.publish()
	syncNow(t, s.Manager)
	if in := s.info("bird"); in.Version != "1.0.0" || in.Update != "1.1.0" || !in.Installed {
		t.Fatalf("the new version is not offered: %+v", in)
	}
	if in := s.install("bird"); in.Version != "1.1.0" || in.Update != "" || in.Previous != "1.0.0" {
		t.Fatalf("updated: %+v", in)
	}
	back, err := s.Rollback("bird")
	if err != nil || back.Version != "1.0.0" || back.Previous != "1.1.0" || back.Update != "1.1.0" || !back.Included {
		t.Fatalf("back: %+v %v", back, err)
	}
	// The same after a restart, with nothing to download from.
	again := &Manager{Dir: s.Dir, Registry: nodes.NewRegistry(), JS: s.JS, Source: MemSource{}, Key: s.Key}
	if err := again.LoadAll(); err != nil || again.List()[0].Version != "1.0.0" || again.List()[0].Previous != "1.1.0" {
		t.Fatalf("after a restart: %+v %v", again.List(), err)
	}
	if in, err := s.Rollback("bird"); err != nil || in.Version != "1.1.0" {
		t.Fatalf("forward again: %+v %v", in, err)
	}
	if err := s.Remove("bird"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rollback("bird"); err == nil {
		t.Error("a removed module went back to a version")
	}
	if left, _ := os.ReadDir(filepath.Join(s.Dir, previousDir)); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestModuleThatNeedsANewerServer(t *testing.T) {
	needs := func(v, need string) *fstest.MapFile {
		f := say("bird", v)
		return &fstest.MapFile{Data: append(f.Data, "needs: "+need+"\n"...)}
	}
	s := newShop(t, "v0.2.0", "echo")
	s.files["bird/module.yaml"] = needs("2.0.0", "0.3.0")
	s.publish()
	syncNow(t, s.Manager)
	if in := s.info("bird"); in.Needs != "0.3.0" || in.Installed || in.Error != "" || in.Name != "BIRD" {
		t.Fatalf("%+v", in)
	}
	if _, err := s.InstallOfficial(t.Context(), "bird"); err == nil || !strings.Contains(err.Error(), "0.3.0 or later") {
		t.Fatalf("installed: %v", err)
	}
	// One that has the module keeps the newest version it can run.
	s.files["echo/module.yaml"] = &fstest.MapFile{Data: append(say("echo", "2.0.0").Data, "needs: 0.3.0\n"...)}
	s.publish()
	syncNow(t, s.Manager)
	if in := s.install("echo"); in.Version != "1.0.0" || in.Update != "" {
		t.Errorf("%+v", in)
	}
	// The same rule for a module from elsewhere.
	if _, err := s.InstallArchive(zipOf(t, map[string]string{"module.yaml": string(say("wind", "1.0.0").Data) + "needs: 0.3.0\n"}), "", "owner/repo"); err == nil {
		t.Error("a community module for a newer server was installed")
	}
	if _, err := Parse(append(say("wind", "1.0.0").Data, "needs: soon\n"...)); err == nil {
		t.Error("needs: soon was accepted")
	}
}

// Only what the signed list says is installed, or loaded, as official.
func TestOnlyTheSignedListIsOfficial(t *testing.T) {
	s := newShop(t, "", "bird", "echo")
	s.src["bird-1.0.0.zip"] = zipOf(t, map[string]string{"module.yaml": strings.Replace(string(say("bird", "1.0.0").Data), "Says.", "Says more.", 1)})
	if _, err := s.InstallOfficial(t.Context(), "bird"); err == nil || !strings.Contains(err.Error(), "signed list") || s.info("bird").Installed {
		t.Fatalf("a changed package was installed: %v", err)
	}
	s.src["bird-1.0.0.zip"] = []byte("no zip")
	if _, err := s.InstallOfficial(t.Context(), "bird"); err == nil {
		t.Fatal("rubbish was installed")
	}
	s.install("echo")

	// A folder that says it is official and is not.
	dir := filepath.Join(s.Dir, "bird")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(dir+"/module.yaml", say("bird", "9.0.0").Data, 0o644)
	_ = os.WriteFile(dir+"/"+sourceFile, []byte(`{"official":true}`), 0o644)
	if err := s.LoadAll(); err != nil || s.info("bird").Installed {
		t.Fatalf("it was loaded: %+v %v", s.info("bird"), err)
	}
	if _, ok := s.reg.Get("bird.say"); ok {
		t.Fatal("its step can be used")
	}
	if _, err := s.InstallArchive(zipOf(t, map[string]string{"module.yaml": string(say("bird", "9.0.0").Data)}), "", "owner/repo"); err == nil || !strings.Contains(err.Error(), "official") {
		t.Fatalf("installed under an official name: %v", err)
	}

	// A list that is older, signed by someone else, or not one at all.
	older := s.src[CatalogFile]
	s.files["echo/module.yaml"] = say("echo", "1.1.0")
	s.publish()
	syncNow(t, s.Manager)
	s.src[CatalogFile] = older
	if _, err := s.Sync(t.Context()); err == nil || s.info("echo").Update != "1.1.0" {
		t.Errorf("an older list was used: %v", err)
	}
	_, other, _ := minisign.GenerateKey(rand.Reader)
	forged, _ := Catalog{Serial: 99}.Sign(other)
	swapped := append(minisign.SignWithComments(s.key, []byte(`{"serial":99}`), "capivaraflow v9.9.9", "x"), `{"serial":99}`...)
	if !bytes.Contains(swapped, []byte("\n{")) {
		swapped = bytes.Replace(swapped, []byte(`{"serial"`), []byte("\n"+`{"serial"`), 1)
	}
	for name, b := range map[string][]byte{"forged": forged, "another signature": swapped, "a page": []byte("<html>"), "large": make([]byte, maxCatalog+1)} {
		s.src[CatalogFile] = b
		if _, err := s.Sync(t.Context()); err == nil || s.Problem() == "" {
			t.Errorf("%s was used", name)
		}
	}
	if !s.info("echo").Installed {
		t.Error("a bad list took a module away")
	}
	// The saved list spoiled: nothing passes for official until there is one.
	_ = os.WriteFile(s.catalogPath(), forged, 0o600)
	s.Manager = &Manager{Dir: s.Dir, Registry: nodes.NewRegistry(), JS: s.JS, Source: s.src, Key: s.Key} // a restart
	if err := s.LoadAll(); err != nil || s.info("echo").Installed || !strings.Contains(s.info("echo").Error, "list of official modules") {
		t.Errorf("without the list: %+v %v", s.info("echo"), err)
	}
	if _, err := s.InstallArchive(zipOf(t, map[string]string{"module.yaml": string(say("wind", "1.0.0").Data)}), "", "owner/repo"); !errors.Is(err, errNoList) {
		t.Errorf("a community module could take an official name: %v", err)
	}
}

// The versions already published never change.
func TestLedger(t *testing.T) {
	files := fstest.MapFS{"bird/module.yaml": say("bird", "1.0.0"), "versions.json": {Data: []byte("{}")}, "bird/testdata/x.json": {Data: []byte("{}")}}
	var l Ledger
	if _, _, err := Pack(files, nil, l); err == nil {
		t.Error("packed what is not in the ledger")
	}
	if got, err := l.Note(files, nil); err != nil || len(got) != 1 || l.Serial != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := l.Note(files, nil); err != nil || len(got) != 0 || l.Serial != 1 {
		t.Fatalf("nothing changed: %v %v", got, err)
	}
	files["bird/more.js"] = &fstest.MapFile{Data: []byte("// new")}
	if _, err := l.Note(files, nil); err == nil || !strings.Contains(err.Error(), "new version") {
		t.Fatalf("a published version changed: %v", err)
	}
	files["bird/module.yaml"] = say("bird", "1.0.1")
	if _, err := l.Note(files, nil); err != nil || l.Serial != 2 || len(l.Modules["bird"]) != 2 || l.Modules["bird"][0].Version != "1.0.1" {
		t.Fatalf("%+v %v", l, err)
	}
	c, packages, err := Pack(files, nil, l)
	if err != nil || len(packages) != 1 || c.Modules[0].Shown["more.js"] != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if p, err := readParcel(packages["bird-1.0.1.zip"], ""); err != nil || p.digest != l.Modules["bird"][0].Digest {
		t.Errorf("the package is not the module: %v", err)
	}
	files["cat/module.yaml"] = say("bird", "1.0.0")
	if _, err := l.Note(files, nil); err == nil {
		t.Error("a folder with another module's name")
	}
}

func TestSourceOfModules(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(dir+"/a.zip", []byte("a"), 0o600)
	s, err := NewSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get(t.Context(), "a.zip"); err != nil || string(b) != "a" {
		t.Errorf("%q %v", b, err)
	}
	for _, name := range []string{"b.zip", "../a.zip"} {
		if _, err := s.Get(t.Context(), name); err == nil {
			t.Errorf("read %s", name)
		}
	}
	if _, err := Folder(dir+"/none").Get(t.Context(), "a.zip"); err == nil {
		t.Error("read a folder that is not there")
	}
	if s, err := NewSource(" "); s != nil || err != nil {
		t.Errorf("none: %v %v", s, err)
	}
	for _, bad := range []string{"http://example.com", "modules"} {
		if _, err := NewSource(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	web, err := NewSource("https://127.0.0.1:1/modules/")
	if err != nil || web != webSource("https://127.0.0.1:1/modules") {
		t.Fatalf("%v %v", web, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := web.Get(ctx, "a.zip"); err == nil {
		t.Error("the outbound guard let it reach this machine")
	}
	m := &Manager{Dir: dir, Registry: nodes.NewRegistry()}
	if changed, err := m.Sync(t.Context()); changed || err != nil || m.Waiting() {
		t.Errorf("a server without a source: %v %v", changed, err)
	}
	if _, err := m.InstallOfficial(t.Context(), "bird"); err == nil {
		t.Error("installed from nowhere")
	}
}

func TestEarlierOfficialSource(t *testing.T) {
	if s, err := NewSource(earlierSource + "/"); err != nil || s != webSource(officialSource) {
		t.Fatalf("%v, %v", s, err)
	}
}
