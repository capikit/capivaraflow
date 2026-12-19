package resource

import "testing"

// A value JSON cannot write is given back as it is.
func TestAsJSONKeepsWhatJSONCannotWrite(t *testing.T) {
	ch := make(chan int)
	if got := asJSON(ch); got != any(ch) {
		t.Fatalf("asJSON of a channel: %#v", got)
	}
	if got := asJSON(map[string]any{"n": 1}); got.(map[string]any)["n"] != int64(1) {
		t.Fatalf("asJSON of a map: %#v", got)
	}
}
