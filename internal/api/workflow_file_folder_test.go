package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A workflow file says the folder it is in: export writes it, apply puts a
// new workflow there and moves one that exists, and a file without the line
// leaves the workflow where it is.
func TestWorkflowFileSaysItsFolder(t *testing.T) {
	ctlServer(t)
	ctlOK(t, "workspace", "project", "create", "Sales")
	for _, args := range [][]string{{"Quotes"}, {"2026", "--parent", "Quotes"}, {"2026"}} {
		ctlOK(t, append(append([]string{"workspace", "folder", "create"}, args...), "--project", "Sales")...)
	}
	file := filepath.Join(t.TempDir(), "quote.yaml")
	write := func(place string) {
		t.Helper()
		body := "workflow: Quote requests\nproject: Sales\n" + place + "steps:\n  - name: Start\n    type: trigger.manual\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exported := func(want string) {
		t.Helper()
		out := ctlOK(t, "export", "Quote requests")
		if got := strings.Contains(out, "folder:"); got != (want != "") || !strings.Contains(out, want) {
			t.Errorf("the exported file should say %q:\n%s", want, out)
		}
	}

	write("folder: Quotes/2026\n")
	has(t, ctlOK(t, "apply", "-f", file, "--publish"), "created", "published as version 1")
	exported("folder: Quotes/2026\n")
	has(t, ctlOK(t, "diff", "-f", file), "unchanged")

	// A path that is whole finds the folder outside of the others.
	write("folder: 2026\n")
	has(t, ctlOK(t, "diff", "-f", file), "folder", "Quotes/2026")
	exported("folder: Quotes/2026\n") // diff changes nothing
	out := ctlOK(t, "apply", "-f", file, "--publish")
	has(t, out, "updated")
	if strings.Contains(out, "version 2") {
		t.Errorf("a move published a version with the same steps: %s", out)
	}
	exported("folder: \"2026\"\n")

	// No folder: in the file: it stays.
	write("")
	has(t, ctlOK(t, "apply", "-f", file), "unchanged")
	exported("folder: \"2026\"\n")

	write("folder: Invoices\n")
	ctlFails(t, `there is no folder "Invoices" in project "Sales"`, "apply", "-f", file)
	exported("folder: \"2026\"\n")
}

// Applying with --publish publishes the draft that is waiting, also when an
// earlier apply of the same file already changed it, and only once.
func TestApplyPublishesTheDraftThatWaits(t *testing.T) {
	ctlServer(t)
	file := filepath.Join(t.TempDir(), "report.yaml")
	write := func(rest string) {
		t.Helper()
		body := "workflow: Report\n" + rest + "steps:\n  - name: Start\n    type: trigger.manual\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	has(t, ctlOK(t, "apply", "-f", file, "--publish"), "published as version 1")
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(body, "  - name: Then\n    type: core.noop\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := ctlOK(t, "apply", "-f", file); !strings.Contains(out, "updated") || strings.Contains(out, "published as") {
		t.Errorf("apply alone changes the draft: %s", out)
	}
	has(t, ctlOK(t, "apply", "-f", file, "--publish"), "published as version 2")
	if out := ctlOK(t, "apply", "-f", file, "--publish"); strings.Contains(out, "published as") {
		t.Errorf("published again without a change: %s", out)
	}
}
