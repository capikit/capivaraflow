package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Whoever deletes a table, or renames or deletes a column, is told what names
// it: the steps as they are edited and as they are published, and the apps.
func TestWhatUsesATable(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	apply := func(name, text string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		ctlOK(t, "apply", "-f", p)
	}
	for _, table := range []string{"customers", "orders"} {
		apply(table+".yaml", "table: "+table+"\ncolumns:\n  - { name: email, type: text }\n  - { name: email_ok, type: boolean }\n")
	}
	welcome := func(table string) string {
		return `workflow: Welcome
steps:
  - { name: Start, type: trigger.manual }
  - { name: Save the person, type: table.insert, with: { table: ` + table + `, values: { email: "ana@example.com" } } }
  - { name: Count, type: table.query, with: { table: ` + table + ` } }
`
	}
	apply("welcome.yaml", welcome("customers"))
	apply("other.yaml", "workflow: Orders of the day\nsteps:\n  - { name: Start, type: trigger.manual }\n  - { name: Read, type: table.query, with: { table: orders } }\n")
	apply("app.yaml", `app: Front desk
pages:
  - title: Home
    blocks:
      - { type: table, x: 0, y: 0, w: 12, h: 6, with: { table: customers, columns: "email_ok" } }
`)

	has(t, ctlOK(t, "table", "uses", "customers"), "workflow", "Welcome", "Save the person, Count", "app", "Front desk")
	if out := ctlOK(t, "table", "uses", "customers"); strings.Contains(out, "Orders") {
		t.Errorf("what uses another table is listed:\n%s", out)
	}
	// A column: only what mentions it, as a word of its own.
	email := ctlOK(t, "table", "uses", "customers", "--column", "email")
	has(t, email, "Save the person")
	if strings.Contains(email, "Count") || strings.Contains(email, "Front desk") {
		t.Errorf("what does not mention the column is listed:\n%s", email)
	}
	has(t, ctlOK(t, "table", "uses", "customers", "--column", "email_ok"), "Front desk")
	ctlFails(t, "not found", "table", "uses", "nope")

	// The published version still uses the table that the draft left.
	ctlOK(t, "workflow", "publish", "Welcome")
	apply("welcome.yaml", welcome("orders"))
	wfs, err := f.st.WorkflowsIn(context.Background(), f.ws)
	if err != nil || len(wfs) != 2 {
		t.Fatalf("workflows: %v (%v)", wfs, err)
	}
	has(t, ctlOK(t, "table", "uses", "orders"), "Welcome", "Orders of the day")
	has(t, ctlOK(t, "table", "uses", "customers"), "Welcome")
}
