package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Where only listed programs may run containers, the engine that cannot start
// says how to put this one on the list.
func TestOnlyListed(t *testing.T) {
	old := restricted
	t.Cleanup(func() { restricted = old })
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for content, want := range map[string]string{"1\n": "sudo " + self + " local allow-containers", "0\n": "", "": ""} {
		restricted = filepath.Join(dir, "restricted")
		if content == "" {
			restricted = filepath.Join(dir, "none")
		} else if err := os.WriteFile(restricted, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := onlyListed(); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q", content, got)
		}
	}
}
