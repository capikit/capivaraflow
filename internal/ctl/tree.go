package ctl

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"capivaraflow/internal/infra/resource"
)

// Groups of the command line (the headings of "capi --help").
const (
	GroupContext = "context"
	GroupWork    = "work"
	GroupInfra   = "infra"
	GroupAccount = "account"
	GroupFiles   = "files"
	GroupServer  = "server"
)

// HelpGroups are the headings of "capi --help", in order.
func HelpGroups() []*cobra.Group {
	return []*cobra.Group{
		{ID: GroupContext, Title: "Servers (which server a command acts on: capi status):"},
		{ID: GroupWork, Title: "Work (the sections of the panel):"},
		{ID: GroupInfra, Title: "Infrastructure (what keeps running, and the addresses that lead to it):"},
		{ID: GroupAccount, Title: "Your keys, the workspace and the server:"},
		{ID: GroupFiles, Title: "Files and reference (any section):"},
		{ID: GroupServer, Title: "This machine (runs here, not through a context):"},
	}
}

// Commands builds the client commands of capi, grouped like the panel:
// workflow, table, app and room, the kinds of infrastructure most people
// need (container, domain, job, volume, secret) and infra for the rest, then
// workspace (what belongs to one
// workspace) and admin (what is the whole server's),
// each with the same verbs (list, show, create, edit, delete), and a few
// that take files of any section (apply, diff, export, explain).
// annotations marks them as not needing the server's config file.
func Commands(annotations map[string]string) []*cobra.Command {
	cur := topLevel()

	workflow := rename(cur["workflows"], "workflow")
	workflow.Short = "Workflows: list, create, edit, run and publish them; their executions and assistant"
	workflow.AddCommand(rename(cur["executions"], "execution", "executions"), cur["assistant"])
	table := rename(cur["tables"], "table", "tables")
	table.Short = "Data tables: list and create them; their columns, rows, CSV import and export"
	app := rename(cur["apps"], "app")
	app.Short = "Low-code apps: list them, print one as YAML, who can open it, its versions, its pictures"
	app.AddCommand(cur["media"])
	infra := cur["infra"]
	infra.Short = "The overview of it all, events, CPU and memory, and the finer kinds (network, firewall, image...)"
	infra.Long = `What most people need is one word away: capi container, domain, job, volume and
secret. Here is what concerns all of them (capi infra alone shows the overview;
status, events, top, orphans, running) and the kinds for finer control: service,
config, network, addresses, firewall, image, build.

Every kind has the same verbs (list, show, create, edit, delete, and its own
actions). Files: capi apply -f, capi diff -f, capi export --kind KIND.`
	infra.Example = `  capi infra
  capi infra network create backend
  capi infra firewall create staff --domains admin.example.com --allow office
  capi infra events --kind container --warnings
  capi infra top`
	var everyday []*cobra.Command
	for _, k := range resource.Kinds() {
		if resource.Everyday(k.Name) {
			everyday = append(everyday, rename(cur[k.Name], k.Name, k.Name+"s"))
		} else {
			infra.AddCommand(cur[k.Name])
		}
	}
	room := rename(cur["rooms"], "room")
	ws := cur["workspace"]
	ws.AddCommand(
		rename(cur["connections"], "connection", "connections"),
		rename(cur["providers"], "provider", "providers"))
	singular(ws, "members", "projects", "folders")
	admin := cur["admin"]
	singular(admin, "users", "invites", "backups", "manifests")
	admin.Short = "Administer the server through its API: update it, accounts, invites, backups, HTTPS, modules, manifests"
	admin.AddCommand(cur["update"], rename(cur["modules"], "module", "modules"))

	out := []*cobra.Command{}
	add := func(id string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = id
			out = append(out, c)
		}
	}
	add(GroupContext, cur["login"], cur["logout"], cur["use"], cur["status"])
	add(GroupWork, workflow, table, app, room)
	add(GroupInfra, append(everyday, infra)...)
	add(GroupAccount, rename(cur["keys"], "key", "keys"), ws, admin)
	add(GroupFiles, cur["apply"], cur["diff"], cur["export"], cur["explain"], cur["api"])

	for _, c := range out {
		normalize(c)
		c.Annotations = annotations
		c.SilenceUsage = true
	}
	return out
}

