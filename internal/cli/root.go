// Package cli defines the llmflow command line with cobra. Every command
// reads its configuration through viper (flags > env > llmflow.yaml >
// defaults).
package cli

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"llmflow/internal/config"
	"llmflow/internal/ctl"
)

type cli struct {
	cfgFile string
	v       *viper.Viper
}

// Execute runs the CLI.
func Execute() error {
	c := &cli{v: config.New()}
	root := &cobra.Command{
		Use:   "llmflow",
		Short: "AI-built workflow automation in a single binary",
		Long: "llmflow serves the web interface, REST API, scheduler and workflow workers.\n" +
			"Configuration comes from flags, LLMFLOW_* environment variables or llmflow.yaml.",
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
	root.PersistentFlags().StringVar(&c.cfgFile, "config", os.Getenv("LLMFLOW_CONFIG"), "config file (default: $LLMFLOW_CONFIG, ./llmflow.yaml, the user config dir, /etc/llmflow, then the install folder's config.yaml)")
	config.BindDBFlags(c.v, root.PersistentFlags())
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)
	root.Flags().AddFlagSet(serveFlags)
	root.AddCommand(c.serveCmd(serveFlags), c.migrateCmd(), c.userCmd(), c.configCmd(), keygenCmd(), c.rotateKeyCmd(), versionCmd(), c.updateCmd(), c.backupCmd(), serviceCmd(),
		ctl.Command(map[string]string{noConfig: "1"}), ctl.InfraCommand(map[string]string{noConfig: "1"}))
	return root.Execute()
}

// noConfig marks a command that does not read the server configuration.
const noConfig = "llmflow/no-config"

func (c *cli) config() *config.Config { return config.Load(c.v) }
