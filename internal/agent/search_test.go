package agent

import (
	"reflect"
	"testing"

	"capivaraflow/internal/domain"
)

// A model's search words find a name that has only some of them, accents
// aside; the closest match comes first.
func TestRankByWords(t *testing.T) {
	names := []string{"Relatório diário", "Painel do dólar e euro", "Cotação do euro e dólar por hora"}
	id := func(s string) string { return s }
	got := rankByWords(names, "cotação moeda dólar euro", id)
	want := []string{"Cotação do euro e dólar por hora", "Painel do dólar e euro"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := rankByWords(names, "DOLAR", id); len(got) != 2 {
		t.Errorf("accents and case: %v", got)
	}
	if got := rankByWords(names, "", id); len(got) != 3 {
		t.Errorf("empty query: %v", got)
	}
	if got := rankByWords(names, "do", id); len(got) != 2 {
		t.Errorf("a short word is looked for whole: %v", got)
	}
	if got := rankByWords(names, "fatura", id); len(got) != 0 {
		t.Errorf("no match: %v", got)
	}
	if domain.Fold("Ação") != "acao" {
		t.Error(domain.Fold("Ação"))
	}
}