// topLevel builds every client command before it is put in its section, by
// name.
func topLevel() map[string]*cobra.Command {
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

	ws := workspacesCmd()
	ws.Use = "workspace"
	ws.Aliases = []string{"workspaces", "ws"}
	ws.Short = "Your workspaces, and the connections, AI providers, members, projects, folders and activity log of the one in use"
	ws.AddCommand(membersCmd(), projectsCmd(), foldersCmd(), auditCmd(false))

	admin := &cobra.Command{Use: "admin", Short: "Administer the server through its API: accounts, invites, backups, HTTPS, manifests"}
	admin.AddCommand(usersCmd(), invitesCmd(), auditCmd(true), backupsCmd(), httpsCmd(), manifestsCmd())

	all := []*cobra.Command{loginCmd(), logoutCmd(), useCmd(), statusCmd(), updateCmd(),
		workflows, executions, assistant, roomsCmd(), tablesCmd(), lowCodeAppsCmd(), mediaCmd(),
		connectionsCmd(), providersCmd(), modulesCmd(), InfraCommand(nil), ws, admin, keysCmd(),
		applyCmd(), diffCmd(), named(exportCmd(), "export"), explainCmd(), apiCmd()}
	all = append(all, KindCommands()...)
	out := map[string]*cobra.Command{}
	for _, c := range all {
		out[c.Name()] = c
	}
	return out
}

// rename gives a command a new name, keeping the old one as an alias.
func rename(c *cobra.Command, name string, aliases ...string) *cobra.Command {
	named(c, name, aliases...)
	return c
}

// singular names the given subcommands of c in the singular (members →
// member), the plural kept as an alias.
func singular(c *cobra.Command, plurals ...string) {
	for _, sub := range c.Commands() {
		for _, p := range plurals {
			if sub.Name() == p {
				rename(sub, strings.TrimSuffix(p, "s"), p)
			}
		}
	}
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
			if (c.Name() != "tables" && c.Name() != "table") || !hasChild(c, "show") {
				named(sub, "show", "get")
			}
		case "rm":
			named(sub, "delete", "rm")
		case "ls":
			named(sub, "list", "ls")
		}
		// The short forms people type out of habit work everywhere.
		switch sub.Name() {
		case "list":
			sub.Aliases = append(sub.Aliases, "ls")
		case "delete":
			sub.Aliases = append(sub.Aliases, "rm")
		case "show":
			sub.Aliases = append(sub.Aliases, "get")
		}
		normalize(sub)
	}
	if c.RunE != nil && c.HasSubCommands() && !hasChild(c, "list") && c.Name() != "apply" {
		list := &cobra.Command{
			Use:     "list",
			Aliases: []string{"ls"},
			Short:   listSays[c.CommandPath()] + " (the same as capi " + c.CommandPath() + " alone)",
			Args:    c.Args,
			RunE:    c.RunE,
		}
		list.Flags().AddFlagSet(c.LocalNonPersistentFlags())
		c.AddCommand(list)
	}
	dedupe(c)
	if c.HasSubCommands() {
		// "capi table row insert --set ..." would only hear that --set is
		// unknown: say that the word before it is not a command.
		c.SetFlagErrorFunc(func(at *cobra.Command, err error) error {
			if words := at.Flags().Args(); at.HasSubCommands() && len(words) > 0 {
				var has []string
				for _, s := range at.Commands() {
					if s.IsAvailableCommand() {
						has = append(has, s.Name())
					}
				}
				return fmt.Errorf("unknown command %q for %q (it has: %s)", words[0], at.CommandPath(), strings.Join(has, ", "))
			}
			return err
		})
	}
}

// listSays is what "list" shows in each group that lists when called alone.
var listSays = map[string]string{
	"workflow":                        "List the workspace's workflows",
	"workflow assistant":              "Show the conversation of a workflow",
	"workflow assistant interactions": "List what the assistant waits for you to answer or approve",
	"workflow execution":              "List the runs of the workspace, the newest first",
	"workflow execution wait":         "List the runs that wait for an approval, a call or a date",
	"table":                           "List the workspace's tables",
	"app":                             "List the workspace's apps",
	"app media":                       "List the pictures of the workspace's apps",
	"app link":                        "List the personal links of an app",
	"room":                            "List the workspace's agent rooms",
	"infra":                           "Show each kind counted by state, and what does not work",
	"infra running":                   "List what runs now, whatever started it",
	"workspace":                       "List your workspaces",
	"workspace member":                "List the workspace's members and their roles",
	"workspace project":               "List the workspace's projects",
	"workspace folder":                "List the folders of a project",
	"workspace connection":            "List the workspace's connections",
	"workspace provider":              "List the AI providers the workspace can use",
	"admin user":                      "List the server's accounts",
	"admin invite":                    "List the invites nobody has used yet",
	"admin backup":                    "List the backups, where they are and when the next one is made",
	"admin https":                     "Show the name, the state of its certificate and the addresses that open the panel",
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
