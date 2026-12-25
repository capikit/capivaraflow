package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/userdata"
)

// The ways models write the columns of a table all give the same table.
func TestReadColumns(t *testing.T) {
	want := []userdata.Column{{Name: "cliente", Type: userdata.Text}, {Name: "valor_total", Type: userdata.Number}}
	for name, raw := range map[string]any{
		"objects":     []any{map[string]any{"name": "cliente", "type": "text"}, map[string]any{"name": "valor_total", "type": "number"}},
		"other names": []any{map[string]any{"name": "cliente", "type": "string"}, map[string]any{"name": "Valor total", "type": "Decimal"}},
		"names":       []any{"cliente", "valor_total:number"},
		"a map":       map[string]any{"valor_total": "integer", "cliente": "varchar"},
		"column":      []any{map[string]any{"column": "cliente"}, map[string]any{"column": "valor_total", "type": "currency"}},
	} {
		got, err := readColumns(raw)
		if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	for name, raw := range map[string]any{"none": []any{}, "nothing": nil, "text": "cliente", "numbers": []any{1.0}, "nested": map[string]any{"cliente": map[string]any{"type": "text"}}} {
		if _, err := readColumns(raw); err == nil || !strings.Contains(err.Error(), `"type": "text"`) {
			t.Errorf("%s: the error shows how it is written, got %v", name, err)
		}
	}
	// A type that is none is left for the table to refuse, with the list.
	if got, err := readColumns([]any{map[string]any{"name": "x", "type": "colour"}}); err != nil || got[0].Type != "colour" {
		t.Errorf("%+v %v", got, err)
	}
}
