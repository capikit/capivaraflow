package ctl

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// apiRoute is one route of GET /reference.
type apiRoute struct {
	Group   string `json:"group"`
	Method  string `json:"method"`
	Path    string `json:"path"`
	Access  string `json:"access"`
	Summary string `json:"summary"`
}

type apiReference struct {
	Base      string     `json:"base"`
	Intro     string     `json:"intro"`
	Endpoints []apiRoute `json:"endpoints"`
	// Outside are the server's addresses that are not under Base: webhooks,
	// MCP and its sign-in.
	Outside []apiRoute `json:"outside,omitempty"`
}

// outsideGroup is the section those are listed in.
const outsideGroup = "Outside /api/v1"

// apiDetails is up to how many routes are shown with their whole description.
const apiDetails = 5

func apiCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "api [SECTION | WORD | PATH]",
		Short: "The REST API: its sections, the routes of one, what each does and who may call it",
		Long: `Shows the server's REST API. Alone it lists the sections; with the name of a
section (or its beginning) it lists that section's routes; with any other word,
the routes whose path or description has it. Up to ` + fmt.Sprint(apiDetails) + ` routes are described in
full, more than that get a line each.

-o markdown prints the whole reference in one document.`,
		Example: `  capi api                          # the sections
  capi api infra                    # the routes of one
  capi api backup                   # the routes about something
  capi api webhook                  # the addresses that start workflows, too
  capi api "POST /update"           # one route in full
  capi api -o markdown > api.md`,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			want := strings.Join(args, " ")
			if output == "markdown" {
				var out []byte
				q := url.Values{"format": {"markdown"}, "q": {want}}
				if err := c.Do(cmd.Context(), "GET", "/reference?"+q.Encode(), nil, &out); err != nil {
					return err
				}
				_, err = os.Stdout.Write(out)
				return err
			}
			var ref apiReference
			if err := c.Do(cmd.Context(), "GET", "/reference", nil, &ref); err != nil {
				return err
			}
			for i := range ref.Outside {
				ref.Outside[i].Group = outsideGroup
			}
			all := append(ref.Endpoints, ref.Outside...)
			found := all
			if want != "" {
				if found = findRoutes(all, want); len(found) == 0 {
					return fmt.Errorf("no route of the API is about %q; capi api lists the sections", want)
				}
			}
			if output != "table" {
				// Their paths are not under base: they stay a list of their own.
				outside := func(r apiRoute) bool { return r.Group == outsideGroup }
				ref.Outside = slices.DeleteFunc(slices.Clone(found), func(r apiRoute) bool { return !outside(r) })
				ref.Endpoints = slices.DeleteFunc(slices.Clone(found), outside)
				return render(output, ref, nil)
			}
			page := apiPage{w: os.Stdout, width: 80}
			if fd := int(os.Stdout.Fd()); term.IsTerminal(fd) {
				page.bold = os.Getenv("NO_COLOR") == ""
				if cols, _, err := term.GetSize(fd); err == nil && cols > 0 {
					page.width = min(cols, 100)
				}
			}
			if want == "" {
				page.sections(strings.TrimRight(c.Server, "/")+ref.Base, all)
			} else {
				page.routes(found)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json, yaml or markdown")
	return cmd
}

// findRoutes picks the routes someone means: one by its path (with or without
// the method), a section by its name or the beginning of it, or every route
// that has the word.
func findRoutes(all []apiRoute, want string) []apiRoute {
	want = strings.ToLower(strings.TrimSpace(want))
	pick := func(is func(apiRoute) bool) (out []apiRoute) {
		for _, r := range all {
			if is(r) {
				out = append(out, r)
			}
		}
		return out
	}
	for _, is := range []func(apiRoute) bool{
		func(r apiRoute) bool {
			path := strings.ToLower(r.Path)
			return want == path || want == strings.ToLower(r.Method)+" "+path
		},
		func(r apiRoute) bool { return strings.ToLower(r.Group) == want },
		func(r apiRoute) bool { return len(want) >= 3 && strings.HasPrefix(strings.ToLower(r.Group), want) },
		func(r apiRoute) bool {
			return strings.Contains(strings.ToLower(r.Method+" "+r.Path+" "+r.Summary), want)
		},
	} {
		if found := pick(is); len(found) > 0 {
			return found
		}
	}
	return nil
}

