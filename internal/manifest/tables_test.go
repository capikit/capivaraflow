package manifest

import (
	"strings"
	"testing"
)

const tablesFlow = `workflow: Quotes
steps:
  - name: Start
    type: trigger.manual
  - name: Read
    type: table.query
    with:
      table: qotes
  - name: Any
    type: table.query
    with: { table: "{{ $json.table }}" }
  - name: Off
    type: table.query
    with: { table: gone }
    disabled: true
  - name: Keep
    type: table.insert
    with: { table: kept, mode: auto }
  - name: Kept
    type: table.query
    with: { table: Kept }
  - name: Fill
    type: table.upsert
    with: { table: made_by_hand, createTable: false, key: id }
`

// A step that uses a table that is not there is told, with its line, unless a
// step of the workflow makes the table or only a run knows its name.
func TestMissingTablesOfAWorkflow(t *testing.T) {
	m, probs := Parse([]byte(tablesFlow))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	var got []string
	for _, p := range m.MissingTables(catalog(t), []string{"orders"}) {
		if !p.Warning {
			t.Errorf("not a warning: %s", p)
		}
		got = append(got, p.String())
	}
	want := []string{`line 8: step "Read": there is no table "qotes"`, `line 22: step "Fill": there is no table "made_by_hand"`}
	if len(got) != len(want) || !strings.HasPrefix(got[0], want[0]) || !strings.HasPrefix(got[1], want[1]) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if left := m.MissingTables(catalog(t), []string{"Qotes", "made_by_hand"}); len(left) > 0 {
		t.Errorf("tables that are there: %v", left)
	}
	if made := m.TablesMade(); len(made) != 1 || made[0] != "kept" {
		t.Errorf("tables the steps make: %q", made)
	}
}

func TestMissingTablesOfAnApp(t *testing.T) {
	a, err := ParseApp([]byte(`app: Quotes
pages:
  - title: Home
    blocks:
      - { type: chart, with: { table: qotes, x: day, y: price } }
      - { type: table, with: { table: answers } }
      - { type: table, with: { table: orders } }
      - { type: form, with: { table: answers, fields: [{ column: name, type: text }] } }
`))
	if err != nil {
		t.Fatal(err)
	}
	got := AppMissingTables(a, []string{"orders"})
	if len(got) != 1 || !strings.Contains(got[0], `page "Home": there is no table "qotes"`) || !strings.Contains(got[0], "the chart shows nothing") {
		t.Errorf("got %q", got)
	}
	if made := AppTablesMade(a); len(made) != 1 || made[0] != "answers" {
		t.Errorf("tables the forms make: %q", made)
	}
}
