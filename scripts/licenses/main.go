// Command licenses writes the licences and notices of everything the
// released binary contains: the Go modules linked into it and the packages
// of the web interface. It fails when one has no licence file it can find or
// is under a licence the project does not take (see AGENTS.md).
//
//	go run ./scripts/licenses > THIRD_PARTY_NOTICES.txt
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const web = "internal/ui/web"

// tools are what builds and tests the interface and is not part of it.
var tools = regexp.MustCompile(`^(@eslint/|@playwright/|@types/|@sveltejs/(adapter|vite)|@tailwindcss/|eslint|prettier|globals$|shadcn-svelte$|svelte-check$|typescript|vite$|tailwindcss$)`)

// refused are licences that would bind the whole program. Only a text's
// title counts: the MPL, which is fine, names the GPL further down.
var refused = regexp.MustCompile(`(?i)GNU (AFFERO |LESSER |LIBRARY )?GENERAL PUBLIC LICENSE|Business Source License|Server Side Public License`)

type part struct{ name, version, dir string }

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func run(w io.Writer) error {
	mods, err := goModules()
	if err != nil {
		return err
	}
	pkgs, err := webPackages(web)
	if err != nil {
		return err
	}
	notice, err := os.ReadFile("NOTICE")
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s\n", bytes.TrimSpace(notice))
	return write(w, mods, pkgs)
}

func write(w io.Writer, sections ...[]part) error {
	titles := []string{"Go modules", "Web interface"}
	var problems []error
	for i, list := range sections {
		fmt.Fprintf(w, "\n\n%s\n%s\n", titles[i], strings.Repeat("=", len(titles[i])))
		for _, p := range list {
			text, err := texts(p.dir)
			if err != nil {
				problems = append(problems, fmt.Errorf("%s %s: %w", p.name, p.version, err))
				continue
			}
			fmt.Fprintf(w, "\n--- %s %s ---\n\n%s\n", p.name, p.version, text)
		}
	}
	return errors.Join(problems...)
}

// goModules are the modules linked into the binary, for Linux.
func goModules() ([]part, error) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", ".")
	cmd.Env = append(os.Environ(), "GOOS=linux")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	seen := map[string]part{}
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Split(l, "\t"); len(f) == 3 {
			seen[f[0]] = part{f[0], f[1], f[2]}
		}
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return nil, err
	}
	version, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		return nil, err
	}
	seen["Go"] = part{"Go", strings.TrimSpace(string(version)), strings.TrimSpace(string(root))}
	return sorted(seen), nil
}

// webPackages are the packages of the interface and what they need.
func webPackages(dir string) ([]part, error) {
	type manifest struct {
		Version         string            `json:"version"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	read := func(dir string) (m manifest, err error) {
		b, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err == nil {
			err = json.Unmarshal(b, &m)
		}
		return m, err
	}
	top, err := read(dir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil {
		return nil, fmt.Errorf("run bun install in %s first: %w", dir, err)
	}
	seen := map[string]part{}
	var add func(from, name string)
	add = func(from, name string) {
		if tools.MatchString(name) {
			return
		}
		// The nearest node_modules, going up, as Node looks for it.
		for d := from; ; d = filepath.Dir(d) {
			at := filepath.Join(d, "node_modules", name)
			if m, err := read(at); err == nil {
				if key := name + " " + m.Version; seen[key].name == "" {
					seen[key] = part{name, m.Version, at}
					for dep := range m.Dependencies {
						add(at, dep)
					}
				}
				return
			}
			if d == dir || d == "." || d == "/" {
				return // optional, not installed here
			}
		}
	}
	for _, deps := range []map[string]string{top.Dependencies, top.DevDependencies} {
		for name := range deps {
			add(dir, name)
		}
	}
	return sorted(seen), nil
}

func sorted(m map[string]part) []part {
	out := make([]part, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name+" "+out[i].version < out[j].name+" "+out[j].version })
	return out
}

var fileName = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice|ofl)([.-].*)?$`)

// texts is what a part's licence and notice files say.
func texts(dir string) (string, error) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var out []string
	for _, f := range list {
		if f.IsDir() || !fileName.MatchString(f.Name()) || strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return "", err
		}
		if m := refused.Find(b[:min(len(b), 300)]); m != nil {
			return "", fmt.Errorf("%s is under a licence this project does not take: %s", f.Name(), m)
		}
		out = append(out, strings.TrimSpace(string(b)))
	}
	if len(out) > 0 {
		return strings.Join(out, "\n\n"), nil
	}
	// Some packages only name their licence.
	var m struct {
		License string `json:"license"`
		Author  any    `json:"author"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(b, &m) != nil || m.License == "" {
		return "", errors.New("no licence found")
	}
	if strings.Contains(m.License, "GPL") {
		return "", fmt.Errorf("under a licence this project does not take: %s", m.License)
	}
	author, _ := m.Author.(string)
	if a, ok := m.Author.(map[string]any); ok {
		author, _ = a["name"].(string)
	}
	if author != "" {
		return "Licence: " + m.License + ". Author: " + author, nil
	}
	return "Licence: " + m.License, nil
}
