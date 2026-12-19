package ctl

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCommandTree(t *testing.T) {
	root := &cobra.Command{Use: "capi"}
	root.AddGroup(HelpGroups()...)
	root.AddCommand(Commands(map[string]string{"x": "1"})...)
	root.AddCommand(Legacy(nil))

	for _, path := range []string{
		"workflows list", "workflows show", "workflows run", "workflows export", "workflows delete", "workflows publish",
		"executions list", "executions show", "executions logs", "executions waits approve", "executions stop",
		"assistant ask", "assistant interactions answer",
		"tables show", "tables rows insert", "tables delete", "apps show", "apps links create", "media upload",
		"connections show", "connections create", "connections connect", "providers models", "modules",
		"deployment edit", "deployment port-forward", "route list", "job run", "infra containers", "build create", "volume cp", "diff",
		"login", "logout", "use", "status", "update", "update list",
		"auth login", "auth logout", "auth whoami",
		"workspace list", "workspace create", "workspace members add", "workspace keys", "workspace projects show", "workspace folders move", "workspace audit",
		"admin users disable", "admin invites delete", "admin backups create", "admin update", "admin https set", "admin manifests",
		"apply", "export", "explain", "api",
		// the older forms still answer
		"ctl list", "ctl run", "ctl login", "ctl workflows publish", "ctl backups",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 || c.CommandPath() == "capi" {
			t.Errorf("capi %s: not found (%v, %v)", path, rest, err)
		}
	}
	// Aliases keep the older verbs.
	for path, want := range map[string]string{"tables get": "show", "apps rm": "delete", "workflows rm": "delete", "auth status": "whoami", "workflows ls": "list"} {
		if c, _, err := root.Find(strings.Fields(path)); err != nil || c.Name() != want {
			t.Errorf("capi %s = %v, want %s", path, c.Name(), want)
		}
	}
	// The older forms stay, hidden: capi auth ... and capi admin update.
	for _, path := range []string{"auth", "admin update"} {
		if c, _, _ := root.Find(strings.Fields(path)); c == nil || !c.Hidden {
			t.Errorf("capi %s should answer, hidden", path)
		}
	}
	// Every visible top-level command sits under a heading, and the client
	// commands never read the server's config.
	for _, c := range root.Commands() {
		if c.Hidden || c.Name() == "ctl" {
			continue
		}
		if c.GroupID == "" {
			t.Errorf("%s has no heading", c.Name())
		}
		if c.Annotations["x"] == "" {
			t.Errorf("%s lacks the client annotation", c.Name())
		}
	}
	// No group has two subcommands with one name.
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		seen := map[string]bool{}
		for _, s := range c.Commands() {
			for _, n := range append([]string{s.Name()}, s.Aliases...) {
				if seen[n] {
					t.Errorf("%s: two subcommands answer to %q", c.CommandPath(), n)
				}
				seen[n] = true
			}
			walk(s)
		}
	}
	walk(root)
}
