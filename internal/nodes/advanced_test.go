package nodes_test

import (
	"testing"

	"capivaraflow/internal/nodes"
)

// A closed "Advanced" never hides something a step cannot run without.
func TestAdvancedSettings(t *testing.T) {
	for _, d := range builtinDescriptors() {
		if err := nodes.CheckAdvanced(d.Params); err != nil {
			t.Errorf("%s: %v", d.Type, err)
		}
	}
	for name, ps := range map[string][]nodes.ParamSpec{
		"required":  {{Name: "a", Required: true, Advanced: true}},
		"dependent": {{Name: "a", Advanced: true}, {Name: "b", ShowIf: map[string][]string{"a": {"x"}}}},
	} {
		if nodes.CheckAdvanced(ps) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
