package modules

import (
	"archive/zip"
	"bytes"
	"capivaraflow/internal/netguard"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"aead.dev/minisign"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

const (
	maxArchive = 20 << 20
	maxFile    = 2 << 20
	maxFiles   = 500
	sourceFile = ".source.json"
)

// Info describes an installed module.
type Info struct {
	Module      string   `json:"module"`
	Version     string   `json:"version"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Product     string   `json:"product,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Logo        string   `json:"logo,omitempty"` // where its own logo is served
	LogoDark    string   `json:"logoDark,omitempty"`
	Brand       string   `json:"brand,omitempty"`
	License     string   `json:"license,omitempty"`
	Hosts       []string `json:"hosts"`
	// OwnServer: it also reaches the server written in its connection.
	OwnServer   bool     `json:"ownServer,omitempty"`
	Nodes       []string `json:"nodes"`
	Triggers    []string `json:"triggers"`
	Credentials []string `json:"credentials"`
	Source      string   `json:"source,omitempty"`
	InstalledAt string   `json:"installedAt,omitempty"`
	Included    bool     `json:"included,omitempty"` // official: in the list capivaraflow's authors sign
	// Installed: its steps can be used. An official module waits in the list
	// until an administrator installs it.
	Installed bool     `json:"installed"`
	Adds      []string `json:"adds"` // the names of its steps and triggers
	// Community: written by someone else and installed by an administrator;
	// capivaraflow's authors did not check it.
	Community bool `json:"community,omitempty"`
	// Digest names the exact content of the module, whatever its version says.
	Digest string `json:"digest,omitempty"`
	// Descriptions, in a preview: the description in the interface's other
	// languages. An installed module's come with its other texts (Texts).
	Descriptions map[string]string `json:"descriptions,omitempty"`
	// Update is a newer version that can be installed, Previous the one
	// before this, still on the disk, to go back to.
	Update   string `json:"update,omitempty"`
	Previous string `json:"previous,omitempty"`
	// Needs is the capivaraflow a module that cannot be installed yet asks for.
	Needs string `json:"needs,omitempty"`
	Error string `json:"error,omitempty"` // a module on disk that failed to load
}

type installed struct {
	info  Info
	types []string
	creds []string
	face  face
	// what the registry holds while the module is installed
	nodes     []nodes.Node
	credTypes []nodes.CredentialType
}

// Manager loads modules from a directory into the node registry and
// installs and removes them.
type Manager struct {
	Dir      string
	Registry *nodes.Registry
	JS       *script.Engine
	Log      *slog.Logger
	// Fetch downloads an archive (replaced in tests).
	Fetch func(ctx context.Context, url string) ([]byte, error)
	// Reserved reports whether a module id is a prefix of capivaraflow's own
	// step types (http, table...), so a module never mixes with them.
	Reserved func(module string) bool
	// Source is where official modules are downloaded from (nil: this server
	// has none), and Key what their list must be signed with. Their names are
	// theirs: no other module is installed with one.
	Source Source
	Key    minisign.PublicKey
	// Version is this capivaraflow's, for modules that need a newer one.
	Version string
	// Choices remembers which official modules should be installed.
	Choices Choices
	// InUse counts the active workflows that start with one of these
	// trigger types. A module whose triggers are in use is not removed,
	// and an update may not drop them.
	InUse func(types []string) int
	// Transport replaces the outbound guard of module steps' requests. Only
	// tests set it, to answer for a service from a local fake.
	Transport http.RoundTripper

	// installing holds one installation at a time: they download, which mu
	// must not wait for.
	installing sync.Mutex

	mu      sync.Mutex
	mods    map[string]*installed
	bad     map[string]string
	list    *Catalog
	problem string
	// stamps is the state each folder was loaded in, waiting the changes the
	// last look saw and did not take yet (watch.go).
	stamps, waiting map[string]string
}

// previousDir holds the version of each module before the installed one.
const previousDir = ".previous"

// LoadAll registers every module found in Dir. A broken module is
// reported and skipped; the others still load. Nothing is downloaded.
func (m *Manager) LoadAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadAll()
}

