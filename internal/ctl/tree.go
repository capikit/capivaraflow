package ctl

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// Groups of the command line (the headings of "capi --help").
const (
	GroupContext    = "context"
	GroupAutomation = "automation"
	GroupData       = "data"
	GroupIntegrate  = "integrations"
	GroupInfra      = "infra"
	GroupWorkspace  = "workspace"
	GroupServer     = "server"
	GroupFiles      = "files"
)

// HelpGroups are the headings of "capi --help", in order.
func HelpGroups() []*cobra.Group {
	return []*cobra.Group{
		{ID: GroupContext, Title: "Servers and updates (which server a command acts on: capi status):"},
		{ID: GroupAutomation, Title: "Automations:"},
		{ID: GroupData, Title: "Data and apps:"},
		{ID: GroupIntegrate, Title: "Integrations:"},
		{ID: GroupInfra, Title: "Infrastructure:"},
		{ID: GroupWorkspace, Title: "Account and workspace:"},
		{ID: GroupFiles, Title: "Files and reference:"},
		{ID: GroupServer, Title: "Advanced: this machine (runs here, not through a context):"},
	}
}

// Commands builds the client commands of capi: one group per thing a person
// works with (workflows, executions, tables...), each with the same verbs
// (list, show, create, edit, delete), and a few that take files of any kind
// (apply, export, explain). annotations marks them as not needing the
// server's config file.
func Commands(annotations map[string]string) []*cobra.Command {
	in := func(group string, cmds ...*cobra.Command) []*cobra.Command {
		for _, c := range cmds {
			c.GroupID = group
		}
		return cmds
	}

	workflows := workflowsCmd()
	workflows.AddCommand(
		named(runCmd(), "run"),
		pass(showCmd(), "show WORKFLOW", "Show a workflow: its steps, versions and state", "workflow", 1),
		pass(exportCmd(), "export WORKFLOW", "Print a workflow as a YAML file (capi apply takes it back)", "", 1),
	)
	executions := executionsCmd()
	executions.AddCommand(
		pass(showCmd(), "show ID", "Show an execution: what each step did", "execution", 1),
		named(logsCmd(), "logs"),
		waitsCmd(),
	)
	assistant := assistantCmd()
	assistant.AddCommand(interactionsCmd())

	// The older "capi auth login/logout/whoami", kept hidden for scripts.
	auth := &cobra.Command{Use: "auth", Short: "Sign in to a server, sign out, and see which account is in use (also capi login, logout, status)", Hidden: true}
	auth.AddCommand(loginCmd(), logoutCmd(), named(whoamiCmd(), "whoami", "status"))

	ws := workspacesCmd()
	ws.Use = "workspace"
	ws.Aliases = []string{"workspaces", "ws"}
	ws.Short = "Your workspaces, and the members, API keys, projects, folders and activity log of the one in use"
	ws.AddCommand(membersCmd(), keysCmd(), projectsCmd(), foldersCmd(), auditCmd())

	admin := &cobra.Command{Use: "admin", Short: "Administer the server through its API: accounts, invites, backups, HTTPS, manifests"}
	oldUpdate := serverUpdateCmd()
	oldUpdate.Hidden = true // the older form of capi update
	admin.AddCommand(usersCmd(), invitesCmd(), backupsCmd(), oldUpdate, httpsCmd(), manifestsCmd())

	infra := InfraCommand(nil)

	out := []*cobra.Command{}
	out = append(out, in(GroupContext, loginCmd(), logoutCmd(), useCmd(), statusCmd(), updateCmd())...)
	out = append(out, in(GroupAutomation, workflows, executions, assistant, roomsCmd())...)
	out = append(out, in(GroupData, tablesCmd(), lowCodeAppsCmd(), mediaCmd())...)
	out = append(out, in(GroupIntegrate, connectionsCmd(), providersCmd(), modulesCmd())...)
	out = append(out, in(GroupInfra, append(KindCommands(), infra)...)...)
	out = append(out, in(GroupWorkspace, auth, ws, admin)...)
	out = append(out, in(GroupFiles, applyCmd(), diffCmd(), named(exportCmd(), "export"), explainCmd(), apiCmd())...)
	for _, c := range out {
		normalize(c)
		c.Annotations = annotations
		c.SilenceUsage = true
	}
	return out
}

// named gives a command another first word (and extra aliases).
func named(c *cobra.Command, name string, aliases ...string) *cobra.Command {
	if f := strings.Fields(c.Use); len(f) > 0 {
		f[0] = name
		c.Use = strings.Join(f, " ")
	}
	c.Aliases = append(c.Aliases, aliases...)
	return c
}

// pass turns one of the older "verb KIND NAME" commands into a "NAME" one
// under a group: kind is put in front of the arguments.
func pass(verb *cobra.Command, use, short, kind string, nargs int) *cobra.Command {
	run := verb.RunE
	c := verb
	c.Use, c.Short, c.Long, c.Example = use, short, "", ""
	c.Args = cobra.ExactArgs(nargs)
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if kind != "" {
			args = append([]string{kind}, args...)
		}
		return run(cmd, args)
	}
	return c
}

// normalize gives every group the same verbs: "show" (also "get"), "delete"
// (also "rm", "remove"), "edit", and "list" (also "ls") for a group that
// lists when called alone.
func normalize(c *cobra.Command) {
	for _, sub := range c.Commands() {
		switch sub.Name() {
		case "get":
			if c.Name() != "tables" || !hasChild(c, "show") {
				named(sub, "show", "get")
			}
		case "rm":
			named(sub, "delete", "rm")
		}
		normalize(sub)
	}
	if c.RunE != nil && c.HasSubCommands() && !hasChild(c, "list") && c.Name() != "apply" {
		list := &cobra.Command{
			Use:     "list",
			Aliases: []string{"ls"},
			Short:   "List them (the same as " + c.CommandPath() + " alone)",
			Args:    c.Args,
			RunE:    c.RunE,
		}
		list.Flags().AddFlagSet(c.LocalNonPersistentFlags())
		c.AddCommand(list)
	}
	dedupe(c)
}

func hasChild(c *cobra.Command, name string) bool {
	for _, s := range c.Commands() {
		if s.Name() == name {
			return true
		}
	}
	return false
}

// dedupe drops aliases that are the command's own name or repeated.
func dedupe(c *cobra.Command) {
	seen := map[string]bool{c.Name(): true}
	keep := c.Aliases[:0]
	for _, a := range c.Aliases {
		if !seen[a] {
			seen[a] = true
			keep = append(keep, a)
		}
	}
	c.Aliases = keep
}

// Legacy is the old "capi ctl", kept hidden so scripts that use it go on
// working; it says once where its commands went.
func Legacy(annotations map[string]string) *cobra.Command {
	c := Command(annotations)
	c.Hidden = true
	c.Short = "The older form of the client commands (see capi --help)"
	c.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		Begin(cmd)
		if os.Getenv("CAPIVARAFLOW_NO_NOTICE") == "" {
			fmt.Fprintln(os.Stderr, `note: "capi ctl ..." is the older form; the same commands are now "capi workflows", "capi executions", "capi login"... (capi --help)`)
		}
	}
	for _, s := range c.Commands() {
		normalize(s)
	}
	return c
}
