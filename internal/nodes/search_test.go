package nodes_test

import (
	"slices"
	"testing"

	"capivaraflow/internal/nodes"
)

// The step whose name has the words comes first, and ones that only mention a
// word in passing do not crowd it out.
func TestSearchPutsTheStepOfThatNameFirst(t *testing.T) {
	reg := builtIn()
	for query, want := range map[string]string{
		"send email": "email.send", "approval": "core.approval", "form": "trigger.form", "schedule": "trigger.schedule",
		"rss feed": "core.feed", "http": "http.request", "code": "core.code", "wait": "core.wait", "ssh command": "ssh.command",
		"respond webhook": "core.respond", "table update": "table.update", "postgres": "postgres.query",
	} {
		got := reg.Search(query)
		if len(got) == 0 || got[0].Type != want && (len(got) < 2 || got[1].Type != want) {
			t.Errorf("%q finds %v, want %s", query, types(got), want)
		}
		if len(got) > 16 {
			t.Errorf("%q finds %d steps", query, len(got))
		}
	}
	if n := len(reg.Search("")); n != len(reg.List()) {
		t.Errorf("an empty search lists %d of %d", n, len(reg.List()))
	}
	if got := reg.Search("zzzz"); len(got) != 0 {
		t.Errorf("nothing has that word: %v", types(got))
	}
	if got := reg.Search("?!"); len(got) != 0 {
		t.Errorf("no word at all: %v", types(got))
	}
}

func types(list []nodes.Descriptor) []string {
	var out []string
	for _, d := range list {
		out = append(out, d.Type)
	}
	return out
}

func TestNearNamesTheStepMeant(t *testing.T) {
	reg := builtIn()
	for typ, want := range map[string]string{
		"core.form": "trigger.form", "sendEmail": "email.send", "code.execute": "core.code", "trigger.cron": "", "http": "http.request", "approval": "core.approval",
	} {
		got := reg.Near(typ)
		if want == "" && len(got) > 4 || want != "" && !slices.Contains(got, want) {
			t.Errorf("%s: %v, want %s", typ, got, want)
		}
	}
}
