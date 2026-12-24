package resource

import (
	"strings"
	"testing"
)

// Two long values are shown from where they start to differ.
func TestFormatLongChange(t *testing.T) {
	code := strings.Repeat("const a = 1;\n", 20)
	s := FormatChanges([]Change{{Field: "code", Before: code + "return 1 < 2", After: code + "return 3 < 4"}})
	if !strings.Contains(s, "return 1 < 2") || !strings.Contains(s, "return 3 < 4") || len(s) > 200 {
		t.Errorf("got %s", s)
	}
	s = FormatChanges([]Change{{Field: "text", After: strings.Repeat("é", 100)}})
	if strings.Contains(s, "\uFFFD") || !strings.HasSuffix(s, "...\n") {
		t.Errorf("got %s", s)
	}
}
