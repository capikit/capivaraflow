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
