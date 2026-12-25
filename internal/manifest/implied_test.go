package manifest

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func buildFile(t *testing.T, file string, old *domain.Graph) (domain.Graph, []Problem) {
	t.Helper()
	m, probs := Parse([]byte(file))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	return Build(m, catalog(t), old)
}

// The example of the documentation: "cron:" alone is a schedule by cron, and
// "json:" alone a body of JSON. Before, both were stored and did nothing.
func TestASettingMakesItsChoiceInAFile(t *testing.T) {
	g, probs := buildFile(t, `workflow: Daily rate
steps:
  - name: Every morning
    type: trigger.schedule
    with: { cron: "0 8 * * 1-5" }
  - name: Tell
    type: http.request
    with: { method: POST, url: https://example.com, json: "{\"a\": 1}" }
`, nil)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	if p := g.Node("Every morning").Params; p["mode"] != "cron" || p["cron"] != "0 8 * * 1-5" {
		t.Errorf("schedule: %v", p)
	}
	if p := g.Node("Tell").Params; p["bodyType"] != "json" {
		t.Errorf("request: %v", p)
	}
}

func TestASettingThatDoesNothingIsTold(t *testing.T) {
	_, probs := buildFile(t, `workflow: X
steps:
  - name: Start
    type: trigger.schedule
    with: { mode: interval, cron: "0 8 * * 1" }
  - name: Total
    type: table.query
    with: { table: sales, column: price }
`, nil)
	if len(probs) != 2 || !probs[0].Warning || !probs[1].Warning ||
		!strings.Contains(probs[0].Message, `"cron" does nothing while mode is "interval"`) ||
		!strings.Contains(probs[1].Message, `"column" does nothing while operation is "rows"`) {
		t.Fatalf("problems: %v", probs)
	}
}

// What a step still holds from a choice made before is left out of the file,
// where it would read as if it counted, and stays in the step.
func TestExportLeavesOutWhatDoesNothing(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{{ID: "s", Name: "Often", Type: "trigger.schedule",
		Params: map[string]any{"mode": "interval", "minutes": 15.0, "cron": "0 8 * * 1"}}}}
	out, err := Export(domain.Workflow{Name: "X", Graph: g}, "", catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "cron:") || !strings.Contains(string(out), "minutes: 15") {
		t.Fatalf("export:\n%s", out)
	}
	again, probs := buildFile(t, string(out), &g)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	if p := again.Node("Often").Params; p["mode"] != "interval" || p["minutes"] != 15.0 || p["cron"] != "0 8 * * 1" {
		t.Fatalf("applying the file again changed the step: %v", p)
	}
}

// What a file asks for and no run would do is told with its line: a choice
// that does not exist, and an expression that reads a step that is not there.
func TestAFileIsReadAsAWhole(t *testing.T) {
	_, probs := buildFile(t, `workflow: X
steps:
  - name: Start
    type: trigger.schedule
    with: { mode: monthly }
  - name: Label
    type: core.set
    with: { fields: { who: '{{ $("Client").item.json.name }}' } }
`, nil)
	if len(probs) != 2 || probs[0].Line != 3 || !probs[0].Warning || probs[1].Line != 6 || !probs[1].Warning ||
		!strings.Contains(probs[0].Message, `mode cannot be "monthly"; it is one of: interval, cron`) ||
		!strings.Contains(probs[1].Message, `reads the step "Client", and there is none with this name`) {
		t.Fatalf("problems: %v", probs)
	}
}
