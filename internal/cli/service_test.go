package cli

import (
	"os"
	"strings"
	"testing"
)

// Restarting a service that is not installed says how to install it, with or
// without --now.
func TestServiceRestartNotInstalled(t *testing.T) {
	if _, err := os.Stat("/etc/systemd/system/capivaraflow.service"); err == nil {
		t.Skip("capivaraflow is installed on this machine")
	}
	for _, args := range [][]string{{"restart"}, {"restart", "--now"}} {
		cmd := serviceCmd()
		cmd.SetArgs(args)
		cmd.SetOut(new(strings.Builder))
		cmd.SetErr(new(strings.Builder))
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

// Putting capi on the system's list of programs that may run containers needs
// root, and the message has the whole command, with the path sudo needs.
func TestAllowContainersNeedsRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root would change this machine")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"allow-containers"}, {"allow-containers", "--remove"}} {
		cmd := serviceCmd()
		cmd.SetArgs(args)
		cmd.SetOut(new(strings.Builder))
		cmd.SetErr(new(strings.Builder))
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "sudo "+self+" local allow-containers") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}
