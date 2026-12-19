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

	for _, path := range []string{
		"workflow list", "workflow show", "workflow run", "workflow export", "workflow delete", "workflow publish",
		"workflow execution list", "workflow execution show", "workflow execution logs", "workflow execution waits approve", "workflow execution stop",
		"workflow assistant ask", "workflow assistant interactions answer",
		"data table show", "data table rows insert", "data table delete", "app show", "app links create", "app media upload",
		"settings connection show", "settings connection create", "settings connection connect", "settings provider models", "settings module",
		"infra deployment edit", "infra deployment port-forward", "infra route list", "infra job run", "infra containers", "infra build create", "infra volume cp", "diff",
		"login", "logout", "use", "status", "admin update", "admin update list",
		"workspace list", "workspace create", "workspace member add", "workspace key", "workspace project show", "workspace folder move", "workspace audit",
		"admin user disable", "admin invite delete", "admin backup create", "admin https set", "admin manifest",
		"apply", "export", "explain", "api",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 || c.CommandPath() == "capi" {
			t.Errorf("capi %s: not found (%v, %v)", path, rest, err)
		}
	}
	// Aliases keep the other verbs.
	for path, want := range map[string]string{"data table get": "show", "app rm": "delete", "workflow rm": "delete", "workflow ls": "list", "data tables": "table"} {
		if c, _, err := root.Find(strings.Fields(path)); err != nil || c.Name() != want {
			t.Errorf("capi %s = %v, want %s", path, c.Name(), want)
		}
	}
	// The older top-level forms are gone.
	for _, path := range []string{"workflows", "pod", "update", "auth", "ctl"} {
		if c, _, _ := root.Find(strings.Fields(path)); c != nil && c != root {
			t.Errorf("capi %s still answers", path)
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
