package modules

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"aead.dev/minisign"
)

// Official modules are not part of the program: each is downloaded into the
// modules folder when a server uses it. What is official is said by a list
// signed with the key releases are signed with. It names every module, each
// version with the digest of its files, and what the interface shows of a
// module before it is installed. Whatever a download brings is installed only
// when its digest is in the list.

// CatalogFile is the list's file: four lines of minisign signature, then the
// JSON they sign. One file, so a server never sees one without the other.
const CatalogFile = "catalog.signed"

const maxCatalog = 8 << 20

// Catalog is the list of the official modules.
type Catalog struct {
	// Serial grows with every change; a server never goes back to an older list.
	Serial  int             `json:"serial"`
	Modules []CatalogModule `json:"modules"`
	// Templates are the ready structures containers are made from, each file
	// by its name. An older server does not read them.
	Templates map[string]string `json:"templates,omitempty"`
}

// CatalogModule is an official module, installed or not.
type CatalogModule struct {
	Module string `json:"module"`
	// Shown holds the files the interface needs before the module is
	// installed (module.yaml, logos, translations), but not its scripts.
	Shown    map[string]string `json:"shown"`
	Versions []CatalogVersion  `json:"versions"` // newest first
}

// CatalogVersion is one published version of a module.
type CatalogVersion struct {
	Version string `json:"version"`
	Digest  string `json:"digest"`
	// Needs is the oldest capivaraflow that runs it ("" for any).
	Needs string `json:"needs,omitempty"`
}

// PackageName is the file a version of a module is downloaded as.
func PackageName(module, version string) string { return module + "-" + version + ".zip" }

// catalogComment ties a signature to a list: one made for a release, or for
// another list, is not taken for this one's.
func catalogComment(serial int) string { return fmt.Sprintf("capivaraflow modules %d", serial) }

// Sign writes the list and its signature as one file.
func (c Catalog) Sign(key minisign.PrivateKey) ([]byte, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	sig := minisign.SignWithComments(key, body, catalogComment(c.Serial), "signature of capivaraflow's official modules")
	return append(append(bytes.TrimRight(sig, "\n"), '\n'), body...), nil
}

// OpenCatalog reads a list and checks that key signed it.
func OpenCatalog(key minisign.PublicKey, data []byte) (Catalog, error) {
	end := 0
	for range 4 {
		n := bytes.IndexByte(data[end:], '\n')
		if n < 0 {
			return Catalog{}, errors.New("this is not a list of modules")
		}
		end += n + 1
	}
	sig, body := data[:end], data[end:]
	if !minisign.Verify(key, body, sig) {
		return Catalog{}, errors.New("the list of official modules is not signed with capivaraflow's key")
	}
	var c Catalog
	if err := json.Unmarshal(body, &c); err != nil {
		return Catalog{}, fmt.Errorf("the list of official modules: %w", err)
	}
	var s minisign.Signature
	if err := s.UnmarshalText(sig); err != nil {
		return Catalog{}, err
	}
	if s.TrustedComment != catalogComment(c.Serial) {
		return Catalog{}, errors.New("the signature belongs to something else (" + s.TrustedComment + ")")
	}
	return c, nil
}

func (c *Catalog) find(id string) *CatalogModule {
	if c == nil {
		return nil
	}
	for i := range c.Modules {
		if c.Modules[i].Module == id {
			return &c.Modules[i]
		}
	}
	return nil
}

// lists reports whether digest is one of the module's published versions.
func (c *CatalogModule) lists(digest string) bool {
	if c == nil {
		return false
	}
	for _, v := range c.Versions {
		if v.Digest == digest {
			return true
		}
	}
	return false
}

// newer reports whether version a was published after version b.
func (c *CatalogModule) newer(a, b string) bool {
	at := func(d string) int {
		return slices.IndexFunc(c.Versions, func(v CatalogVersion) bool { return v.Digest == d })
	}
	return at(a) < at(b)
}

// shown is the module's files the list carries.
func (c *CatalogModule) shown() memFS {
	files := memFS{}
	for name, text := range c.Shown {
		files[name] = []byte(text)
	}
	return files
}

// Ledger is modules/versions.json: every version published so far, kept in
// the repository so the list can be made again from it alone.
type Ledger struct {
	Serial  int                         `json:"serial"`
	Modules map[string][]CatalogVersion `json:"modules"`
	// Templates is the digest of the templates as last published.
	Templates string `json:"templates,omitempty"`
}

