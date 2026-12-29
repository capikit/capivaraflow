package agent

import "testing"

func TestBreaksInTables(t *testing.T) {
	for in, want := range map[string]string{
		`a\nb`:                          "a\nb",
		"| A |\n|---|\\n| x |":          "| A |\n|---|\n| x |",
		"Use `\\n` for a break.\nThen.": "Use `\\n` for a break.\nThen.",
		"plain":                         "plain",
	} {
		if got := realBreaks(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
