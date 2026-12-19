package api

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A table exported as CSV never hands a spreadsheet a formula: text that
// starts with =, +, -, @, a tab or a carriage return gets a leading ', while
// numbers stay numbers; importing the file back gives the original text.
func TestCSVExportNeutralisesFormulas(t *testing.T) {
	ctlServer(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "t.yaml")
	if err := os.WriteFile(p, []byte("table: notes\ncolumns:\n  - { name: note, type: text }\n  - { name: n, type: number }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	ctlIn(t, `[{"note":"=1+1","n":-5},{"note":"+SUM(A1)"},{"note":"-2+3"},{"note":"@cmd"},{"note":"\tx"},{"note":"\rx"},{"note":"plain"}]`,
		"data", "table", "rows", "insert", "notes", "-f", "-")
	out := filepath.Join(dir, "out.csv")
	ctlOK(t, "data", "table", "export", "notes", "-o", out)
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var notes, nums []string
	for _, r := range recs[1:] {
		notes, nums = append(notes, r[1]), append(nums, r[2])
	}
	want := []string{"'=1+1", "'+SUM(A1)", "'-2+3", "'@cmd", "'\tx", "'\rx", "plain"}
	if strings.Join(notes, "|") != strings.Join(want, "|") {
		t.Errorf("exported notes %q, want %q", notes, want)
	}
	if nums[0] != "-5" {
		t.Errorf("a negative number was changed: %q", nums[0])
	}
	ctlOK(t, "data", "table", "import", "back", out, "--create")
	has(t, ctlOK(t, "data", "table", "rows", "ls", "back", "-o", "json"), `"note": "=1+1"`, `"note": "@cmd"`)
}
