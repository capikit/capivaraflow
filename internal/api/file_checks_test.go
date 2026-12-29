package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capi diff and capi apply tell what a file asks for that is not there: a
// setting a block of an app does not have, a table nobody made. With --strict
// nothing is applied.
func TestFilesAreCheckedForWhatIsNotThere(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	file := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	app := file("app.yaml", `app: Quotes
pages:
  - title: Home
    blocks:
      - { type: stat, w: 4, h: 2, with: { lable: Rate, table: qotes, op: count } }
`)
	flow := file("flow.yaml", `workflow: Read quotes
steps:
  - name: Start
    type: trigger.manual
  - name: Read
    type: table.query
    with:
      table: qotes
`)
	told := []string{`page "Home": a stat has no "lable"`, `there is no table "qotes" in this workspace`, `line 8: step "Read": there is no table "qotes"`}

	out := ctlOK(t, "diff", "-f", app, "-f", flow)
	has(t, out, append(told, "warning: ")...)
	if strings.Contains(out, "error:") {
		t.Errorf("a warning is no error: %s", out)
	}
	for _, args := range [][]string{{"diff"}, {"apply"}} {
		for _, want := range told {
			ctlFails(t, want, append(args, "--strict", "-f", app, "-f", flow)...)
		}
	}
	if code := f.get(t, "/apps/quotes", nil); code != 404 {
		t.Errorf("--strict applied the app: %d", code)
	}
	has(t, ctlOK(t, "apply", "-f", app, "-f", flow), append(told, `app "Quotes" created`, `workflow "Read quotes" created`)...)

	// The table comes in the same command, or a step or a form makes it: there
	// is nothing to tell, whatever the order.
	table := file("table.yaml", "table: qotes\ncolumns: [{ name: price, type: number }]\n")
	fill := file("fill.yaml", "workflow: Fill quotes\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Add\n    type: table.insert\n    with: { table: qotes }\n")
	form := file("form.yaml", "app: Ask\npages:\n  - title: Home\n    blocks:\n      - { type: form, w: 4, h: 4, with: { table: qotes, fields: [{ column: price, type: number }] } }\n")
	for _, maker := range []string{table, fill, form} {
		if out := ctlOK(t, "diff", "--strict", "-f", flow, "-f", maker); strings.Contains(out, "there is no table") {
			t.Errorf("%s makes the table: %s", filepath.Base(maker), out)
		}
	}
	ctlOK(t, "apply", "--strict", "-f", flow, "-f", table)
	if out := ctlOK(t, "diff", "-f", app, "-f", flow); strings.Contains(out, "there is no table") {
		t.Errorf("the table is there now: %s", out)
	}

	// A file that cannot be read stops the command before the first one is applied.
	ctlFails(t, "nowhere.yaml", "apply", "-f", form, "-f", filepath.Join(dir, "nowhere.yaml"))
	if code := f.get(t, "/apps/ask", nil); code != 404 {
		t.Errorf("a file was applied before all of them were read: %d", code)
	}
}

// capi export names the steps that carry what looks like a key, beside the
// file and not in it.
func TestExportNamesTypedKeys(t *testing.T) {
	ctlServer(t)
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.yaml"), filepath.Join(dir, "out.yaml")
	if err := os.WriteFile(in, []byte(`workflow: Orders
steps:
  - name: Start
    type: trigger.manual
  - name: Ask
    type: http.request
    with: { url: https://api.example.com/orders, headers: { X-Api-Key: example-key, Accept: text/plain } }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", in)
	said := ctlOK(t, "export", "Orders", "-o", out)
	has(t, said, `note: step "Ask", headers: X-Api-Key looks like a key`)
	if strings.Contains(said, "Accept") || strings.Contains(said, "example-key") {
		t.Errorf("only the name of what looks like a key: %s", said)
	}
	data, err := os.ReadFile(out)
	if err != nil || strings.Contains(string(data), "note:") {
		t.Errorf("the file: %v\n%s", err, data)
	}
}