func (m *Manager) loadAll() error {
	before := m.mods
	for _, in := range before {
		m.Registry.Unshelve(in.types)
	}
	m.mods, m.bad, m.list = map[string]*installed{}, map[string]string{}, m.readCatalog()
	m.stamps, m.waiting = map[string]string{}, nil
	m.Registry.Pending(m.Source != nil && m.list == nil)
	entries, err := os.ReadDir(m.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if err := m.load(filepath.Join(m.Dir, e.Name())); err != nil {
			if was := before[e.Name()]; was != nil && was.info.Installed {
				m.mods[e.Name()] = was // still running, as reload leaves it
				was.info.Error = fmt.Sprintf(staleMsg, err)
				continue
			}
			m.bad[e.Name()] = err.Error()
			m.warn("module not loaded", "module", e.Name(), "err", err)
		}
	}
	if m.list != nil {
		for i := range m.list.Modules {
			if c := &m.list.Modules[i]; m.mods[c.Module] == nil {
				m.offer(c)
			}
		}
	}
	// What stays installed is never missing in between: a workflow may be
	// running. Only what is gone leaves the registry.
	for id, was := range before {
		if in := m.mods[id]; was.info.Installed && (in == nil || !in.info.Installed) {
			m.Registry.Unregister(was.types, was.creds)
		}
	}
	return nil
}

// offer shows an official module that is not installed, from what the list
// says of it. Callers hold mu.
func (m *Manager) offer(c *CatalogModule) {
	in, err := m.shownOf(c)
	v := m.best(c)
	if v == nil && len(c.Versions) > 0 {
		// Written for a newer capivaraflow: this one may not even read it.
		in = &installed{info: Info{Module: c.Module, Name: cmp.Or(in.info.Name, c.Module), Description: in.info.Description, Included: true,
			Needs: c.Versions[0].Needs, Hosts: []string{}, Nodes: []string{}, Triggers: []string{}, Credentials: []string{}, Adds: []string{}}}
	} else if err != nil || v == nil {
		m.bad[c.Module] = fmt.Sprint("the list of official modules cannot be read for it: ", err)
		m.warn("official module not offered", "module", c.Module, "err", err)
		return
	} else {
		in.info.Version = v.Version
	}
	m.mods[c.Module] = in
	m.Registry.Shelve(in.nodes, in.info.Name)
}

func (m *Manager) shownOf(c *CatalogModule) (*installed, error) {
	files := c.shown()
	man, err := Parse(files["module.yaml"])
	if err != nil {
		return &installed{info: Info{Name: man.Name, Description: man.Description}}, err
	}
	look, err := readFace(files, man)
	if err != nil {
		return &installed{}, err
	}
	return m.build(man, nil, look, true), nil
}

