package agent

import (
	"strings"
	"testing"
)

// The links the assistant hands out are whole: a path alone made a model
// invent the domain in front of it.
func TestLinksCarryTheServerAddress(t *testing.T) {
	a := &Agent{}
	if got := a.link("/apps/abc"); got != "/apps/abc" {
		t.Fatalf("link without an address = %q", got)
	}
	a.SetPublicURL(func() string { return "https://flows.example.com/" })
	if got := a.link("/apps/abc"); got != "https://flows.example.com/apps/abc" {
		t.Fatalf("link = %q", got)
	}
	if !strings.Contains(systemPrompt, "Never make up a domain") {
		t.Fatal("the prompt no longer forbids made-up domains")
	}
}
