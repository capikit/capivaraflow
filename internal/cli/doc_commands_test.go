package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Words that may follow "capi" in prose without being a command.
var notCommands = map[string]bool{
	"is": true, "and": true, "or": true, "itself": true, "binary": true, "file": true, "command": true,
	"commands": true, "on": true, "in": true, "the": true, "a": true, "to": true, "as": true, "of": true,
	"from": true, "with": true, "that": true, "it": true, "at": true, "e": true, "y": true, "de": true,
	"yourself": true, "again": true, "for": true, "was": true, "has": true, "works": true, "runs": true,
	"keeps": true, "can": true, "does": true, "there": true, "here": true, "only": true, "key": true,
	"opens": true, "needs": true, "reads": true, "offers": true, "ends": true, "looks": true, "gets": true, "uses": true, "installed": true,
}

var capiRe = regexp.MustCompile(`(?:^|[^\w./-])capi((?: [a-z][a-z0-9-]*)+)`)

// Every command the documentation, the help texts and the panel mention
// exists, under its current name: an older form (hidden, kept for scripts)
// or a command that does not exist fails here.
func TestMentionedCommandsExist(t *testing.T) {
	root := newRoot()
	root.InitDefaultCompletionCmd() // cobra adds it when it runs
	var files []string
	for _, f := range []string{"README.md", "AGENTS.md", "deploy/config.example.yaml"} {
		files = append(files, filepath.Join("..", "..", f))
	}
	for _, dir := range []string{"docs", "internal"} {
		filepath.WalkDir(filepath.Join("..", "..", dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".svelte-kit" || d.Name() == "build") {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			switch {
			case strings.HasSuffix(p, "_test.go"), strings.HasSuffix(p, "internal/cli/root.go"), strings.HasSuffix(p, "internal/ctl/tree.go"):
			case strings.HasSuffix(p, ".go"), strings.HasSuffix(p, ".md"), strings.HasSuffix(p, ".svelte"), strings.HasSuffix(p, ".ts"):
				files = append(files, p)
			}
			return nil
		})
	}
	seen := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// A design says so in its first lines, and names what is to come. The
		// day it is built that line goes, and its commands are checked.
		if strings.HasSuffix(f, ".md") && strings.Contains(string(b[:min(len(b), 200)]), "\nNot built yet.") {
			continue
		}
		for i, line := range strings.Split(string(b), "\n") {
			for _, m := range capiRe.FindAllStringSubmatch(line, -1) {
				words := strings.Fields(m[1])
				if notCommands[words[0]] || regexp.MustCompile(`^v[0-9]`).MatchString(words[0]) {
					continue
				}
				seen++
				if problem := checkPath(root, words); problem != "" {
					t.Errorf("%s:%d: capi %s: %s", f, i+1, strings.Join(words, " "), problem)
				}
			}
		}
	}
	if seen < 200 {
		t.Fatalf("only %d mentions found: is the search broken?", seen)
	}
}

// checkPath follows words down the command tree.
func checkPath(root *cobra.Command, words []string) string {
	c := root
	for i, w := range words {
		next := child(c, w)
		if next == nil {
			if i == 0 {
				return "no such command"
			}
			return ""
		}
		if next.Hidden {
			return "a hidden command"
		}
		c = next
	}
	return ""
}

func child(c *cobra.Command, w string) *cobra.Command {
	for _, s := range c.Commands() {
		if s.Name() == w || s.HasAlias(w) {
			return s
		}
	}
	return nil
}

// Every example in a command's help can be typed as it is: the command is
// there and takes the flags shown.
func TestHelpExamplesExist(t *testing.T) {
	root := newRoot()
	root.InitDefaultCompletionCmd() // cobra adds it when it runs
	seen := 0
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, line := range strings.Split(c.Example, "\n") {
			i := strings.Index(line, "capi ")
			if i < 0 {
				continue
			}
			line, _, _ = strings.Cut(line[i:], "  #")
			line, _, _ = strings.Cut(line, " | ")
			words := strings.Fields(regexp.MustCompile(`"[^"]*"|'[^']*'`).ReplaceAllString(line, "x"))[1:]
			found, _, err := root.Find(words)
			if err != nil || found == root {
				t.Errorf("help of %q: %s: no such command", c.CommandPath(), line)
				continue
			}
			seen++
			found.InitDefaultHelpFlag()
			for _, w := range words {
				if w == "--" || w == "&&" {
					break
				}
				name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
				if strings.HasPrefix(w, "--") && found.Flags().Lookup(name) == nil && found.InheritedFlags().Lookup(name) == nil {
					t.Errorf("help of %q: %s: no flag --%s", c.CommandPath(), line, name)
				}
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	if seen < 100 {
		t.Fatalf("only %d examples found", seen)
	}
}
