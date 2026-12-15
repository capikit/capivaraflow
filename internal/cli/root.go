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
		Short: "AI-built workflow automation in a single binary",
		Long: "capivaraflow serves the web interface, REST API, scheduler and workflow workers.\n" +
			"Configuration comes from flags, CAPIVARAFLOW_* environment variables or capivaraflow.yaml.",
		SilenceUsage: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			// Client commands (ctl) and those that need no server settings run
			// anywhere, by anyone, without reading the server's config file.
			for p := cmd; p != nil; p = p.Parent() {
				if p.Annotations[noConfig] != "" {
					return nil
				}
			}
			return config.ReadFile(c.v, c.cfgFile)
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return c.serve(cmd.Context()) },
	}
	root.PersistentFlags().StringVar(&c.cfgFile, "config", os.Getenv("CAPIVARAFLOW_CONFIG"), "config file (default: $CAPIVARAFLOW_CONFIG, ./capivaraflow.yaml, the user config dir, /etc/capivaraflow, then the install folder's config.yaml)")
	config.BindDBFlags(c.v, root.PersistentFlags())
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)
	root.Flags().AddFlagSet(serveFlags)
	root.AddCommand(c.serveCmd(serveFlags), c.migrateCmd(), c.userCmd(), c.configCmd(), keygenCmd(), c.rotateKeyCmd(), versionCmd(), c.updateCmd(), c.backupCmd(), serviceCmd(),
		ctl.Command(map[string]string{noConfig: "1"}), ctl.InfraCommand(map[string]string{noConfig: "1"}))
	return root.Execute()
}

// noConfig marks a command that does not read the server configuration.
const noConfig = "capivaraflow/no-config"

func (c *cli) config() *config.Config { return config.Load(c.v) }
