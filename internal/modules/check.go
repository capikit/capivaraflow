package modules

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"capivaraflow/internal/nodes"
)

// Report is what a module's folder holds, checked without a server.
type Report struct {
	Info
	Steps []Step `json:"steps"`
	// Untranslated counts, for each language of the panel besides English,
	// the module's texts without a translation. It installs all the same.
	Untranslated map[string]int `json:"untranslated,omitempty"`
}

// Step is one step or trigger a module adds.
type Step struct {
	Type       string     `json:"type"`
	Name       string     `json:"name"`
	Trigger    bool       `json:"trigger,omitempty"`
	Risk       nodes.Risk `json:"risk,omitempty"`
	Script     string     `json:"script,omitempty"`
	Connection string     `json:"connection,omitempty"`
}

var executeRe = regexp.MustCompile(`\bexecute\b`)

// CheckDir checks the folder of a module as installing it would, and what an
// installation finds out only later: the folder's name and the names that are
// taken. reserved are the names of capivaraflow's own steps; versions is the
// ledger of the official modules (modules/versions.json).
func CheckDir(dir string, reserved func(string) bool, versions []byte) (Report, error) {
	full, err := filepath.Abs(dir)
	if err != nil {
		return Report{}, err
	}
	root, err := os.OpenRoot(full)
	if err != nil {
		return Report{}, err
	}
	defer root.Close()
	files, err := readFiles(root.FS())
	if err != nil {
		return Report{}, err
	}
	if files["module.yaml"] == nil {
		return Report{}, errors.New("there is no module.yaml in this folder")
	}
	man, code, err := readFS(memFS(files))
	if err != nil {
		return Report{}, err
	}
	if name := filepath.Base(full); name != man.Module {
		return Report{}, fmt.Errorf("the folder is called %s and the module %s: give both the same name", name, man.Module)
	}
	if reserved(man.Module) {
		return Report{}, fmt.Errorf("module: the name %q is used by capivaraflow's own steps; choose another", man.Module)
	}
	var l Ledger
	if err := json.Unmarshal(versions, &l); err != nil {
		return Report{}, err
	}
	_, official := l.Modules[man.Module]
	// The official ones are edited in capivaraflow's repository, beside the ledger.
	if _, err := os.Stat(filepath.Join(filepath.Dir(full), "versions.json")); err != nil {
		if official {
			return Report{}, fmt.Errorf("module: %q is the name of an official module; choose another", man.Module)
		}
		if err := checkBorrowed(man); err != nil {
			return Report{}, err
		}
	}
	look, err := readFace(memFS(files), man)
	if err != nil {
		return Report{}, err
	}
	man.setLogo(look)
	r := Report{Info: infoOf(man), Steps: []Step{}, Untranslated: map[string]int{}}
	r.Digest, r.Community = digestOf(files), !official
	for _, n := range man.Nodes {
		if n.Script != "" && !executeRe.MatchString(code[n.Script]) {
			return Report{}, fmt.Errorf("step %q: %s has no function execute(input)", n.Type, n.Script)
		}
		r.Steps = append(r.Steps, Step{Type: man.typeOf(n.Type, n.As), Name: n.DisplayName, Risk: n.Risk, Script: n.Script, Connection: n.Credential})
	}
	for _, t := range man.Triggers {
		r.Steps = append(r.Steps, Step{Type: man.typeOf(t.Type, t.As), Name: t.DisplayName, Trigger: true, Connection: t.Credential})
	}
	texts := man.texts()
	for _, loc := range Locales {
		if missing := len(texts) - len(look.texts[loc]); missing > 0 {
			r.Untranslated[loc] = missing
		}
	}
	return r, nil
}

// ValidID says whether a module may have this name.
func ValidID(id string) bool { return idRe.MatchString(id) }
