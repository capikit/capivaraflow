package ctl

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"capivaraflow/internal/infra/resource"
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
		"container edit", "container port-forward", "domain list", "job run", "container", "infra build create", "volume cp", "diff",
		"login", "logout", "use", "status", "admin update", "admin update list",
		"workspace list", "workspace create", "workspace member add", "key", "workspace member edit", "workspace folder edit", "table edit", "volume file delete", "workspace project show", "workspace folder move", "workspace audit",
		"admin user disable", "admin invite delete", "admin backup create", "admin https set", "admin manifest",
		"apply", "export", "explain", "api",
	} {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 || c.CommandPath() == "capi" {
			t.Errorf("capi %s: not found (%v, %v)", path, rest, err)
		}
	}
	// Aliases keep the other verbs.
	for path, want := range map[string]string{"table get": "show", "app rm": "delete", "workflow rm": "delete", "workflow ls": "list", "table row ls": "list", "container ls": "list", "domain rm": "delete", "job ls": "list", "workspace provider ls": "list", "workspace provider rm": "delete", "tables": "table", "app links": "link", "infra ps": "running", "workflow execution waits": "wait", "table rows": "row"} {
		if c, _, err := root.Find(strings.Fields(path)); err != nil || c.Name() != want {
			t.Errorf("capi %s = %v, want %s", path, c.Name(), want)
		}
	}
	// The older top-level forms are gone.
	for _, path := range []string{"workflows", "data", "update", "auth", "ctl", "settings"} {
		if c, _, _ := root.Find(strings.Fields(path)); c != nil && c != root {
			t.Errorf("capi %s still answers", path)
		}
	}
	// One verb for one thing: these said the same as edit, create or delete.
	for _, path := range []string{"table alter", "table row insert", "table row update", "workflow rename", "workspace project rename",
		"workspace folder rename", "workspace member set-role", "workspace key", "volume remove", "volume read"} {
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

// "list" says what it lists in every group, each in its own words, and names
// the command that does the same.
func TestListSaysWhat(t *testing.T) {
	said := map[string]string{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Name() == "list" {
				if other, ok := said[sub.Short]; ok || len(sub.Short) < 12 || strings.HasPrefix(sub.Short, " (") {
					t.Errorf("%s list says %q, like %q", c.CommandPath(), sub.Short, other)
				}
				said[sub.Short] = c.CommandPath()
			}
			walk(sub)
		}
	}
	root := &cobra.Command{Use: "capi"}
	root.AddCommand(Commands(nil)...)
	walk(root)
	if len(said) < 30 {
		t.Errorf("only %d lists were looked at", len(said))
	}
}

// A backup lands in the folder given, written with its slash or without.
func TestBackupDownloadInAFolder(t *testing.T) {
	scratch(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("made up")) }))
	t.Cleanup(srv.Close)
	if _, err := Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: "w", Context: "prod"}); err != nil {
		t.Fatal(err)
	}
	const name = "capivaraflow-20261228-030000.tar.gz"
	for _, slash := range []string{"", "/"} {
		dir := t.TempDir()
		_, said, err := run(t, "admin", "backup", "download", name, "-o", dir+slash)
		if err != nil || !strings.Contains(said, "Wrote "+dir+"/"+name+" ") {
			t.Errorf("-o DIR%s: %v, said %q", slash, err, said)
		}
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != "made up" {
			t.Errorf("-o DIR%s: %v %q", slash, err, b)
		}
	}
}

// explain alone says what there is to explain, and every word it names is
// explained.
func TestExplainAlone(t *testing.T) {
	scratch(t)
	out, _, err := run(t, "explain")
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"workflow", "app", "table", "infrastructure", "container"} {
		if !strings.Contains(out, "capi explain "+topic+" ") {
			t.Errorf("explain alone does not name %s:\n%s", topic, out)
		}
		if text, _, err := run(t, "explain", topic); err != nil || len(text) < 200 {
			t.Errorf("capi explain %s: %v %q", topic, err, text)
		}
	}
	if !strings.Contains(out, "capi explain types") {
		t.Errorf("explain alone does not name the step types:\n%s", out)
	}
	if _, _, err := run(t, "explain", "app", "table"); err == nil {
		t.Error("two topics at once were accepted")
	}
}

// What a command says of a field is about its own kind, in the words the
// product uses today.
func TestTextsOfKinds(t *testing.T) {
	for _, c := range KindCommands() {
		k := resource.KindOf(c.Name())
		for _, verb := range c.Commands() {
			f := verb.Flags().Lookup("set")
			if f == nil || len(k.Fields) == 0 {
				continue
			}
			example, _, _ := strings.Cut(strings.TrimPrefix(f.Usage, "set any field by its path, `PATH=value`: "), " (")
			spec := map[string]any{}
			if err := resource.SetPath(spec, example); err != nil {
				t.Errorf("capi %s %s --set %s: %v", k.Name, verb.Name(), example, err)
			}
			for name := range spec {
				if !slices.ContainsFunc(k.Fields, func(f resource.Field) bool { return f.Name == name }) {
					t.Errorf("capi %s %s: the example of --set names %q, which a %s does not have", k.Name, verb.Name(), name, k.Name)
				}
			}
		}
	}
	root := &cobra.Command{Use: "capi"}
	root.AddCommand(Commands(nil)...)
	old := regexp.MustCompile(`(?i)\bapplications?\b|\binstance administrators?\b|docs/[a-z]+\.md field`)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		text := c.Short + "\n" + c.Long + "\n" + c.LocalFlags().FlagUsages()
		if w := old.FindString(text); w != "" {
			t.Errorf("capi %s says %q", c.CommandPath(), w)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}
