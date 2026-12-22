package cli

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/netguard"
)

// roleCmd runs one role of the binary apart from the server. The server
// starts it (roles.assistant: process); nobody types it.
func roleCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "role", Short: "Run one role of the server in a process of its own (started by the server)", Hidden: true,
		Annotations: map[string]string{noConfig: "1"}}
	var socket string
	var allow []string
	var allowPrivate bool
	assistant := &cobra.Command{
		Use:         "assistant",
		Short:       "The assistant's model loop: connects to the server's socket and runs the turns it is given",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{noConfig: "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if socket == "" {
				return fmt.Errorf("--socket is required: the server starts this command")
			}
			if err := netguard.Configure(netguard.Config{AllowPrivate: allowPrivate, Allow: allow}); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			c, err := net.Dial("unix", socket)
			if err != nil {
				return err
			}
			log := slog.New(slog.NewTextHandler(os.Stderr, nil))
			return agent.RunAssistant(ctx, c, log)
		},
	}
	assistant.Flags().StringVar(&socket, "socket", "", "the server's socket for the assistant role")
	assistant.Flags().StringArrayVar(&allow, "outbound-allow", nil, "as outbound.allow in the server's configuration")
	assistant.Flags().BoolVar(&allowPrivate, "outbound-allow-private", false, "as outbound.allow_private in the server's configuration")
	cmd.AddCommand(assistant)
	return cmd
}
