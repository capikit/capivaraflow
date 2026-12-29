package workload

import (
	"reflect"
	"strings"
	"testing"
)

func linesOf(texts string) []LogLine {
	var out []LogLine
	for _, t := range strings.Fields(texts) {
		out = append(out, LogLine{Text: t})
	}
	return out
}

// A log read again gives only what it had not: also when its first lines are
// gone, when the same line comes over and over, and when nothing is left of
// what was there.
func TestAfter(t *testing.T) {
	for _, c := range []struct{ before, now, want string }{
		{"", "a b", "a b"},
		{"a b", "a b", ""},
		{"a b", "a b c", "c"},
		{"a b c", "b c d e", "d e"},
		{"tick tick", "tick tick tick", "tick"},
		{"a b", "x y", "x y"},
		{"a b c", "c", ""},
		{"a b", "", ""},
	} {
		if got := after(linesOf(c.before), linesOf(c.now)); !reflect.DeepEqual(append([]LogLine{}, got...), append([]LogLine{}, linesOf(c.want)...)) {
			t.Errorf("after %q comes %q: got %v, want %q", c.before, c.now, got, c.want)
		}
	}
}