// load reads a module directory and registers it. On an error whatever was
// registered before stays. Callers hold mu.
func (m *Manager) load(dir string) error {
	if m.stamps == nil {
		m.stamps = map[string]string{}
	}
	m.stamps[filepath.Base(dir)] = stampOf(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := readFiles(root.FS())
	if err != nil {
		return err
	}
	var src struct {
		Source, InstalledAt, Digest string
		Official                    bool
	}
	if b, err := fs.ReadFile(root.FS(), sourceFile); err == nil {
		_ = json.Unmarshal(b, &src)
	}
	man, code, err := readFS(memFS(files))
	if err != nil {
		return err
	}
	if name := filepath.Base(dir); name != man.Module {
		return fmt.Errorf("folder %s holds module %s", name, man.Module)
	}
	if m.Reserved != nil && m.Reserved(man.Module) {
		return fmt.Errorf("module name %s is used by capivaraflow's own steps", man.Module)
	}
	// The list says what is official, never the folder itself.
	entry, digest := m.list.find(man.Module), digestOf(files)
	official := entry.lists(digest)
	if !official {
		if src.Official && m.list == nil {
			return errNoList
		}
		if m.list.officialName(man.Module) {
			// Whatever else lies on the disk under an official name would
			// receive the connections made for the official module.
			return errUnlisted
		}
		if err := checkBorrowed(man); err != nil {
			return err
		}
	}
	look, err := readFace(memFS(files), man)
	if err != nil {
		return err
	}
	in := m.build(man, code, look, official)
	in.info.Installed = true
	in.info.Source, in.info.InstalledAt, in.info.Digest = src.Source, src.InstalledAt, digest
	in.info.Previous = m.previous(man.Module)
	if official {
		if v := m.best(entry); v != nil && v.Digest != digest && entry.newer(v.Digest, digest) {
			in.info.Update = v.Version
		}
	}
	old := m.mods[man.Module]
	if old != nil && old.info.Installed {
		if err := m.checkInUse(man.Module, old.info.Triggers, in.info.Triggers); err != nil {
			return err
		}
	}
	// The new ones first, so a workflow that is running never misses a step.
	m.Registry.Register(in.nodes...)
	m.Registry.RegisterCredential(in.credTypes...)
	if old != nil {
		m.Registry.Unregister(without(old.types, in.types), without(old.creds, in.creds))
		m.Registry.Unshelve(old.types)
	}
	m.mods[man.Module] = in
	delete(m.bad, man.Module)
	return nil
}

// previous is the version kept from before the installed one, or "".
func (m *Manager) previous(id string) string {
	man, _, err := readDir(filepath.Join(m.Dir, previousDir, id))
	if err != nil {
		return ""
	}
	return man.Version
}

// build makes the steps, triggers and connection types of a module. code is
// nil for one that is only shown.
func (m *Manager) build(man Manifest, code map[string]string, look face, official bool) *installed {
	man.setLogo(look)
	man.community = !official
	in := &installed{info: infoOf(man), face: look}
	in.info.Included, in.info.Community = official, !official
	var ns []nodes.Node
	for _, spec := range man.Nodes {
		n := &node{m: man, spec: spec, code: code[spec.Script], js: m.JS}
		m.connect(n)
		ns = append(ns, n)
		in.types = append(in.types, n.Descriptor().Type)
	}
	for _, spec := range man.Triggers {
		var t nodes.Node
		if spec.Poll != "" {
			req := &node{m: man}
			m.connect(req)
			t = &poller{trigger: trigger{m: man, spec: spec, code: code[spec.Poll]}, req: req}
		} else {
			t = &hook{trigger{m: man, spec: spec, code: code[spec.Events]}}
		}
		ns = append(ns, t)
		in.types = append(in.types, t.Descriptor().Type)
	}
	var cs []nodes.CredentialType
	for _, c := range man.Credentials {
		var fields []nodes.ParamSpec
		if c.OAuth != nil {
			fields = append(fields,
				nodes.ParamSpec{Name: "clientId", Label: "Client ID", Type: "string", Required: true, NoExpr: true},
				nodes.ParamSpec{Name: "clientSecret", Label: "Client secret", Type: "string", Secret: true, NoExpr: true})
		}
		fields = append(fields, c.Fields...)
		var secret []string
		for _, f := range fields {
			if f.Secret {
				secret = append(secret, f.Name)
			}
		}
		name := man.CredentialType(c.Name)
		cs = append(cs, nodes.CredentialType{Name: name, DisplayName: c.DisplayName, Icon: in.info.Icon, Fields: fields, Secret: secret, OAuth: c.OAuth})
		in.creds = append(in.creds, name)
	}
	in.nodes, in.credTypes = ns, cs
	return in
}

// connect gives a step its clients: through the outbound guard, or the
// tests' own transport.
func (m *Manager) connect(n *node) {
	if m.Transport != nil {
		n.client = newClient(n, m.Transport)
		return
	}
	n.client = newClient(n, netguard.Transport())
	for _, c := range n.m.Credentials {
		if c.SkipTLSFrom != "" {
			n.insecure = newInsecureClient(skipTLSTransport())
		}
	}
}

func infoOf(man Manifest) Info {
	in := Info{Module: man.Module, Version: man.Version, Name: man.Name, Description: man.Description, Product: man.Product,
		Icon: man.Icon, Logo: man.logo, LogoDark: man.logoDark, Brand: man.Brand, License: man.License, Hosts: man.Hosts, Nodes: []string{}, Triggers: triggerTypes(man), Credentials: []string{}, Adds: []string{}}
	if isLogo(in.Icon) {
		in.Icon = "puzzle"
	}
	for _, n := range man.Nodes {
		in.Nodes = append(in.Nodes, man.typeOf(n.Type, n.As))
		in.Adds = append(in.Adds, n.DisplayName)
	}
	for _, t := range man.Triggers {
		in.Adds = append(in.Adds, t.DisplayName)
	}
	for _, c := range man.Credentials {
		in.Credentials = append(in.Credentials, man.CredentialType(c.Name))
		in.OwnServer = in.OwnServer || c.HostFrom != ""
	}
	if in.Hosts == nil {
		in.Hosts = []string{}
	}
	return in
}

// readDir reads module.yaml and the scripts it names.
func readDir(dir string) (Manifest, map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer root.Close()
	return readFS(root.FS())
}

func readFS(root fs.FS) (Manifest, map[string]string, error) {
	data, err := fs.ReadFile(root, "module.yaml")
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("module.yaml: %w", err)
	}
	man, err := Parse(data)
	if err != nil {
		return man, nil, err
	}
	code := map[string]string{}
	for _, n := range man.Nodes {
		if n.Script == "" {
			continue
		}
		b, err := fs.ReadFile(root, n.Script)
		if err != nil {
			return man, nil, fmt.Errorf("node %s: %w", n.Type, err)
		}
		if err := checkScript(string(b)); err != nil {
			return man, nil, fmt.Errorf("node %s: %w", n.Type, err)
		}
		code[n.Script] = string(b)
	}
	for _, t := range man.Triggers {
		file := cmp.Or(t.Poll, t.Events)
		b, err := fs.ReadFile(root, file)
		if err != nil {
			return man, nil, fmt.Errorf("trigger %s: %w", t.Type, err)
		}
		if err := checkScript(string(b)); err != nil {
			return man, nil, fmt.Errorf("trigger %s: %w", t.Type, err)
		}
		code[file] = string(b)
	}
	if _, err := readFace(root, man); err != nil {
		return man, nil, err
	}
	return man, code, nil
}