// Note adds to the ledger the modules in tree (one folder each) that changed.
// A changed module needs a new version: a published one never changes.
func (l *Ledger) Note(tree fs.FS, templates map[string]string) (changed []string, err error) {
	mods, err := readTree(tree)
	if err != nil {
		return nil, err
	}
	if l.Modules == nil {
		l.Modules = map[string][]CatalogVersion{}
	}
	for _, p := range mods {
		id, had := p.man.Module, l.Modules[p.man.Module]
		if len(had) > 0 && had[0].Digest == p.digest {
			continue
		}
		for _, v := range had {
			if v.Version == p.man.Version {
				return nil, fmt.Errorf("module %s changed: give it a new version in module.yaml (%s is taken)", id, v.Version)
			}
		}
		l.Modules[id] = append([]CatalogVersion{{Version: p.man.Version, Digest: p.digest, Needs: p.man.Needs}}, had...)
		changed = append(changed, id)
	}
	if d := templatesDigest(templates); d != l.Templates {
		l.Templates = d
		changed = append(changed, "templates")
	}
	if len(changed) > 0 {
		l.Serial++
	}
	return changed, nil
}

// Pack makes the list and the package of each module in tree. The ledger must
// be up to date with it.
func Pack(tree fs.FS, templates map[string]string, l Ledger) (Catalog, map[string][]byte, error) {
	mods, err := readTree(tree)
	if err != nil {
		return Catalog{}, nil, err
	}
	if templatesDigest(templates) != l.Templates {
		return Catalog{}, nil, errors.New("the templates are not in modules/versions.json as they are now: run make modules")
	}
	c, packages := Catalog{Serial: l.Serial, Templates: templates}, map[string][]byte{}
	for _, p := range mods {
		id, versions := p.man.Module, l.Modules[p.man.Module]
		if len(versions) == 0 || versions[0].Digest != p.digest {
			return Catalog{}, nil, fmt.Errorf("module %s is not in modules/versions.json as it is now: run make modules", id)
		}
		shown := map[string]string{}
		for name, b := range p.files {
			if path.Ext(name) != ".js" {
				shown[name] = string(b)
			}
		}
		c.Modules = append(c.Modules, CatalogModule{Module: id, Shown: shown, Versions: versions})
		if packages[PackageName(id, versions[0].Version)], err = zipFiles(p.files); err != nil {
			return Catalog{}, nil, err
		}
	}
	return c, packages, nil
}

func templatesDigest(files map[string]string) string {
	if len(files) == 0 {
		return ""
	}
	b := map[string][]byte{}
	for name, f := range files {
		b[name] = []byte(f)
	}
	return digestOf(b)
}

// Templates are the ready structures of the signed list this server has.
func (m *Manager) Templates() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.list == nil {
		return nil
	}
	return m.list.Templates
}

// readTree reads and checks every module of the repository's folder.
func readTree(tree fs.FS) ([]parcel, error) {
	entries, err := fs.ReadDir(tree, ".")
	if err != nil {
		return nil, err
	}
	var out []parcel
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub, err := fs.Sub(tree, e.Name())
		if err != nil {
			return nil, err
		}
		files, err := readFiles(sub)
		if err != nil {
			return nil, err
		}
		man, _, err := readFS(memFS(files))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if man.Module != e.Name() {
			return nil, fmt.Errorf("folder %s holds module %s", e.Name(), man.Module)
		}
		out = append(out, parcel{man: man, files: files, digest: digestOf(files)})
	}
	return out, nil
}

// readFiles reads the files of a module's folder that belong to it.
func readFiles(root fs.FS) (map[string][]byte, error) {
	files, total := map[string][]byte{}, 0
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !keep(name) {
			return nil
		}
		if in, err := d.Info(); err != nil {
			return err
		} else if in.Size() > maxFile {
			return fmt.Errorf("%s is larger than %d MB", name, maxFile>>20)
		}
		b, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		if total += len(b); total > maxArchive || len(files) >= maxFiles {
			return fmt.Errorf("the module is larger than %d MB or %d files", maxArchive>>20, maxFiles)
		}
		files[name] = b
		return nil
	})
	return files, err
}

func zipFiles(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate, Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[n]); err != nil {
			return nil, err
		}
	}
	err := zw.Close()
	return buf.Bytes(), err
}

// officialName reports whether a name belongs to an official module: its own,
// or the first word of a step type it answers to from before modules.
func (c *Catalog) officialName(id string) bool {
	if c == nil {
		return false
	}
	for _, m := range c.Modules {
		if m.Module == id {
			return true
		}
		man, _ := Parse([]byte(m.Shown["module.yaml"]))
		for _, name := range man.borrowed() {
			if first, _, _ := strings.Cut(name, "."); first == id {
				return true
			}
		}
	}
	return false
}