// apiPage writes the reference for a person at a terminal.
type apiPage struct {
	w     io.Writer
	width int
	bold  bool
}

func (p apiPage) strong(s string) string {
	if !p.bold {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}

func (p apiPage) sections(base string, all []apiRoute) {
	fmt.Fprintf(p.w, "%s\n\nAddress  %s\nSign in  Authorization: Bearer <API key>\n\n", p.strong("REST API"), base)
	var names []string
	count := map[string]int{}
	for _, r := range all {
		if count[r.Group]++; count[r.Group] == 1 {
			names = append(names, r.Group)
		}
	}
	fmt.Fprintf(p.w, "%s\n", p.strong(fmt.Sprintf("%-22s %6s", "SECTION", "ROUTES")))
	for _, n := range names {
		fmt.Fprintf(p.w, "%-22s %6d\n", n, count[n])
	}
	fmt.Fprint(p.w, `
Routes of a section    capi api infrastructure
Search                 capi api backup
Everything, in a file  capi api -o markdown > api.md
`)
}

func (p apiPage) routes(list []apiRoute) {
	full := len(list) <= apiDetails
	group := ""
	for _, r := range list {
		if r.Group != group {
			if group != "" {
				fmt.Fprintln(p.w)
			}
			group = r.Group
			fmt.Fprintf(p.w, "%s\n", p.strong(strings.ToUpper(group)))
		}
		if full {
			fmt.Fprintln(p.w)
		}
		fmt.Fprintf(p.w, "  %-6s %s\n", r.Method, p.strong(r.Path))
		if !full {
			fmt.Fprintf(p.w, "         %s\n", cutTo(gist(r.Summary), p.width-9))
			continue
		}
		for _, line := range wrap(r.Summary, p.width-9) {
			fmt.Fprintf(p.w, "         %s\n", line)
		}
		if r.Access != "" {
			fmt.Fprintf(p.w, "         Who: %s\n", whoMay(r.Access))
		}
	}
	if !full {
		fmt.Fprintf(p.w, "\n%d routes. One in full: capi api \"%s %s\"\n", len(list), list[0].Method, list[0].Path)
	}
}

// gist is the beginning of a route's description that says what it does,
// without the fields and conditions that follow.
func gist(s string) string {
	end := len(s)
	for _, sep := range []string{" {", " (", "; ", ". "} {
		if i := strings.Index(s, sep); i > 0 && i < end {
			end = i
		}
	}
	return s[:end]
}

func cutTo(s string, n int) string {
	if r := []rune(s); n > 1 && len(r) > n {
		return strings.TrimRight(string(r[:n-1]), " ,") + "…"
	}
	return s
}

// wrap breaks a text into lines of up to n characters, between words.
func wrap(s string, n int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && len([]rune(line))+1+len([]rune(word)) > n {
			lines, line = append(lines, line), ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}

// whoMay says a route's access in words.
func whoMay(access string) string {
	words := map[string]string{
		"public":            "anyone, without signing in",
		"signedIn":          "anyone signed in, or an API key",
		"person":            "a person signed in to the panel (no API key)",
		"view":              "every member of the workspace",
		"edit":              "editors, administrators and owners of the workspace",
		"manageConnections": "administrators and owners of the workspace",
		"manageMembers":     "administrators and owners of the workspace",
		"manageWorkspace":   "owners of the workspace",
		"administrator":     "administrators of the server",
	}
	if w := words[access]; w != "" {
		return w
	}
	return access
}