func checkScript(code string) error {
	if _, err := script.CompileModule(code); err != nil {
		return err
	}
	return nil
}

// List returns installed modules, and modules that failed to load.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.mods)+len(m.bad))
	for _, in := range m.mods {
		out = append(out, in.info)
	}
	for name, e := range m.bad {
		out = append(out, Info{Module: name, Name: name, Error: e, Hosts: []string{}, Nodes: []string{}, Triggers: []string{}, Credentials: []string{}, Adds: []string{}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out
}

// Remove uninstalls a module. Workflows that use a community module's steps
// fail with an unknown step type until it is installed again; an official one
// in use is not removed.
func (m *Manager) Remove(id string) error {
	if !idRe.MatchString(id) {
		return fmt.Errorf("unknown module %q", id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.mods[id]
	_, bad := m.bad[id]
	if !ok && !bad {
		return fmt.Errorf("module %s is not installed", id)
	}
	if in != nil && !in.info.Installed {
		if !bad {
			return fmt.Errorf("module %s is not installed", id)
		}
		in = nil // the folder holds something else under an official name
	}
	if in != nil {
		if in.info.Included {
			if err := m.removable(in); err != nil {
				return err
			}
		}
		if err := m.checkInUse(id, in.info.Triggers, nil); err != nil {
			return err
		}
	}
	for _, dir := range []string{id, filepath.Join(previousDir, id)} {
		if err := os.RemoveAll(filepath.Join(m.Dir, dir)); err != nil {
			return err
		}
	}
	m.forget(id)
	return nil
}

// Rollback puts back the version of a module from before its last update.
// Going back twice returns to the newer one.
func (m *Manager) Rollback(id string) (Info, error) {
	m.installing.Lock()
	defer m.installing.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.mods[id]
	if in == nil || in.info.Previous == "" {
		return Info{}, fmt.Errorf("module %s has no previous version here", id)
	}
	prev := filepath.Join(m.Dir, previousDir, id)
	man, _, err := readDir(prev)
	if err != nil {
		return Info{}, err
	}
	if err := m.checkInUse(id, in.info.Triggers, triggerTypes(man)); err != nil {
		return Info{}, err
	}
	next := filepath.Join(m.Dir, ".rollback-"+id)
	_ = os.RemoveAll(next)
	if err := os.Rename(prev, next); err != nil {
		return Info{}, err
	}
	if err := m.swap(next, id); err != nil {
		_ = os.Rename(next, prev)
		return Info{}, err
	}
	return m.mods[id].info, nil
}

var (
	ghRe = regexp.MustCompile(`^(?:(?:https://)?github\.com/)?([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)((?:/[A-Za-z0-9_.-]+)*)(?:@([A-Za-z0-9_./-]+))?$`)
	// On GitLab a project may sit in subgroups, so "/-/" ends its name, as
	// in GitLab's own addresses.
	glRe = regexp.MustCompile(`^(?:https://)?gitlab\.com/([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+?)(?:/-((?:/[A-Za-z0-9_.-]+)+))?(?:@([A-Za-z0-9_./-]+))?$`)
	// The address of a folder as the browser shows it: .../tree/<ref>/<folder>.
	treeRe = regexp.MustCompile(`^(https://(?:github|gitlab)\.com/.+?)(/-)?/tree/([A-Za-z0-9_.-]+)((?:/[A-Za-z0-9_.-]+)*)/?$`)
)

// Resolve turns a source into an archive URL and the folder of the module
// inside it. Sources: owner/repo[/folder][@ref] on GitHub,
// gitlab.com/group/project[/-/folder][@ref], the address of either in the
// browser, or an https URL of a .zip.
func Resolve(source string) (url, sub string, err error) {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "https://") && strings.HasSuffix(strings.ToLower(strings.SplitN(source, "?", 2)[0]), ".zip") {
		return source, "", nil
	}
	if t := treeRe.FindStringSubmatch(source); t != nil {
		sep := ""
		if strings.HasPrefix(source, "https://gitlab.com/") && t[4] != "" {
			sep = "/-"
		}
		source = t[1] + sep + t[4] + "@" + t[3]
	}
	source = strings.TrimSuffix(strings.TrimSuffix(source, "/"), ".git")
	bad := fmt.Errorf("source %q: use owner/repo or owner/repo/folder@version (GitHub), gitlab.com/group/project, or an https link to a .zip", source)
	ref := func(r string) (string, error) {
		if r == "" {
			return "HEAD", nil
		}
		if strings.Contains(r, "..") {
			return "", fmt.Errorf("bad version %q", r)
		}
		return r, nil
	}
	if g := glRe.FindStringSubmatch(source); g != nil {
		r, err := ref(g[3])
		if err != nil || strings.Contains(source, "..") {
			return "", "", bad
		}
		return fmt.Sprintf("https://gitlab.com/%s/-/archive/%s/%s.zip", g[1], r, path.Base(g[1])), strings.Trim(g[2], "/"), nil
	}
	g := ghRe.FindStringSubmatch(source)
	if g == nil {
		return "", "", bad
	}
	r, err := ref(g[4])
	if err != nil {
		return "", "", err
	}
	return fmt.Sprintf("https://codeload.github.com/%s/%s/zip/%s", g[1], g[2], r), strings.Trim(g[3], "/"), nil
}

// checkBorrowed keeps the names from before modules for official ones.
func checkBorrowed(man Manifest) error {
	if len(man.borrowed()) > 0 {
		return errors.New(`"as" is only for official modules`)
	}
	return nil
}

// ErrChanged is returned when what a source serves now is not what the
// person was shown and accepted.
var ErrChanged = errors.New("the module changed since you saw it; look at it again")

// Preview downloads a module and describes it without installing anything:
// what it is, where it reaches and the digest to accept.
func (m *Manager) Preview(ctx context.Context, source string) (Info, error) {
	data, sub, err := m.get(ctx, source)
	if err != nil {
		return Info{}, err
	}
	p, err := m.unpack(data, sub)
	if err != nil {
		return Info{}, err
	}
	look, err := readFace(memFS(p.files), p.man)
	if err != nil {
		return Info{}, err
	}
	in := infoOf(p.man)
	in.Source, in.Community, in.Digest = source, true, p.digest
	in.Descriptions = look.each(in.Description)
	return in, nil
}

// Install downloads a module and loads it, replacing an installed version.
// digest is the one Preview showed; anything else is refused.
func (m *Manager) Install(ctx context.Context, source, digest string) (Info, error) {
	data, sub, err := m.get(ctx, source)
	if err != nil {
		return Info{}, err
	}
	p, err := m.unpack(data, sub)
	if err != nil {
		return Info{}, err
	}
	if p.digest != digest {
		return Info{}, ErrChanged
	}
	m.installing.Lock()
	defer m.installing.Unlock()
	return m.install(p, source)
}

func (m *Manager) get(ctx context.Context, source string) (data []byte, sub string, err error) {
	url, sub, err := Resolve(source)
	if err != nil {
		return nil, "", err
	}
	fetch := m.Fetch
	if fetch == nil {
		fetch = download
	}
	data, err = fetch(ctx, url)
	return data, sub, err
}

// InstallArchive installs a module from a .zip. The module is the folder
// sub of the archive (GitHub archives wrap everything in one top folder,
// which is skipped).
func (m *Manager) InstallArchive(data []byte, sub, source string) (Info, error) {
	p, err := m.unpack(data, sub)
	if err != nil {
		return Info{}, err
	}
	m.installing.Lock()
	defer m.installing.Unlock()
	return m.install(p, source)
}

// parcel is a module read from an archive, not installed yet.
type parcel struct {
	man    Manifest
	files  map[string][]byte
	digest string
}

// readParcel reads the module in an archive and checks that it is whole.
func readParcel(data []byte, sub string) (parcel, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return parcel{}, fmt.Errorf("not a zip archive: %w", err)
	}
	files := map[string][]byte{}
	prefix := sub
	if top := commonTop(zr.File); top != "" {
		prefix = path.Join(top, sub)
	}
	if prefix != "" {
		prefix += "/"
	}
	total := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(f.Name, prefix)
		if !keep(rel) {
			continue
		}
		if f.UncompressedSize64 > maxFile {
			return parcel{}, fmt.Errorf("%s is larger than %d MB", rel, maxFile>>20)
		}
		rc, err := f.Open()
		if err != nil {
			return parcel{}, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxFile+1))
		rc.Close()
		if err != nil {
			return parcel{}, err
		}
		if total += len(b); total > maxArchive || len(files) >= maxFiles {
			return parcel{}, fmt.Errorf("the module is larger than %d MB or %d files", maxArchive>>20, maxFiles)
		}
		files[rel] = b
	}
	if files["module.yaml"] == nil {
		return parcel{}, fmt.Errorf("no module.yaml in %q of the archive", strings.TrimSuffix(prefix, "/"))
	}
	man, _, err := readFS(memFS(files))
	if err != nil {
		return parcel{}, err
	}
	return parcel{man: man, files: files, digest: digestOf(files)}, nil
}

