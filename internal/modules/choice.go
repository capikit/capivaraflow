package modules

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/update"
)

// Choices remembers which official modules this server has installed.
type Choices interface {
	// Load answers the choice made for each official module, by its name.
	Load() (map[string]bool, error)
	Save(map[string]bool) error
	// Used lists the step types and connection types saved on this server.
	Used() (map[string]int, error)
}

// errNoList says why nothing official can be installed.
var errNoList = errors.New("the list of official modules was not downloaded yet; the server keeps trying")

func (m *Manager) catalogPath() string { return filepath.Join(m.Dir, CatalogFile) }

// readCatalog reads the list kept on the disk; nil when there is none that
// can be trusted. Callers hold mu.
func (m *Manager) readCatalog() *Catalog {
	if m.Source == nil {
		return nil
	}
	b, err := os.ReadFile(m.catalogPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var c Catalog
	if err == nil {
		c, err = OpenCatalog(m.Key, b)
	}
	if err != nil {
		m.warn("the saved list of official modules was not used", "err", err)
		return nil
	}
	return &c
}

func (m *Manager) warn(msg string, args ...any) {
	if m.Log != nil {
		m.Log.Warn(msg, args...)
	}
}

// Sync downloads the list of official modules, when there is a newer one, and
// installs the modules this server should have and does not. It reports whether
// anything was installed. What is already installed keeps working whatever
// happens here.
func (m *Manager) Sync(ctx context.Context) (bool, error) {
	if m.Source == nil {
		return false, nil
	}
	m.installing.Lock()
	defer m.installing.Unlock()
	listErr := m.fetchList(ctx)
	wanted, err := m.wanted()
	errs := []error{listErr, err}
	changed := false
	for _, id := range wanted {
		if _, err := m.installOfficial(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = true
	}
	err = errors.Join(errs...)
	m.mu.Lock()
	m.problem = ""
	if err != nil {
		m.problem = err.Error()
	}
	m.mu.Unlock()
	return changed, err
}

// Problem is what went wrong the last time the server looked for official
// modules, or "".
func (m *Manager) Problem() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.problem
}

// fetchList downloads the list and starts using it when it is newer.
func (m *Manager) fetchList(ctx context.Context) error {
	b, err := m.Source.Get(ctx, CatalogFile)
	if err != nil {
		return fmt.Errorf("the list of official modules could not be downloaded: %w", err)
	}
	if len(b) > maxCatalog {
		return errors.New("the list of official modules is too large")
	}
	c, err := OpenCatalog(m.Key, b)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.list != nil && c.Serial <= m.list.Serial {
		if c.Serial < m.list.Serial {
			return fmt.Errorf("the list of official modules served now (%d) is older than the one here (%d); it was not used", c.Serial, m.list.Serial)
		}
		return nil
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return err
	}
	tmp := m.catalogPath() + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.catalogPath()); err != nil {
		return err
	}
	return m.loadAll()
}

// wanted lists the official modules to install: those chosen that are not
// here. One never decided about (the first start, or a module new in the list)
// is chosen when something saved here uses it, so that a step is never taken
// away from a workflow.
func (m *Manager) wanted() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.list == nil || m.Choices == nil {
		return nil, nil
	}
	chosen, err := m.Choices.Load()
	if err != nil {
		return nil, err
	}
	if chosen == nil {
		chosen = map[string]bool{}
	}
	var used map[string]int
	var out []string
	decided := false
	for _, c := range m.list.Modules {
		in := m.mods[c.Module]
		if in == nil {
			continue
		}
		on, known := chosen[c.Module]
		if !known {
			if used == nil {
				if used, err = m.Choices.Used(); err != nil {
					return nil, err
				}
			}
			on = in.info.Installed || in.uses(used) > 0
			chosen[c.Module], decided = on, true
		}
		// One whose folder was spoiled or deleted is brought again too.
		if on && in.info.Included && (!in.info.Installed || in.info.Error != "") {
			out = append(out, c.Module)
		}
	}
	if decided {
		return out, m.Choices.Save(chosen)
	}
	return out, nil
}

