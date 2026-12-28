package ctl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"capivaraflow/internal/domain"
)

// "capi workspace" itself: the workspaces an account is in, and what is done
// to a whole one. What is inside a workspace has commands of its own
// (ctl_workspace.go).

func workspacesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "workspaces",
		Aliases: []string{"workspace", "ws"},
		Short:   "List your workspaces (* is the one in use); create, rename, leave and delete them",
		Example: `  capi workspace
  capi workspace create Marketing
  capi workspace use Marketing   # switch to it (also: capi use Marketing)
  capi workspace show            # what the one in use holds
  capi workspace edit Marketing --name "Marketing and sales"
  capi workspace leave Marketing
  capi workspace delete Marketing`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			wss, err := c.workspaces(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, wss, func(t *table) {
				t.head("", "NAME", "ROLE", "ID")
				for _, w := range wss {
					cur := ""
					if w.ID == c.Workspace {
						cur = "*"
					}
					t.row(cur, w.Name, w.Role, w.ID)
				}
			})
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(quotaCmd(), useWorkspaceCmd(), workspaceShowCmd(), workspaceCreateCmd(), workspaceEditCmd(), workspaceLeaveCmd(), workspaceDeleteCmd())
	return cmd
}

// at turns the client to one of the login's workspaces, by name or id (""
// keeps the one in use), so what it announces names that one. inUse tells
// whether it was in use already.
func (c *Client) at(ctx context.Context, name string) (w workspace, inUse bool, err error) {
	list, err := c.workspaces(ctx)
	if err != nil {
		return w, false, err
	}
	if name == "" && c.Workspace == "" {
		if err := c.onlyWorkspace(ctx); err != nil {
			return w, false, err
		}
	}
	name = cmp.Or(name, c.Workspace)
	w, ok := pick(list, name)
	if !ok {
		return w, false, fmt.Errorf("no workspace named %q in %s (yours: %s)", name, c.Context, wsNames(list))
	}
	inUse = w.ID == c.Workspace
	c.Workspace, c.WorkspaceName = w.ID, w.Name
	return w, inUse, nil
}

// wholeWorkspace is a workspace with what it holds.
type wholeWorkspace struct {
	domain.WorkspaceWithRole
	Contents domain.WorkspaceContents `json:"contents"`
}

func (c *Client) wholeWorkspace(ctx context.Context) (wholeWorkspace, error) {
	var w wholeWorkspace
	err := c.Do(ctx, "GET", c.ws(""), nil, &w)
	return w, err
}

// holds says in a line what is in a workspace.
func holds(c domain.WorkspaceContents) string {
	var parts []string
	add := func(n int, what, more string) {
		if n > 0 {
			parts = append(parts, countOf(int64(n), what)+more)
		}
	}
	on := ""
	if c.Active > 0 {
		on = fmt.Sprintf(" (%d on)", c.Active)
	}
	add(c.Workflows, "workflow", on)
	add(c.Tables, "table", " ("+countOf(c.Rows, "row")+")")
	add(c.Apps, "app", "")
	add(c.Connections, "connection", "")
	add(c.Providers, "AI provider", "")
	add(c.Rooms, "room", "")
	add(c.Pictures, "picture", "")
	for _, k := range slices.Sorted(maps.Keys(c.Infra)) {
		add(c.Infra[k], k, "")
	}
	if len(parts) == 0 {
		return "nothing yet"
	}
	return strings.Join(parts, ", ")
}