// unpack reads a community module and refuses what is not a community
// module's to have.
func (m *Manager) unpack(data []byte, sub string) (parcel, error) {
	p, err := readParcel(data, sub)
	if err != nil {
		return parcel{}, err
	}
	man := p.man
	m.mu.Lock()
	list := m.list
	m.mu.Unlock()
	if m.Source != nil && list == nil {
		// Its name could be an official module's.
		return parcel{}, errNoList
	}
	if m.Reserved != nil && m.Reserved(man.Module) {
		return parcel{}, fmt.Errorf("module name %s is used by capivaraflow's own steps", man.Module)
	}
	if list.officialName(man.Module) {
		return parcel{}, fmt.Errorf("%s is the name of an official module; a module from elsewhere needs its own name", man.Module)
	}
	if err := checkBorrowed(man); err != nil {
		return parcel{}, err
	}
	if !m.runs(man.Needs) {
		return parcel{}, fmt.Errorf("module %s needs capivaraflow %s or later", man.Module, man.Needs)
	}
	return p, nil
}

// digestOf is the SHA-256 of a module's files, names included.
func digestOf(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%d:%s%d:", len(n), n, len(files[n]))
		h.Write(files[n])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// install writes an unpacked module to the disk and loads it. An official one
// has no source. Callers hold installing.
func (m *Manager) install(p parcel, source string) (Info, error) {
	man, files := p.man, p.files
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return Info{}, err
	}
	tmp, err := os.MkdirTemp(m.Dir, ".install-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(tmp)
	for rel, b := range files {
		p := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return Info{}, err
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return Info{}, err
		}
	}
	src, _ := json.Marshal(map[string]any{"source": source, "installedAt": time.Now().UTC().Format(time.RFC3339), "digest": p.digest, "official": source == ""})
	if err := os.WriteFile(filepath.Join(tmp, sourceFile), src, 0o600); err != nil {
		return Info{}, err
	}
	if _, _, err := readDir(tmp); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mods == nil {
		m.mods, m.bad = map[string]*installed{}, map[string]string{}
	}
	if old := m.mods[man.Module]; old != nil {
		if err := m.checkInUse(man.Module, old.info.Triggers, triggerTypes(man)); err != nil {
			return Info{}, err
		}
	}
	if err := m.swap(tmp, man.Module); err != nil {
		return Info{}, err
	}
	return m.mods[man.Module].info, nil
}

