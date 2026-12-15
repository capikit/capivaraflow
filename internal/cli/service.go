package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"llmflow/internal/service"
)

// serviceCmd installs and manages llmflow as a systemd service, so the
// install script only has to put the binary on the machine.
func serviceCmd() *cobra.Command {
	l := service.Default
	root := &cobra.Command{
		Annotations: map[string]string{noConfig: "1"},
		Use:         "service",
		Short:       "Install and manage llmflow as a systemd service",
		Long: `Runs llmflow as a system service under /opt/llmflow: everything it needs lives in
that folder, plus the systemd units, the master key in /etc/credstore.encrypted and
the link /usr/local/bin/llmflow. "uninstall --purge" removes all of it.

A machine that only uses llmflow ctl needs none of this. Without systemd (a plain
container image), run llmflow serve in the foreground instead.`,
	}
	var o service.Options
	install := &cobra.Command{
		Use:   "install",
		Short: "Install or upgrade the service (idempotent)",
		Long: `Copies this binary to /opt/llmflow/bin, creates the llmflow user, writes
config.yaml and llmflow.env once, creates the master key (encrypted by systemd-creds),
writes the systemd units and starts llmflow. Run it again after replacing the binary:
it changes only what differs and restarts llmflow only then.`,
		Example: `  sudo llmflow service install
  sudo llmflow service install --address 0.0.0.0 --port 8000 --public-ports`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			self, err := os.Executable()
			if err != nil {
				return err
			}
			if self, err = filepath.EvalSymlinks(self); err != nil {
				return err
			}
			o.Out = cmd.OutOrStdout()
			in := &service.Installer{Layout: l, Options: o}
			if err := in.Install(cmd.Context(), self); err != nil {
				return err
			}
			if o.NoStart {
				return nil
			}
			base := l.Endpoint(cmd.Context())
			if !service.Healthy(cmd.Context(), base, 30*time.Second) {
				return errors.New("llmflow did not answer yet; see: llmflow service logs")
			}
			fmt.Printf(`==> llmflow is running: %s
    On a fresh install, open it to create the first administrator.

    Settings:  %s
    Secrets:   %s
    After editing either:  sudo llmflow config validate && sudo llmflow service restart
    Logs:      llmflow service logs -f

    Back up %s and the master key; without the key the data cannot be read.
`, base, l.Config(), l.EnvFile(), l.Data())
			if _, err := os.Stat(service.KeyEncrypted); err == nil {
				fmt.Printf("    The key is bound to this machine. Keep a copy: sudo systemd-creds decrypt --name=master_key %s - > somewhere-safe\n", service.KeyEncrypted)
			}
			return nil
		},
	}
	install.Flags().StringVar(&o.Address, "address", "127.0.0.1", "listen address, on the first install")
	install.Flags().IntVar(&o.Port, "port", 7731, "port, on the first install")
	install.Flags().BoolVar(&o.Docker, "docker", false, "run containers on Docker (adds the service user to the docker group)")
	install.Flags().BoolVar(&o.PublicPorts, "public-ports", false, "let the service listen on :80 and :443 for routes with automatic HTTPS; kept on later installs")
	install.Flags().BoolVar(&o.NoStart, "no-start", false, "install without starting")

	var purge, yes bool
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the service; --purge also deletes data, config, key and user",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if purge && !yes {
				tty, err := os.Open("/dev/tty")
				if err != nil || !term.IsTerminal(int(tty.Fd())) {
					return errors.New("--purge needs --yes when there is no terminal to confirm on")
				}
				defer tty.Close()
				fmt.Printf("This deletes every workflow, connection and container in %s and the master key, for good.\nType \"delete\" to go on: ", l.Prefix)
				var answer string
				_, _ = fmt.Fscanln(tty, &answer)
				if answer != "delete" {
					return errors.New("nothing was changed")
				}
			}
			return l.Uninstall(cmd.Context(), purge, cmd.OutOrStdout())
		},
	}
	uninstall.Flags().BoolVar(&purge, "purge", false, "also delete /opt/llmflow (data, config), the master key and the llmflow user")
	uninstall.Flags().BoolVar(&yes, "yes", false, "do not ask before --purge")

	simple := func(use, short string, args ...string) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if !l.Installed() {
					return errors.New("the service is not installed: sudo llmflow service install")
				}
				return service.Systemctl(cmd.Context(), args...)
			}}
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Whether the service runs and answers",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !l.Installed() {
				fmt.Println("The service is not installed (sudo llmflow service install).")
				return nil
			}
			_ = service.Systemctl(cmd.Context(), "status", "--no-pager", "--lines=0")
			base := l.Endpoint(cmd.Context())
			if service.Healthy(cmd.Context(), base, 0) {
				fmt.Printf("\nanswering at %s\n", base)
				return nil
			}
			return fmt.Errorf("not answering at %s", base)
		},
	}
	var follow bool
	var lines int
	logs := &cobra.Command{
		Use:   "logs",
		Short: "The service's log (journalctl)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			args := []string{"-u", "llmflow.service", "-u", "llmflow-update.service", "--no-pager", "-n", strconv.Itoa(lines)}
			if follow {
				args = append(args, "-f")
			}
			c := exec.CommandContext(cmd.Context(), "journalctl", args...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			return c.Run()
		},
	}
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines")
	logs.Flags().IntVarP(&lines, "lines", "n", 50, "how many recent lines")

	root.AddCommand(install, uninstall,
		simple("start", "Start llmflow", "start"),
		simple("stop", "Stop llmflow (its containers keep running and are adopted again)", "stop"),
		simple("restart", "Restart llmflow", "restart"),
		simple("enable", "Start llmflow at boot", "enable"),
		simple("disable", "Do not start llmflow at boot", "disable"),
		status, logs)
	return root
}
