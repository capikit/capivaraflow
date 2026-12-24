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
		"workflow execution list", "workflow execution show", "workflow execution logs", "workflow execution wait approve", "workflow execution stop",
		"workflow assistant ask", "workflow assistant interactions answer",
		"table show", "table row create", "table delete", "app show", "app link create", "app media upload",
		"workspace connection show", "workspace connection create", "workspace connection connect", "workspace provider models", "admin module",
		"infra deployment edit", "infra deployment port-forward", "infra route list", "infra job run", "infra container", "infra build create", "infra volume cp", "diff",
		"login", "logout", "use", "status", "admin update", "admin update list",
		"workspace list", "workspace create", "workspace member add", "key", "workspace member edit", "workspace folder edit", "table edit", "infra volume file delete", "workspace project show", "workspace folder move", "workspace audit",
		"admin user disable", "admin invite delete", "admin backup create", "admin https set", "admin manifest",
		"apply", "export", "explain", "api",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 || c.CommandPath() == "capi" {
			t.Errorf("capi %s: not found (%v, %v)", path, rest, err)
		}
	}
	// Aliases keep the other verbs.
	for path, want := range map[string]string{"table get": "show", "app rm": "delete", "workflow rm": "delete", "workflow ls": "list", "table row ls": "list", "infra deployment ls": "list", "infra route rm": "delete", "infra container ls": "list", "workspace provider ls": "list", "workspace provider rm": "delete", "tables": "table", "app links": "link", "infra containers": "container", "workflow execution waits": "wait", "table rows": "row"} {
		if c, _, err := root.Find(strings.Fields(path)); err != nil || c.Name() != want {
			t.Errorf("capi %s = %v, want %s", path, c.Name(), want)
		}
	}
	// The older top-level forms are gone.
	for _, path := range []string{"workflows", "data", "pod", "update", "auth", "ctl", "settings"} {
		if c, _, _ := root.Find(strings.Fields(path)); c != nil && c != root {
			t.Errorf("capi %s still answers", path)
		}
	}
	// One verb for one thing: these said the same as edit, create or delete.
	for _, path := range []string{"table alter", "table row insert", "table row update", "workflow rename", "workspace project rename",
		"workspace folder rename", "workspace member set-role", "workspace key", "infra volume remove", "infra volume read"} {
		if _, rest, err := root.Find(strings.Fields(path)); err == nil && len(rest) == 0 {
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
			for verb, short := range map[string]string{"list": "ls", "delete": "rm", "show": "get"} {
				if s.Name() == verb && !s.HasAlias(short) {
					t.Errorf("%s does not answer to %s", s.CommandPath(), short)
				}
			}
			walk(s)
		}
	}
	walk(root)
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetArgs([]string{"table", "row", "insert", "quotes", "--set", "a=1"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), `unknown command "insert"`) || !strings.Contains(err.Error(), "create") {
		t.Errorf("an unknown command with flags: %v", err)
	}
}
