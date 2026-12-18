package agent

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Daily sales report":               "Daily sales report",
		"\"Cotações de dólar e euro\".\n":  "Cotações de dólar e euro",
		"**Relatório diário**":             "Relatório diário",
		"Name: something\nand a paragraph": "Name: something",
		"":                                 "",
		"-":                                "-",
		" — ":                              "-",
		"This is not a name but a long sentence explaining what the automation is going to do": "",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
	if !Unnamed(" Fluxo sem nome ") || !Unnamed("Untitled workflow") || Unnamed("Daily report") {
		t.Error("Unnamed")
	}
}

func TestNamingInput(t *testing.T) {
	in := namingInput([]string{"oi", "quero cotação do dólar a cada 15 min"}, []string{"Buscar dólar (http.request)"})
	if !strings.Contains(in, "oi\n---\nquero cotação") || !strings.Contains(in, "- Buscar dólar (http.request)") {
		t.Fatal(in)
	}
	long := namingInput([]string{strings.Repeat("é", 4000)}, nil)
	if len(long) > 3200 || !utf8.ValidString(long) {
		t.Fatal("not cut or not valid UTF-8")
	}
}
