package agent

import "testing"

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Daily sales report":               "Daily sales report",
		"\"Cotações de dólar e euro\".\n":  "Cotações de dólar e euro",
		"**Relatório diário**":             "Relatório diário",
		"Name: something\nand a paragraph": "Name: something",
		"":                                 "",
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
