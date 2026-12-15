package manifest

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
)

func TestErrorWorkflowSetting(t *testing.T) {
	cat := NewCatalog(nil)
	for _, n := range core.All() {
		cat.Types[n.Descriptor().Type] = n.Descriptor()
	}
	cat.WorkflowName = func(id string) string { return map[string]string{"w1": "Alerts"}[id] }
	g, _, _ := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}})
	out, err := Export(domain.Workflow{Name: "Orders", Graph: g, ErrorWorkflowID: "w1"}, "", cat)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "settings:\n  error_workflow: Alerts\n") {
		t.Fatalf("export:\n%s", out)
	}
	m, probs := Parse(out)
	if len(Errors(probs)) > 0 || m.Settings == nil || m.Settings.ErrorWorkflow != "Alerts" {
		t.Fatalf("parse: %#v %v", m, probs)
	}
}
