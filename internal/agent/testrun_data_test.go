package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func TestTriggerDataHasTheShapeOfWhatComes(t *testing.T) {
	form := &domain.Node{Type: "trigger.form", Params: map[string]any{"fields": []any{
		map[string]any{"label": "Nome", "name": "nome", "required": true}, map[string]any{"label": "Serviço", "name": "servico", "type": "select"}}}}
	hook := &domain.Node{Type: "trigger.webhook", Params: map[string]any{"method": "GET"}}
	for _, c := range []struct {
		name       string
		start      *domain.Node
		data       string
		want, note string
	}{
		{"a body on its own", hook, `{"cep":"1"}`, `"body":{"cep":"1"}`, "taken as the body"},
		{"a query", hook, `{"query":{"cep":"1"}}`, `"method":"GET","query":{"cep":"1"}`, ""},
		{"a form", form, `{"nome":"Ana","servico":"Site"}`, `"submittedAt":"2`, ""},
		{"other names", form, `{"name":"Ana"}`, `"name":"Ana"`, "has no field name and never comes without nome (its fields: nome, servico)"},
		{"a schedule", &domain.Node{Type: "trigger.schedule"}, `{"timestamp":"x"}`, `{"timestamp":"x"}`, ""},
		{"nothing to start", nil, `{"a":1}`, `{"a":1}`, ""},
	} {
		var in map[string]any
		_ = json.Unmarshal([]byte(c.data), &in)
		got, note := triggerData(c.start, in)
		b, _ := json.Marshal(got)
		if !strings.Contains(string(b), c.want) || c.note == "" && note != "" || !strings.Contains(note, c.note) {
			t.Errorf("%s: %s, note %q", c.name, b, note)
		}
	}
}

// A run too big for its budget is told in less detail, field names last.
func TestABigRunIsToldInLessDetail(t *testing.T) {
	item := domain.Item{}
	for _, k := range strings.Split("abcdefghijklmnopqrstuvwxyz", "") {
		item[k] = strings.Repeat(k, 300)
	}
	small := domain.Execution{NodeRuns: []domain.NodeRun{{NodeName: "One", Status: domain.StatusSuccess, Output: map[string][]domain.Item{"main": {item}}}}}
	if b, _ := json.Marshal(describeRun(small, domain.Graph{})); !strings.Contains(string(b), strings.Repeat("a", 300)) {
		t.Errorf("one step is told in full: %.300s", b)
	}
	big := domain.Execution{}
	for i := 0; i < 60; i++ {
		big.NodeRuns = append(big.NodeRuns, domain.NodeRun{NodeName: "Step", Status: domain.StatusSuccess, Output: map[string][]domain.Item{"main": {item}}})
	}
	b, _ := json.Marshal(describeRun(big, domain.Graph{}))
	if len(b) > 2*runBudget || !strings.Contains(string(b), `"fields":["a","b"`) {
		t.Errorf("%d characters: %.300s", len(b), b)
	}
}

func TestShortenKeepsWhatIsThere(t *testing.T) {
	type own struct {
		Name string `json:"name"`
	}
	deep := map[string]any{"a": map[string]any{"b": map[string]any{"c": map[string]any{"d": map[string]any{"e": map[string]any{"f": 1}}}}}}
	b, _ := json.Marshal(shorten(map[string]any{"n": 1.5, "nothing": nil, "own": own{"x"}, "deep": deep, "text": "ação longa", "strange": make(chan int)}, detail{1, 4, 1}))
	for _, want := range []string{`"n":1.5`, `"nothing":null`, `"own":{"name":"x"}`, `"text":"ação… (10 characters)"`, `"d":"{e}"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
	if s := truncate("ação", 2); s != "a…[truncated]" {
		t.Errorf("cut inside a letter: %q", s)
	}
}
