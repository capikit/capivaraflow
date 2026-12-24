package ctl

import "testing"

// The help texts name a kind in the singular and in the plural; "addresses"
// already reads as several, so it is an "addresses list".
func TestKindNamesInHelp(t *testing.T) {
	for kind, want := range map[string][2]string{
		"domain":    {"a domain", "domains"},
		"image":     {"an image", "images"},
		"addresses": {"an addresses list", "addresses lists"},
	} {
		if got := article(kind); got != want[0] {
			t.Errorf("article(%q) = %q, want %q", kind, got, want[0])
		}
		if got := kindPlural(kind); got != want[1] {
			t.Errorf("kindPlural(%q) = %q, want %q", kind, got, want[1])
		}
	}
}
