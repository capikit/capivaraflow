package cli

import (
	"strings"
	"testing"
)

// The commands follow the panel's sections, and the older forms still
// answer, hidden, each naming what replaced it.
func TestCommandSections(t *testing.T) {
	root := newRoot()
	for _, path := range []string{
		"workflow list", "workflow execution logs", "workflow assistant ask", "data table rows",
		"app media upload", "infra deployment create", "infra route list", "infra status", "room say",
		"settings connection list", "settings provider models", "settings module",
		"workspace member", "admin user", "admin update", "local install", "local run", "local start",
		"local user create", "local config init", "local recover", "local keygen", "local update",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) != 0 || c.Hidden || c.CommandPath() != "capi "+path {
			t.Errorf("capi %s: found %q rest %v hidden %v err %v", path, c.CommandPath(), rest, c != nil && c.Hidden, err)
		}
	}
	// The older top-level forms are gone.
	for _, path := range []string{"server", "install", "workflows", "pod", "update", "ctl", "serve", "user"} {
		if c, _, _ := root.Find(strings.Fields(path)); c != nil && c != root {
			t.Errorf("capi %s still answers", path)
		}
	}
	// The service commands under capi local never read the server's config.
	c, _, _ := root.Find([]string{"local", "install"})
	if c.Annotations[noConfig] == "" {
		t.Error("capi local install reads the config")
	}
}
