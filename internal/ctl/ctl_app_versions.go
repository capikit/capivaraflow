package ctl

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"capivaraflow/internal/domain"
)

// appVersionsCmd lists what an app was after each change.
func appVersionsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "versions APP",
		Short: "List the versions kept of an app: who changed it, when and what",
		Long: fmt.Sprintf(`An app keeps its last %d versions. What one person (or the assistant for them)
changes in one go is one version, however many times it was saved. A file of an
earlier one: capi api GET /workspaces/WS/apps/APP/versions/N.`, domain.AppVersionsKept),
		Example: `  capi app versions prices
  capi app restore prices 3`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			path, err := c.appPath(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			var list []domain.AppVersion
			if err := c.Do(cmd.Context(), "GET", path+"/versions", nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("VERSION", "CHANGED", "BY", "FROM", "WHAT", "CURRENT")
				for _, v := range list {
					current := ""
					if v.Current {
						current = "*"
					}
					t.row(fmt.Sprint(v.Number), ago(v.UpdatedAt), dash(v.ActorName), dash(changedFrom[v.Source]), whatChanged(v), current)
				}
			})
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

// changedFrom says where a change came from, by its source.
var changedFrom = map[string]string{
	domain.RevisionForm: "editor", domain.RevisionAssistant: "assistant", domain.RevisionCLI: "capi",
	domain.RevisionAPI: "API", domain.RevisionMCP: "external agent",
}

// whatChanged sums up what a version changed, in a line.
func whatChanged(v domain.AppVersion) string {
	var parts []string
	pages := func(what string, titles []string) {
		if n := len(titles); n > 3 {
			titles = append(titles[:2:2], fmt.Sprintf("%d more", n-2))
		}
		if len(titles) > 0 {
			parts = append(parts, what+" "+strings.Join(titles, ", "))
		}
	}
	if v.RestoredFrom > 0 {
		parts = append(parts, fmt.Sprintf("back to version %d", v.RestoredFrom))
	}
	pages("new:", v.Changes.Added)
	pages("changed:", v.Changes.Changed)
	pages("removed:", v.Changes.Removed)
	for _, c := range []struct {
		is   bool
		what string
	}{{v.Changes.Order, "order of the pages"}, {v.Changes.Look, "theme"}, {v.Changes.Details, "name or description"}} {
		if c.is && v.Number > 1 {
			parts = append(parts, c.what)
		}
	}
	return dash(strings.Join(parts, "; "))
}

// appRestoreCmd makes an app what it was in a version.
func appRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restore APP VERSION",
		Short: "Make an app what it was in a version",
		Long: `The pages, the look and the name of that version come back, as a new version: what
the app was until now stays in the list. Its address, its short name and who can
open it do not change.`,
		Example: `  capi app versions prices
  capi app restore prices 3`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 {
				return fmt.Errorf("%q is not the number of a version (see: capi app versions %s)", args[1], args[0])
			}
			c, err := connect()
			if err != nil {
				return err
			}
			path, err := c.appPath(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			var a domain.App
			if err := c.Do(cmd.Context(), "POST", fmt.Sprintf("%s/versions/%d/restore", path, n), map[string]any{}, &a); err != nil {
				return err
			}
			fmt.Printf("App %q is again what it was in version %d.\n", a.Name, n)
			return nil
		},
	}
}
