// Package cli defines the capivaraflow command line with cobra. Every command
// reads its configuration through viper (flags > env > capivaraflow.yaml >
// defaults).
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"capivaraflow/internal/app"
	"capivaraflow/internal/config"
	"capivaraflow/internal/ctl"
)

type cli struct {
	cfgFile string
	v       *viper.Viper
}

// Execute runs the CLI.
func Execute() error { return newRoot().Execute() }

// newRoot builds the whole command line.
func newRoot() *cobra.Command {
	c := &cli{v: config.New()}
	root := &cobra.Command{
		Use:   "capi",
		Short: "Automations, apps and infrastructure in a single binary",
		Long: "capivaraflow runs workflows, low-code apps and containers. This one binary is the server\n" +
			"and the client that controls servers from any machine.\n\n" +
			"The commands follow the sections of the panel: capi workflow, table, app, infra, room;\n" +
			"then capi workspace (what belongs to one workspace) and capi admin (the whole server).\n" +
			"Where they apply the verbs are the same: list (ls), show, create, edit, delete (rm).\n\n" +
			"They act on one workspace of one server: sign in to a server once with \"capi login URL\",\n" +
			"see where you are with \"capi status\" and switch with \"capi use WORKSPACE\" or\n" +
			"\"capi use SERVER\"; for a single command, add --workspace NAME or --context SERVER.\n" +
			"A command that changes something prints its target first: → SERVER (address), workspace NAME.\n\n" +
			"\"capi admin update\" updates that server; \"capi local update\" updates this machine.\n" +
			"\"capi local\" acts on this machine's own server (install, start, config), not through a context.",
		SilenceUsage: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			ctl.Begin(cmd)
			// Client commands and those that need no server settings run
			// anywhere, by anyone, without reading the server's config file.
			for p := cmd; p != nil; p = p.Parent() {
				if p.Annotations[noConfig] != "" {
					return nil
				}
			}
			err := config.ReadFile(c.v, c.cfgFile)
			// The service already has what the environment file holds: systemd
			// reads it as root, and the service's user may not be able to.
			var env *config.EnvFileError
			if errors.As(err, &env) && cmd.Annotations[envGiven] != "" {
				fmt.Fprintln(os.Stderr, "warning:", env)
				return nil
			}
			return err
		},
	}
	// The server's own settings: the config file, the database and how it
	// listens. One set of flags, shared by every command that reads them.
	serverFlags := pflag.NewFlagSet("server", pflag.ContinueOnError)
	serverFlags.StringVar(&c.cfgFile, "config", os.Getenv("CAPIVARAFLOW_CONFIG"), "config file (default: $CAPIVARAFLOW_CONFIG, ./capivaraflow.yaml, the user config dir, /etc/capivaraflow, then the install folder's config.yaml)")
	config.BindDBFlags(c.v, serverFlags)
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)

	ctl.Version = app.Version
	ctl.GlobalFlags(root)
	root.AddGroup(ctl.HelpGroups()...)
	client := map[string]string{noConfig: "1"}
	root.AddCommand(ctl.Commands(client)...)
	root.AddCommand(moduleCmd(), c.localCmd(serverFlags, serveFlags), versionCmd())

	return root
}

// noConfig marks a command that does not read the server configuration.
const noConfig = "capivaraflow/no-config"

// envGiven marks a command that runs without the environment file when it
// cannot read it.
const envGiven = "capivaraflow/env-given"

func (c *cli) config() *config.Config { return config.Load(c.v) }

// localCmd is "capi local": this machine's own server, run here and not
// through a context. The service commands (install, start, stop...) are
// right under it; "run" starts the server in the foreground.
func (c *cli) localCmd(serverFlags, serveFlags *pflag.FlagSet) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "local",
		GroupID: ctl.GroupServer,
		Short:   "THIS machine: update its capi or its server; install the server as a service, start and stop it, its config, accounts, keys and recovery",
		Long: `Commands that act on THIS machine: they run where the server runs and read its
configuration (flags > CAPIVARAFLOW_* environment > capivaraflow.env > config file >
defaults), not through a context. To control a server, this one included, use the other commands:
"capi login URL" (or the context "local" on the server itself) and "capi status".

install, uninstall, start, stop, restart, enable, disable, status and logs manage the
systemd service under /opt/capivaraflow; run starts the server in the foreground
(without systemd, in a container image).`,
		Example: `  capi local update                            # this machine, not a context's server
  sudo capi local install --public-ports
  sudo capi local user create --email ana@example.com --admin
  sudo capi local config validate && sudo capi local restart
  capi local logs -f
  capi local run                               # in the foreground
  sudo capi local recover --install v0.1.29    # with the server down`,
	}
	cmd.PersistentFlags().AddFlagSet(serverFlags)
	run := c.serveCmd(serveFlags)
	run.Use, run.Short, run.Aliases = "run", "Start the server in the foreground (the service runs this)", []string{"serve"}
	run.Annotations = map[string]string{envGiven: "1"}
	users := c.userCmd()
	users.Use, users.Aliases = "user", []string{"users"}
	restore := c.backupCmd().Commands()[0]
	restore.Short = "Put a backup back into data_dir (stop the server first)"
	recover := c.updateCmd()
	recover.Use = "recover"
	cmd.AddCommand(run, c.migrateCmd(), c.configCmd(), users, keygenCmd(), c.rotateKeyCmd(), recover, restore, roleCmd())
	own := c.localUpdateCmd()
	own.Annotations = map[string]string{noConfig: "1"}
	cmd.AddCommand(own)
	for _, sub := range serviceCmd().Commands() {
		sub.Annotations = map[string]string{noConfig: "1"}
		cmd.AddCommand(sub)
	}
	return cmd
}
