package modules

import (
	"fmt"
	"strings"
)

// Choices remembers which official modules this server has installed.
type Choices interface {
	// Load answers the choice made for each official module, by its name.
	Load() (map[string]bool, error)
	Save(map[string]bool) error
	// Used lists the step types and connection types saved on this server.
	Used() (map[string]int, error)
}

// settle registers the official modules this server uses. One it has never
// decided about (a new server, or a module that came with an update) is
// installed when something saved here already uses it, so an update never takes
// a step away from a workflow. When the choices cannot be read every module
// stays installed, for the same reason. Callers hold mu.
func (m *Manager) settle() {
	all := func(err error) {
		if err != nil && m.Log != nil {
			m.Log.Warn("the installed official modules could not be read; using all", "err", err)
		}
		for _, in := range m.mods {
			if in.info.Included {
				m.enable(in)
			}
		}
	}
	if m.Choices == nil {
		all(nil)
		return
	}
	chosen, err := m.Choices.Load()
	if err != nil {
		all(err)
		return
	}
	if chosen == nil {
		chosen = map[string]bool{}
	}
	var used map[string]int
	decided := false
	for id, in := range m.mods {
		if !in.info.Included {
			continue
		}
		on, known := chosen[id]
		if !known {
			if used == nil {
				if used, err = m.Choices.Used(); err != nil {
					all(err)
					return
				}
			}
			on = in.uses(used) > 0
			chosen[id], decided = on, true
		}
		if on {
			m.enable(in)
		} else {
			m.disable(in)
		}
	}
	if decided {
		if err := m.Choices.Save(chosen); err != nil && m.Log != nil {
			m.Log.Warn("the installed official modules could not be saved", "err", err)
		}
	}
}

// uses counts what is saved with one of the module's types.
func (in *installed) uses(used map[string]int) int {
	n := 0
	for t, c := range used {
		if strings.HasPrefix(t, in.info.Module+".") {
			n += c
		}
	}
	return n
}

func (m *Manager) enable(in *installed) {
	m.Registry.Unshelve(in.types)
	m.Registry.Register(in.nodes...)
	m.Registry.RegisterCredential(in.credTypes...)
	in.info.Installed = true
}

func (m *Manager) disable(in *installed) {
	m.Registry.Unregister(in.types, in.creds)
	m.Registry.Shelve(in.nodes, in.info.Name)
	in.info.Installed = false
}

// InstallOfficial makes an official module's steps available. Nothing is
// downloaded: the module came with this version of capivaraflow.
func (m *Manager) InstallOfficial(id string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.mods[id]
	if in == nil || !in.info.Included {
		return Info{}, fmt.Errorf("there is no official module %q", id)
	}
	if err := m.choose(id, true); err != nil {
		return Info{}, err
	}
	m.enable(in)
	return in.info, nil
}

// shelve puts an official module back in the list, unless something saved
// here uses it. Callers hold mu.
func (m *Manager) shelve(in *installed) error {
	if m.Choices == nil {
		return fmt.Errorf("module %s comes with capivaraflow and cannot be removed", in.info.Module)
	}
	used, err := m.Choices.Used()
	if err != nil {
		return err
	}
	if n := in.uses(used); n > 0 {
		return fmt.Errorf("%s is used by %d workflow(s) or connection(s); take it out of them first", in.info.Name, n)
	}
	if err := m.choose(in.info.Module, false); err != nil {
		return err
	}
	m.disable(in)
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
	chosen[id] = on
	return m.Choices.Save(chosen)
}