// swap puts the module in folder next in the place of the installed one, which
// is kept as the previous version, and loads it. When it does not load,
// everything is as before. Callers hold mu.
func (m *Manager) swap(next, id string) error {
	dst, prev := filepath.Join(m.Dir, id), filepath.Join(m.Dir, previousDir, id)
	if err := os.MkdirAll(filepath.Dir(prev), 0o700); err != nil {
		return err
	}
	was := m.mods[id]
	old := dst + ".old"
	_ = os.RemoveAll(old)
	hadOld := os.Rename(dst, old) == nil
	undo := func() {
		if hadOld {
			_ = os.Rename(old, dst)
		}
	}
	if err := os.Rename(next, dst); err != nil {
		undo()
		return err
	}
	err := m.load(dst)
	if err == nil && (m.mods[id] == was || m.mods[id] == nil) {
		err = fmt.Errorf("module %s is not what the list of official modules says", id)
	}
	if err != nil {
		_ = os.Rename(dst, next)
		undo()
		return err
	}
	in := m.mods[id]
	switch {
	case !hadOld:
	case was != nil && was.info.Installed && was.info.Error == "" && was.info.Digest == in.info.Digest:
		_ = os.RemoveAll(old) // the same
	case was == nil || !was.info.Installed || was.info.Error != "":
		// Someone put or changed it there and it was never in use: out of the way, not lost.
		aside := filepath.Join(m.Dir, ".replaced-"+id)
		_ = os.RemoveAll(aside)
		_ = os.Rename(old, aside)
	default:
		_ = os.RemoveAll(prev)
		if os.Rename(old, prev) == nil {
			in.info.Previous = was.info.Version
		}
	}
	return nil
}

