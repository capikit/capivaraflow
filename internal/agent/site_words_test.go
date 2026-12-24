package agent

import "testing"

// A page is known by its subject, whatever word goes before it.
func TestAboutDoc(t *testing.T) {
	for path, want := range map[string]bool{"agent": true, "docs-agent": true, "docs/agent": true, "agent-modes": true, "guide-cli": false, "docs": false, "": false} {
		if got := aboutDoc(path, "agent"); got != want {
			t.Errorf("/%s about agent: %v", path, got)
		}
	}
	if !aboutDoc("docs-infra", "infrastructure") || aboutDoc("node-modules", "nodes") {
		t.Error("the beginning of a subject")
	}
}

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
