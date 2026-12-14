package agent

import (
	"strings"
	"testing"
)

func TestLineDiff(t *testing.T) {
	got := strings.Join(lineDiff("a: 1\nreplicas: 2\nc: 3\n", "a: 1\nreplicas: 1\nc: 3\nd: 4\n"), "|")
	want := "  a: 1|- replicas: 2|+ replicas: 1|  c: 3|+ d: 4"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := lineDiff("", "x: 1\n"); len(got) != 1 || got[0] != "+ x: 1" {
		t.Fatalf("new file: %q", got)
	}
}
