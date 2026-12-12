// Package cli defines the llmflow command line with cobra. Every command
// reads its configuration through viper (flags > env > llmflow.yaml >
// defaults).
package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"llmflow/internal/config"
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
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return config.ReadFile(c.v, c.cfgFile)
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return c.serve(cmd.Context()) },
	}
	root.PersistentFlags().StringVar(&c.cfgFile, "config", "", "config file (default: ./llmflow.yaml, then the user config dir, then /etc/llmflow)")
	config.BindDBFlags(c.v, root.PersistentFlags())
	serveFlags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	config.BindServeFlags(c.v, serveFlags)
	root.Flags().AddFlagSet(serveFlags)
	root.AddCommand(c.serveCmd(serveFlags), c.migrateCmd(), c.userCmd(), c.configCmd(), keygenCmd(), c.rotateKeyCmd(), versionCmd(), c.updateCmd())
	return root.Execute()
}

func (c *cli) config() *config.Config { return config.Load(c.v) }
