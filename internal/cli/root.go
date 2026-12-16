// Package cli defines the capivaraflow command line with cobra. Every command
// reads its configuration through viper (flags > env > capivaraflow.yaml >
// defaults).
package cli

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"capivaraflow/internal/config"
	"capivaraflow/internal/ctl"
)

type cli struct {
	cfgFile string
	v       *viper.Viper
}

// Execute runs the CLI.
func Execute() error {
	c := &cli{v: config.New()}
	root := &cobra.Command{
		Use:   "capi",
		Short: "Automations, apps and infrastructure in a single binary",
		Long: "capivaraflow runs workflows, low-code apps and containers. This command both runs the\n" +
			"server (capi server) and controls one from any machine (sign in with: capi auth login).",
		SilenceUsage: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			// Client commands and those that need no server settings run
			// anywhere, by anyone, without reading the server's config file.
			for p := cmd; p != nil; p = p.Parent() {
				if p.Annotations[noConfig] != "" {
					return nil
				}
			}
			return config.ReadFile(c.v, c.cfgFile)
		},
	}
	// The server's own settings: the config file, the database and how it
	// listens. One set of flags, shared by every command that reads them.
	serverFlags := pflag.NewFlagSet("server", pflag.ContinueOnError)
	serverFlags.StringVar(&c.cfgFile, "config", os.Getenv("CAPIVARAFLOW_CONFIG"), "config file (default: $CAPIVARAFLOW_CONFIG, ./capivaraflow.yaml, the user config dir, /etc/capivaraflow, then the install folder's config.yaml)")
	config.BindDBFlags(c.v, serverFlags)
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)

	root.AddGroup(ctl.HelpGroups()...)
	client := map[string]string{noConfig: "1"}
	root.AddCommand(ctl.Commands(client)...)
	root.AddCommand(c.serverCmd(serverFlags, serveFlags), versionCmd())

	// The older forms stay, hidden, so services and scripts that use them
	// keep working: capi server start, capi server users, capi ctl ...
	for _, old := range []*cobra.Command{c.serveCmd(serveFlags), c.migrateCmd(), c.userCmd(), c.configCmd(), keygenCmd(),
		c.rotateKeyCmd(), c.updateCmd(), c.backupCmd(), serviceCmd()} {
		old.Hidden = true
		old.PersistentFlags().AddFlagSet(serverFlags)
		root.AddCommand(old)
	}
	root.AddCommand(ctl.Legacy(client))
	return root.Execute()
}

// noConfig marks a command that does not read the server configuration.
const noConfig = "capivaraflow/no-config"

func (c *cli) config() *config.Config { return config.Load(c.v) }

// serverCmd groups what runs on the server's own machine: starting it, its
// configuration, database, accounts, keys, updates, backups and service.
func (c *cli) serverCmd(serverFlags, serveFlags *pflag.FlagSet) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "server",
		GroupID: ctl.GroupServer,
		Short:   "Run this machine's server: start it, configure it, its accounts, keys, updates, backups and service",
		Long: `Commands that run on the server's own machine and read its configuration
(flags > CAPIVARAFLOW_* environment > config file > defaults). To control a
server from anywhere, sign in with "capi auth login" and use the other commands.`,
		Example: `  capi server start
  capi server config init
  capi server users create --email ana@example.com --admin
  sudo capi server service install
  capi server update --install`,
	}
	cmd.PersistentFlags().AddFlagSet(serverFlags)
	start := c.serveCmd(serveFlags)
	start.Use, start.Short, start.Aliases = "start", "Start the server", []string{"serve", "run"}
	users := c.userCmd()
	users.Use, users.Aliases = "users", []string{"user"}
	restore := c.backupCmd().Commands()[0]
	restore.Short = "Put a backup back into data_dir (stop the server first)"
	cmd.AddCommand(start, c.migrateCmd(), c.configCmd(), users, keygenCmd(), c.rotateKeyCmd(), c.updateCmd(), restore, serviceCmd())
	return cmd
}
