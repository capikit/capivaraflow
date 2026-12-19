package domain

import (
	"strings"
	"testing"
)

func TestNoSecretValues(t *testing.T) {
	step := func(typ, yaml string) Graph {
		return Graph{Nodes: []Node{{ID: "a", Name: "DB", Type: typ, Params: map[string]any{"resource": yaml}}}}
	}
	for _, ok := range []Graph{
		step(SecretStepType, "name: db"),
		step(SecretStepType, ""),
		step(SecretStepType, "name: [unfinished"),
		step("infra.config", "name: c\ndata: {A: 1}"),
	} {
		if err := NoSecretValues(ok); err != nil {
			t.Fatalf("%v: %v", ok.Nodes[0].Params, err)
		}
	}
	if err := NoSecretValues(step(SecretStepType, "name: db\ndata:\n  password: x")); err == nil || !strings.Contains(err.Error(), `step "DB"`) {
		t.Fatalf("values: %v", err)
	}
}
