package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/app"
	"capivaraflow/internal/modules"
	official "capivaraflow/modules"
)

func moduleRun(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := moduleCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestNewModuleIsAlreadyRight(t *testing.T) {
	t.Chdir(t.TempDir())
	if out, err := moduleRun("new", "tickets", "--script", "--name", `Ana's "shop": tickets`); err != nil {
		t.Fatal(out, err)
	}
	out, err := moduleRun("check", "tickets")
	if err != nil {
		t.Fatal(out, err)
	}
	for _, want := range []string{`Ana's "shop": tickets 0.1.0 (tickets): no problems found.`, "api.github.com", "tickets.repository", "summary.js", "Connections:  none", "Not translated to pt-BR"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in:\n%s", want, out)
		}
	}
	out, err = moduleRun("check", "tickets", "-o", "json")
	var r modules.Report
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || len(r.Steps) != 2 || r.Digest == "" || !r.Community {
		t.Fatal(out, err)
	}
	if _, err := moduleRun("check", "tickets", "-o", "yaml"); err == nil {
		t.Error("an output it does not have")
	}
	// Inside the folder, without naming it.
	t.Chdir("tickets")
	if out, err := moduleRun("check"); err != nil {
		t.Error(out, err)
	}
}

// The parts of the example that are commented out work when a person takes
// the # off.
func TestNewModuleWithAConnection(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := moduleRun("new", "tickets"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile("tickets/module.yaml")
	y := string(b)
	for _, line := range []string{"credentials:", "  - name: account", "    displayName:", "    fields:", "      - {name: token", "credential: account", "headers: {"} {
		if !strings.Contains(y, "# "+line) {
			t.Fatalf("no commented %q in the example", line)
		}
		y = strings.Replace(y, "# "+line, line, 1)
	}
	_ = os.WriteFile("tickets/module.yaml", []byte(y), 0o644)
	if out, err := moduleRun("check", "tickets"); err != nil || !strings.Contains(out, "tickets.account") {
		t.Fatal(out, err)
	}
}

func TestNewModuleRefuses(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, want := range map[string]string{"Tickets": "lowercase", "../x": "lowercase", "slack": "own steps", "core": "own steps", "notion": "official module"} {
		if _, err := moduleRun("new", name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left, _ := os.ReadDir("."); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	_ = os.Mkdir("mine", 0o755)
	_ = os.WriteFile("mine/notes.txt", []byte("keep"), 0o644)
	if _, err := moduleRun("new", "mine"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Error(err)
	}
	if b, _ := os.ReadFile("mine/notes.txt"); string(b) != "keep" {
		t.Error("a folder that was there changed")
	}
}

// The official modules pass the same check, and the names they answer to
// from before modules are the ones kept for them.
func TestOfficialModulesPassTheCheck(t *testing.T) {
	dirs, _ := filepath.Glob("../../modules/*/module.yaml")
	if len(dirs) == 0 {
		t.Fatal("no modules")
	}
	own, older := app.OwnNames(), []string{}
	for _, f := range dirs {
		dir := filepath.Dir(f)
		r, err := checkModule(dir)
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		if r.Community {
			t.Errorf("%s is official", dir)
		}
		for _, s := range r.Steps {
			if first, _, _ := strings.Cut(s.Type, "."); first != r.Module && !own[first] {
				older = append(older, first)
			}
		}
	}
	slices.Sort(older)
	if !slices.Equal(slices.Compact(older), official.Older) {
		t.Errorf("older names: %v, official.Older has %v", older, official.Older)
	}
}
