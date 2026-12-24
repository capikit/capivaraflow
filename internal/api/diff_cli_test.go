package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capi diff covers every kind of file, says each field that differs and
// changes nothing; apply --dry-run is the same.
func TestDiffEveryKind(t *testing.T) {
	ctlServer(t)
	ctlOK(t, "workspace", "project", "create", "Finance")
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	flow := "workflow: Report\ndescription: %s\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Fetch\n    type: http.request\n    with: { url: \"https://%s.example.com\" }\n"
	fill := func(d, h string) string {
		return strings.Replace(strings.Replace(flow, "%s", d, 1), "%s", h, 1)
	}
	app := "app: Prices\nslug: prices\npages:\n  - title: Home\n    blocks:\n      - { type: text, x: 0, y: 0, w: 4, h: 2, with: { text: %s } }\n"
	wf := write("wf.yaml", fill("one", "a"))
	ap := write("app.yaml", strings.Replace(app, "%s", "Hello", 1))
	tb := write("t.yaml", "table: quotes\ncolumns:\n  - { name: coin, type: text }\n")

	out := ctlOK(t, "diff", "-f", wf, ap, tb)
	has(t, out, "workflow/Report would be created", "app/prices would be created", "table/quotes would be created")
	has(t, ctlOK(t, "diff", "-f", wf), "would be created") // nothing was made
	ctlOK(t, "apply", "-f", wf, ap, tb)
	has(t, ctlOK(t, "diff", "-f", wf, ap, tb), "workflow/Report unchanged", "app/prices unchanged", "table/quotes unchanged")

	write("wf.yaml", fill("two", "b"))
	write("app.yaml", "project: Finance\n"+strings.Replace(app, "%s", "Bye", 1))
	write("t.yaml", "table: quotes\nproject: Finance\ncolumns:\n  - { name: coin, type: number }\n  - { name: price, type: number }\n")
	for _, args := range [][]string{{"diff", "-f", wf, ap, tb}, {"apply", "--dry-run", "-f", wf, ap, tb}} {
		has(t, ctlOK(t, args...),
			"workflow/Report would be updated", `~ description: "one" -> "two"`,
			`~ steps.Fetch.with.url: "https://a.example.com" -> "https://b.example.com"`,
			"app/prices would be updated", `"Hello" -> "Bye"`, `+ project: "Finance"`,
			"table/quotes would be updated", `+ columns.price: "number"`)
	}
	has(t, ctlOK(t, "diff", "-f", wf, "-o", "json"), `"field": "description"`, `"dryRun": true`)

	bad := write("bad.yaml", "workflow: Broken\nsteps:\n  - name: X\n    type: no.such.step\n")
	ctlFails(t, "1 file(s) with errors", "diff", "-f", bad, wf)
	odd := write("odd.yaml", "workflow: Odd\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Fetch\n    type: http.request\n    with: { url: \"https://a.example.com\", nothing: 1 }\n")
	ctlOK(t, "diff", "-f", odd)
	ctlFails(t, "1 file(s) with errors", "diff", "--strict", "-f", odd)
	ctlFails(t, "1 file(s) with errors", "diff", "-f", write("a2.yaml", "app: X\nproject: Nowhere\npages: []\n"))
	ctlFails(t, "1 file(s) with errors", "diff", "-f", write("t2.yaml", "table: x\nproject: Nowhere\ncolumns: []\n"))
	ctlFails(t, "1 file(s) with errors", "diff", "-f", write("t3.yaml", "table: x\nwhat: 1\n"))
	ctlFails(t, "the file must start with", "diff", "-f", write("none.yaml", "x: 1\n"))
}

// A secret typed in a file is never in what diff shows.
func TestDiffHidesSecrets(t *testing.T) {
	f := ctlServer(t)
	_ = f
	dir := t.TempDir()
	p := filepath.Join(dir, "wf.yaml")
	put := func(v string) {
		if err := os.WriteFile(p, []byte("workflow: Hook\nsteps:\n  - name: Start\n    type: trigger.webhook\n    with: { path: hook, auth: header, headerName: X-Test, secret: "+v+" }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("first-made-up")
	ctlOK(t, "apply", "-f", p)
	put("second-made-up")
	if out := ctlOK(t, "diff", "-f", p); strings.Contains(out, "made-up") {
		t.Errorf("a secret was printed:\n%s", out)
	}
}

func TestAPICommand(t *testing.T) {
	ctlServer(t)
	out := ctlOK(t, "api")
	has(t, out, "SECTION", "Infrastructure", "capi api backup")
	for _, line := range strings.Split(out+ctlOK(t, "api", "infra"), "\n") {
		if len([]rune(line)) > 80 {
			t.Errorf("wider than a terminal: %q", line)
		}
	}
	has(t, ctlOK(t, "api", "infra"), "INFRASTRUCTURE", "/workspaces/{ws}/infra", "One in full")
	has(t, ctlOK(t, "api", "POST", "/update"), "Who: anyone signed in, or an API key", "made first and the server restarts")
	has(t, ctlOK(t, "api", "/setup", "-o", "json"), `"path": "/setup"`)
	has(t, ctlOK(t, "api", "-o", "markdown"), "| Method | Path | Access |")
	ctlFails(t, "no route of the API is about", "api", "nothing-like-it")
	ctlFails(t, "unknown output", "api", "-o", "xml")
}