// keep reports whether an archive file belongs in an installed module:
// the manifest, scripts and docs, nothing executable or hidden.
func keep(rel string) bool {
	if rel == "" || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	switch strings.ToLower(path.Ext(rel)) {
	case ".yaml", ".yml", ".js", ".json", ".md", ".svg", ".txt":
		return true
	}
	return strings.HasPrefix(path.Base(rel), "LICENSE")
}

func commonTop(fs []*zip.File) string {
	top := ""
	for _, f := range fs {
		first, _, ok := strings.Cut(f.Name, "/")
		if !ok {
			return ""
		}
		if top == "" {
			top = first
		} else if top != first {
			return ""
		}
	}
	return top
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "capivaraflow")
	resp, err := netguard.Client(0).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxArchive {
		return nil, fmt.Errorf("the archive is larger than %d MB", maxArchive>>20)
	}
	return b, nil
}

// checkInUse refuses to take away trigger types (those in had and not in
// keep) that active workflows start with: their address would stop
// answering without anyone noticing. Callers hold mu.
func (m *Manager) checkInUse(module string, had, keep []string) error {
	if m.InUse == nil {
		return nil
	}
	kept := map[string]bool{}
	for _, t := range keep {
		kept[t] = true
	}
	var gone []string
	for _, t := range had {
		if !kept[t] {
			gone = append(gone, t)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	if n := m.InUse(gone); n > 0 {
		return fmt.Errorf("module %s: %d active workflow(s) start with its triggers (%s); deactivate them first",
			module, n, strings.Join(gone, ", "))
	}
	return nil
}