// countOf writes "1 table" and "2 tables".
func countOf(n int64, what string) string {
	if n != 1 {
		what = strings.TrimSuffix(what, "s") + "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func workspaceShowCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "show [NAME]",
		Short:   "Show what a workspace holds and your role in it (default: the one in use)",
		Example: `  capi workspace show Marketing`,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			if _, _, err := c.at(cmd.Context(), strings.Join(args, "")); err != nil {
				return err
			}
			whole, err := c.wholeWorkspace(cmd.Context())
			if err != nil {
				return err
			}
			if output == "json" || output == "yaml" {
				return render(output, whole, nil)
			}
			fmt.Printf("Workspace: %s (%s)\n", whole.Name, whole.ID)
			fmt.Printf("You are:   %s\n", whole.Role)
			fmt.Printf("Members:   %d\n", whole.Contents.Members)
			fmt.Printf("Holds:     %s\n", holds(whole.Contents))
			return nil
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

func workspaceCreateCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "create NAME",
		Short:   "Create a workspace (you own it)",
		Example: `  capi workspace create Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			var w workspace
			if err := c.Do(cmd.Context(), "POST", "/workspaces", map[string]any{"name": args[0]}, &w); err != nil {
				return err
			}
			fmt.Printf("Created workspace %q (%s). Switch to it with: capi use %s\n", w.Name, w.ID, quoted(w.Name))
			return nil
		},
	}
}

func workspaceEditCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "edit NAME",
		Short: "Rename a workspace you own",
		Long: `Gives a workspace another name; everything in it stays as it is. Logins of other
computers go on working. Files of the server's manifests folder find a
workspace by its name: rename its folder there too.`,
		Example: `  capi workspace edit Marketing --name "Marketing and sales"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return errors.New("nothing to change: use --name")
			}
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, _, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			was := w.Name
			if err := c.Do(cmd.Context(), "PATCH", c.ws(""), map[string]any{"name": name}, &w); err != nil {
				return err
			}
			fmt.Printf("The workspace %s is now called %s.\n", was, w.Name)
			return rememberWorkspace(w.ID, w)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the new name")
	return cmd
}

func workspaceLeaveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "leave NAME",
		Short: "Leave a workspace somebody else owns",
		Long: `Takes you out of a workspace; what you made in it stays. To come back, its
owner or an admin has to add you again. The owner passes the workspace on first
(capi workspace member edit EMAIL --role owner), or deletes it.`,
		Example: `  capi workspace leave Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, inUse, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := confirm(yes, fmt.Sprintf("You will no longer see the workspace %s. Leave it?", w.Name)); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/leave"), nil, nil); err != nil {
				return err
			}
			fmt.Printf("You left the workspace %s.\n", w.Name)
			return c.gone(cmd.Context(), w, inUse)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}

func workspaceDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete NAME",
		Short: "Delete a workspace you own with everything in it",
		Long: `Deletes a workspace for good: its workflows and their history, tables, apps,
connections, AI providers, rooms and pictures. It says what is in it and asks for
its name. Its infrastructure is deleted first, by hand, and nothing may be
running: the command says what is left to do. Backups made before still have it.`,
		Example: `  capi workspace delete Marketing`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connectServer()
			if err != nil {
				return err
			}
			w, inUse, err := c.at(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			whole, err := c.wholeWorkspace(cmd.Context())
			if err != nil {
				return err
			}
			if whole.Contents.InUse() != "" {
				return &domain.WorkspaceInUse{Contents: whole.Contents}
			}
			fmt.Fprintf(stderr, "The workspace %s holds: %s. Members: %d.\n", w.Name, holds(whole.Contents), whole.Contents.Members)
			if err := confirmDelete(yes, "the workspace", w.Name); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("?name="+url.QueryEscape(w.Name)), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Deleted the workspace %s.\n", w.Name)
			return c.gone(cmd.Context(), w, inUse)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}

// gone forgets a workspace this login no longer has, in the saved logins too,
// and says how to go on when it was the one in use.
func (c *Client) gone(ctx context.Context, w workspace, inUse bool) error {
	if err := rememberWorkspace(w.ID, workspace{}); err != nil || !inUse {
		return err
	}
	list, err := c.workspaces(ctx)
	if err != nil || len(list) == 0 {
		fmt.Println("You are in no workspace now. Create one with: capi workspace create NAME")
		return nil
	}
	fmt.Printf("It was the one in use. Choose another with: capi use %s (yours: %s)\n", quoted(list[0].Name), wsNames(list))
	return nil
}

// rememberWorkspace puts a workspace's new name in the saved logins that are
// in it, or takes it out of them when now is empty.
func rememberWorkspace(id string, now workspace) error {
	f, _, err := readCtlFile()
	if err != nil {
		return err
	}
	changed := false
	for i := range f.Contexts {
		if f.Contexts[i].Workspace == id {
			f.Contexts[i].Workspace, f.Contexts[i].WorkspaceName, changed = now.ID, now.Name, true
		}
	}
	if f.Local != nil && f.Local.Workspace == id {
		f.Local, changed = &localChoice{Workspace: now.ID, WorkspaceName: now.Name}, true
		if now.ID == "" {
			f.Local = nil
		}
	}
	if !changed {
		return nil
	}
	_, err = writeCtlFile(f)
	return err
}
