package manifest

import (
	"testing"

	"capivaraflow/internal/infra/resource"
)

func TestChanges(t *testing.T) {
	before := `workflow: Report
description: old
steps:
  - { name: Start, type: trigger.manual }
  - { name: Fetch, type: http.request, with: { url: "https://a.example.com" } }
  - { name: Save, type: table.insert }
pages: [{ title: Home }, { title: Help }]
blocks: [{ type: text, x: 0 }, { type: text, x: 1 }]
tags: [a]
`
	after := `workflow: Report
steps:
  - { name: Start, type: trigger.manual }
  - { name: Wait, type: flow.wait }
  - { name: Fetch, type: http.request, with: { url: "https://b.example.com" } }
pages: [{ title: Help }, { title: Home }]
blocks: [{ type: text, x: 0 }, { type: text, x: 2 }]
tags: [a, b]
`
	got, err := Changes([]byte(before), []byte(after))
	if err != nil {
		t.Fatal(err)
	}
	want := `~ blocks.2.x: 1 -> 2
- description: "old"
~ pages.(order): ["Home","Help"] -> ["Help","Home"]
~ steps.Fetch.with.url: "https://a.example.com" -> "https://b.example.com"
- steps.Save: {"name":"Save","type":"table.insert"}
+ steps.Wait: {"name":"Wait","type":"flow.wait"}
~ tags: ["a"] -> ["a","b"]
`
	if s := resource.FormatChanges(got); s != want {
		t.Errorf("got\n%s\nwant\n%s", s, want)
	}
	if got, _ := Changes([]byte(before), []byte(before)); len(got) != 0 {
		t.Errorf("the same file differs: %v", got)
	}
	for _, two := range [][2]string{{"a: [", "a: 1"}, {"a: 1", "a: ["}} {
		if _, err := Changes([]byte(two[0]), []byte(two[1])); err == nil {
			t.Errorf("%q: no error", two)
		}
	}
	// Shapes that differ, or names used twice, are compared whole.
	got, _ = Changes([]byte("a: {b: 1}\nc: [{name: x}, {name: x}]\nd: [1]\ne: [1]"), []byte("a: 2\nc: [{name: x}, 3]\nd: 1\ne: []"))
	if len(got) != 4 {
		t.Errorf("odd shapes: %+v", got)
	}
}
