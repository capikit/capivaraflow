package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/userdata"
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
		"table", "row", "create", "notes", "-f", "-")
	out := filepath.Join(dir, "out.csv")
	ctlOK(t, "table", "export", "notes", "-o", out)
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
	ctlOK(t, "table", "import", "back", out, "--create")
	has(t, ctlOK(t, "table", "row", "ls", "back", "-o", "json"), `"note": "=1+1"`, `"note": "@cmd"`)
}

// The file for a spreadsheet program: values apart by semicolons with a comma
// in decimals, the mark that says it is UTF-8, dates on the reader's clock. It
// comes back into a table with the same values. The plain file stays what
// scripts read.
func TestCSVExportForSpreadsheets(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "t.yaml")
	if err := os.WriteFile(p, []byte("table: sales\ncolumns:\n  - { name: city, type: text }\n  - { name: total, type: number }\n  - { name: paid, type: boolean }\n  - { name: day, type: date }\n  - { name: at, type: date }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	ctlIn(t, `[{"city":"São Paulo","total":1234.5,"paid":true,"day":"2026-03-01","at":"2026-03-01T14:30:00Z"},{"city":"Belém; PA","total":-3}]`,
		"table", "row", "create", "sales", "-f", "-")
	export := func(args ...string) string {
		t.Helper()
		out := filepath.Join(dir, "out.csv")
		ctlOK(t, append([]string{"table", "export", "sales", "-o", out}, args...)...)
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	plain := export()
	has(t, plain, "id,city,total,paid,day,at,created_at,updated_at\n", "1,São Paulo,1234.5,true,2026-03-01T00:00:00Z,2026-03-01T14:30:00Z,", "2,Belém; PA,-3,,,,")
	if strings.HasPrefix(plain, "\ufeff") {
		t.Error("the plain file has a mark that scripts trip over")
	}
	brazil := export("--separator", "semicolon", "--bom", "--tz", "America/Sao_Paulo")
	if !strings.HasPrefix(brazil, "\ufeffid;city;total;paid;day;at;created_at;updated_at\n") {
		t.Errorf("the head of the file: %.80q", brazil)
	}
	has(t, brazil, "1;São Paulo;1234,5;true;2026-03-01;2026-03-01 11:30:00;", `2;"Belém; PA";-3;;;;`)
	has(t, export("--separator", "tab"), "1\tSão Paulo\t1234.5\ttrue\t")
	ctlFails(t, "comma, semicolon or tab", "table", "export", "sales", "--separator", "pipe")
	ctlFails(t, "time zone", "table", "export", "sales", "--tz", "Mars/Olympus")

	// Back into another table, read on the same clock.
	ctlOK(t, "table", "create", "back")
	req, _ := http.NewRequest("POST", f.server+"/api/v1/workspaces/"+f.ws+"/tables/back/import?tz=America%2FSao_Paulo", strings.NewReader(brazil))
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("importing it back: %v %v", res, err)
	}
	res.Body.Close()
	rows, _, err := f.api.UserData.Select(t.Context(), f.ws, "back", userdata.Query{Sort: []userdata.Sort{{Column: "id"}}})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %v (%v)", rows, err)
	}
	for column, want := range map[string]any{"city": "São Paulo", "total": 1234.5, "paid": true, "day": "2026-03-01T00:00:00Z"} {
		if got := rows[0][column]; got != want {
			t.Errorf("%s came back as %v (%T), want %v", column, got, got, want)
		}
	}
	at, err := time.Parse(time.RFC3339, fmt.Sprint(rows[0]["at"]))
	if err != nil || !at.Equal(time.Date(2026, 3, 1, 14, 30, 0, 0, time.UTC)) {
		t.Errorf("the moment came back as %v (%v)", rows[0]["at"], err)
	}
	if rows[1]["city"] != "Belém; PA" || fmt.Sprint(rows[1]["total"]) != "-3" {
		t.Errorf("second row: %v", rows[1])
	}
}

// Rows are found by words, from the terminal, the API and an external agent.
func TestRowsAreFoundByWords(t *testing.T) {
	f := ctlServer(t)
	ctlOK(t, "table", "create", "customers", "--column", "name:text", "--column", "city:text")
	ctlIn(t, `[{"name":"João Álvares","city":"Belém"},{"name":"Ana Lima","city":"Lisboa"}]`, "table", "row", "create", "customers", "-f", "-")
	out := ctlOK(t, "table", "row", "ls", "customers", "--search", "joao belem")
	has(t, out, "João Álvares")
	if strings.Contains(out, "Ana Lima") {
		t.Errorf("a row without the words is listed:\n%s", out)
	}
	var page struct {
		Rows  []userdata.Row
		Total int
	}
	if code := f.get(t, "/tables/customers/rows?search=LIMA", &page); code != 200 || page.Total != 1 || page.Rows[0]["name"] != "Ana Lima" {
		t.Errorf("searching by the API answered %d %+v", code, page)
	}
	f.api.MCP = true
	found := f.tool(t, "query_table", map[string]any{"table": "customers", "search": "lisboa"})
	if !strings.Contains(found, "Ana Lima") || strings.Contains(found, "João") {
		t.Errorf("query_table answered %s", found)
	}
}
