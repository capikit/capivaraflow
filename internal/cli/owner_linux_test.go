package cli

import (
	"os"
	"os/user"
	"testing"
)

func TestOwnerName(t *testing.T) {
	me, err := user.Current()
	if err != nil || os.Geteuid() == 0 {
		t.Skip("needs a user that is not root")
	}
	if got := ownerName(t.TempDir()); got != me.Username {
		t.Errorf("my folder belongs to %q", got)
	}
	if got := ownerName("/"); got != "" {
		t.Errorf("root's folder: %q", got)
	}
	if got := ownerName("/no/such/folder"); got != "" {
		t.Errorf("a missing folder: %q", got)
	}
	if got := otherOwner("/"); got != "" {
		t.Errorf("a user that is not root is never stopped: %q", got)
	}
}