// Waiting reports whether something saved on this server uses a step or
// connection type nothing here brings: it may be a module still to download.
func (m *Manager) Waiting() bool {
	if m.Source == nil || m.Choices == nil {
		return false
	}
	used, err := m.Choices.Used()
	if err != nil {
		return true
	}
	for typ := range used {
		_, step := m.Registry.Get(typ)
		_, cred := m.Registry.Credential(typ)
		if !step && !cred && !nodes.Retired(typ) {
			return true
		}
	}
	return false
}

// uses counts what is saved with one of the module's types.
func (in *installed) uses(used map[string]int) int {
	n := 0
	for _, t := range slices.Concat(in.types, in.creds) {
		n += used[t]
	}
	return n
}

// runs reports whether this capivaraflow is new enough for what needs one. A
// build without a version (from the source) runs everything.
func (m *Manager) runs(needs string) bool {
	return needs == "" || !update.Valid(m.Version) || update.Compare(m.Version, needs) >= 0
}

// best is the newest version of a module this capivaraflow runs, or nil.
func (m *Manager) best(c *CatalogModule) *CatalogVersion {
	for i := range c.Versions {
		if m.runs(c.Versions[i].Needs) {
			return &c.Versions[i]
		}
	}
	return nil
}

// InstallOfficial downloads an official module and makes its steps available;
// when it is installed, it brings the newest version.
func (m *Manager) InstallOfficial(ctx context.Context, id string) (Info, error) {
	m.installing.Lock()
	defer m.installing.Unlock()
	return m.installOfficial(ctx, id)
}

func (m *Manager) installOfficial(ctx context.Context, id string) (Info, error) {
	m.mu.Lock()
	list, in := m.list, m.mods[id]
	m.mu.Unlock()
	if m.Source == nil {
		return Info{}, errors.New("this server has no source of official modules (modules.source)")
	}
	if list == nil {
		return Info{}, errNoList
	}
	c := list.find(id)
	if c == nil {
		return Info{}, fmt.Errorf("there is no official module %q", id)
	}
	v := m.best(c)
	if v == nil {
		return Info{}, fmt.Errorf("module %s needs capivaraflow %s or later", id, c.Versions[0].Needs)
	}
	if in != nil && in.info.Installed && in.info.Error == "" && in.info.Digest == v.Digest {
		return in.info, m.choose(id, true)
	}
	data, err := m.Source.Get(ctx, PackageName(id, v.Version))
	if err != nil {
		return Info{}, fmt.Errorf("module %s could not be downloaded: %w", id, err)
	}
	p, err := readParcel(data, "")
	if err != nil {
		return Info{}, fmt.Errorf("module %s: %w", id, err)
	}
	if p.digest != v.Digest || p.man.Module != id {
		return Info{}, fmt.Errorf("module %s: what was downloaded is not what the signed list says; nothing was installed", id)
	}
	if err := m.choose(id, true); err != nil {
		return Info{}, err
	}
	return m.install(p, "")
}

// removable refuses to take away an official module that something saved here
// uses. Callers hold mu.
func (m *Manager) removable(in *installed) error {
	if err := m.unused(in); err != nil {
		return err
	}
	return m.choose(in.info.Module, false)
}

func (m *Manager) unused(in *installed) error {
	if m.Choices == nil {
		return nil
	}
	used, err := m.Choices.Used()
	if err != nil {
		return err
	}
	if n := in.uses(used); n > 0 {
		return fmt.Errorf("%s is used by %d workflow(s) or connection(s); take it out of them first", in.info.Name, n)
	}
	return nil
}

func (m *Manager) choose(id string, on bool) error {
	if m.Choices == nil {
		return nil
	}
	chosen, err := m.Choices.Load()
	if err != nil {
		return err
	}
	if chosen == nil {
		chosen = map[string]bool{}
	}
	if was, known := chosen[id]; known && was == on {
		return nil
	}
	chosen[id] = on
	return m.Choices.Save(chosen)
}
