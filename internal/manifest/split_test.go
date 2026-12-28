package manifest

import (
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	file := "---\na: 1\n---  \n# only a comment\n---\nb: 2\n--- # the last one\r\nc: 3\r\n---\r\n"
	docs := Split([]byte(file))
	if len(docs) != 3 {
		t.Fatalf("%d documents: %+v", len(docs), docs)
	}
	lines := strings.Split(file, "\n")
	for i, want := range []string{"a: 1", "b: 2", "c: 3"} {
		// A document in its place has its text on the lines of the file.
		placed := strings.Split(string(docs[i].Placed()), "\n")
		found := false
		for n, l := range placed {
			if strings.HasPrefix(l, want) {
				found = strings.HasPrefix(lines[n], want)
			}
		}
		if !found {
			t.Errorf("document %d (%q) is not on its line: %q", i+1, want, placed)
		}
	}
	if docs := Split(nil); len(docs) != 0 {
		t.Errorf("an empty file has %d documents", len(docs))
	}
}

func TestRank(t *testing.T) {
	last := -1
	for _, k := range []string{"table", "infra", "workflow", "app", "something else"} {
		if r := Rank(k); r <= last {
			t.Errorf("%s comes in place %d, not after %d", k, r, last)
		} else {
			last = r
		}
	}
}
