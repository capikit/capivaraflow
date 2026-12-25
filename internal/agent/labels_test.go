package agent

import (
	"os"
	"strings"
	"testing"
)

// Whoever watches the assistant work reads what each call does: every tool
// has its words in the interface.
func TestToolsHaveLabels(t *testing.T) {
	raw, err := os.ReadFile("../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name := range (&run{}).allHandlers() {
		if !strings.Contains(string(raw), "'tool."+name+"': [") && !strings.Contains(string(raw), `"tool.`+name+`": [`) {
			t.Errorf("dict.ts has no tool.%s", name)
		}
	}
}
