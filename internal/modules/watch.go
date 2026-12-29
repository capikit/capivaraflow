package modules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The modules folder is looked at every few seconds, so a module written or
// changed there by hand is used without a restart. A change is taken only
// when the files stopped changing between two looks, and only when the whole
// module is good: until then the version in use stays.

// errUnlisted is a folder with an official name and something else inside.
var errUnlisted = errors.New("the files in this folder are not what the signed list of official modules says, so they are not used; remove the folder, or give the module a name of its own")

// staleMsg goes before the reason a changed folder was not taken.
const staleMsg = "the files in its folder changed and are not used; the version from before is still running until the server restarts: %v"

// stampOf names the state of a module's folder: its files, their sizes and
// when each was written.
func stampOf(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "unreadable"
	}
	defer root.Close()
	var b strings.Builder
	n := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !keep(name) {
			return nil
		}
		in, err := d.Info()
		if err != nil {
			return err
		}
		if n++; n > maxFiles {
			return fs.SkipAll
		}
		fmt.Fprintf(&b, "%s %d %d\n", name, in.Size(), in.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return "unreadable"
	}
	return b.String()
}

// Scan brings what changed in the modules folder into use and reports whether
// anything did. now takes changes at once, and tries again what was refused.
func (m *Manager) Scan(now bool) bool {
	if now {
		m.installing.Lock()
	} else if !m.installing.TryLock() {
		return false // an installation is writing there
	}
	defer m.installing.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mods == nil {
		m.mods, m.bad, m.stamps = map[string]*installed{}, map[string]string{}, map[string]string{}
	}
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return false // not there, or not readable now: nothing was taken away
	}
	seen, waiting, changed := map[string]bool{}, map[string]string{}, false
	// settled reports whether name was already like this in the last look.
	settled := func(name, stamp string) bool {
		if now || m.waiting[name] == stamp {
			return true
		}
		waiting[name] = stamp
		return false
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".old") {
			continue
		}
		seen[name] = true
		dir := filepath.Join(m.Dir, name)
		stamp := stampOf(dir)
		if (stamp == m.stamps[name] && !now) || !settled(name, stamp) {
			continue
		}
		changed = m.reload(name, dir, stamp) || changed
	}
	for name := range m.stamps {
		if !seen[name] && (now || m.stamps[name] != "") && settled(name, "gone") {
			changed = m.gone(name) || changed
		}
	}
	m.waiting = waiting
	return changed
}

// reload takes the folder of a module as it is now. Callers hold mu.
func (m *Manager) reload(name, dir, stamp string) bool {
	was := m.mods[name]
	running := was != nil && was.info.Installed
	hadError, hadBad := running && was.info.Error != "", m.bad[name]
	if running && stamp == m.stamps[name] && !hadError {
		return false
	}
	err := m.load(dir)
	m.stamps[name] = stamp
	if err == nil {
		return true
	}
	if running {
		// What works keeps working, and the list says what is wrong.
		msg := fmt.Sprintf(staleMsg, err)
		if was.info.Error == msg {
			return false
		}
		was.info.Error = msg
	} else {
		m.bad[name] = err.Error()
		if hadBad == err.Error() {
			return false
		}
	}
	m.warn("module not loaded", "module", name, "err", err)
	return true
}

// gone answers a module's folder that was deleted: the module leaves, unless
// something saved here uses it. Callers hold mu.
func (m *Manager) gone(name string) bool {
	in := m.mods[name]
	if in == nil || !in.info.Installed {
		_, had := m.bad[name]
		delete(m.bad, name)
		delete(m.stamps, name)
		return had
	}
	if err := m.free(in); err != nil {
		m.stamps[name] = "" // look again only when asked, or when it is back
		msg := fmt.Sprintf("its folder was deleted, but it is still running until the server restarts: %v", err)
		if in.info.Error == msg {
			return false
		}
		in.info.Error = msg
		m.warn("module folder deleted while in use", "module", name, "err", err)
		return true
	}
	if in.info.Included {
		if err := m.choose(name, false); err != nil {
			m.warn("the installed official modules could not be saved", "err", err)
		}
	}
	m.forget(name)
	return true
}

// free refuses while workflows or connections saved here use the module.
// Callers hold mu.
func (m *Manager) free(in *installed) error {
	if err := m.checkInUse(in.info.Module, in.info.Triggers, nil); err != nil {
		return err
	}
	return m.unused(in)
}

// forget takes a module out of the registry; an official one goes back to
// the list. Callers hold mu.
func (m *Manager) forget(id string) {
	if in := m.mods[id]; in != nil {
		m.Registry.Unregister(in.types, in.creds)
	}
	delete(m.mods, id)
	delete(m.bad, id)
	delete(m.stamps, id)
	if c := m.list.find(id); c != nil {
		m.offer(c)
	}
}

// without lists what of had is not in now.
func without(had, now []string) []string {
	var out []string
	for _, t := range had {
		if !slices.Contains(now, t) {
			out = append(out, t)
		}
	}
	return out
}
