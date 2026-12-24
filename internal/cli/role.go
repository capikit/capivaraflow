package cli

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
)

// roleCmd runs one role of the binary apart from the server. The server
// starts it (roles.assistant, roles.worker: process); nobody types it.
func roleCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "role", Short: "Run one role of the server in a process of its own (started by the server)", Hidden: true,
		Annotations: map[string]string{noConfig: "1"}}
	var socket string
	var allow []string
	var allowPrivate bool
	var served []string
	// connect applies the server's outbound rules and dials its socket.
	connect := func(cmd *cobra.Command) (context.Context, context.CancelFunc, net.Conn, *slog.Logger, error) {
		if socket == "" {
			return nil, nil, nil, nil, fmt.Errorf("--socket is required: the server starts this command")
		}
		var ports []netguard.Ports
		for _, s := range served {
			var p netguard.Ports
			if _, err := fmt.Sscanf(s, "%d-%d", &p.From, &p.To); err != nil {
				return nil, nil, nil, nil, fmt.Errorf("--outbound-served %q: use a range like 30000-30999", s)
			}
			ports = append(ports, p)
		}
		if err := netguard.Configure(netguard.Config{AllowPrivate: allowPrivate, Allow: allow, Served: ports}); err != nil {
			return nil, nil, nil, nil, err
		}
		c, err := net.Dial("unix", socket)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		return ctx, stop, c, slog.New(slog.NewTextHandler(os.Stderr, nil)), nil
	}
	assistant := &cobra.Command{
		Use:         "assistant",
		Short:       "The assistant's model loop: connects to the server's socket and runs the turns it is given",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{noConfig: "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop, c, log, err := connect(cmd)
			if err != nil {
				return err
			}
			defer stop()
			return agent.RunAssistant(ctx, c, log)
		},
	}
	var memoryMB int
	worker := &cobra.Command{
		Use:         "worker",
		Short:       "The workers' computing steps: connects to the server's socket and runs the steps it is given",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{noConfig: "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := limitMemory(memoryMB); err != nil {
				return fmt.Errorf("limiting this process's memory: %w", err)
			}
			ctx, stop, c, log, err := connect(cmd)
			if err != nil {
				return err
			}
			defer stop()
			reg := nodes.NewRegistry()
			reg.Register(core.All()...)
			reg.Register(native.All()...)
			return engine.RunWorker(ctx, c, reg, script.New(2*time.Second), log)
		},
	}
	for _, c := range []*cobra.Command{assistant, worker} {
		c.Flags().StringVar(&socket, "socket", "", "the server's socket for this role")
		c.Flags().StringArrayVar(&allow, "outbound-allow", nil, "as outbound.allow in the server's configuration")
		c.Flags().BoolVar(&allowPrivate, "outbound-allow-private", false, "as outbound.allow_private in the server's configuration")
		c.Flags().StringArrayVar(&served, "outbound-served", nil, "ports the server serves to anyone, FROM-TO")
	}
	worker.Flags().IntVar(&memoryMB, "memory", 0, "the most memory this process may take, in MB (0: no limit)")
	cmd.AddCommand(assistant, worker)
	return cmd
}
