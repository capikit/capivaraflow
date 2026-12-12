package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"llmflow/internal/app"
	"llmflow/internal/update"
)

// updateCmd checks for and installs llmflow releases. As root under systemd it
// is also the updater the web app asks for a new version (--request).
func (c *cli) updateCmd() *cobra.Command {
	var install, request, restart string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Check for a new release, or install one",
		Long: "Without flags, prints the installed and the latest release.\n" +
			"--install VERSION (or \"latest\") replaces this binary with that release, after checking its SHA-256.\n" +
			"--request FILE installs the version an administrator approved in the web app (used by the\n" +
			"llmflow-update systemd unit); it only accepts a release newer than this one.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Minute)
			defer cancel()
			cfg := c.config()
			client := &update.Client{Repository: cfg.UpdateRepository, API: cfg.UpdateAPIURL, Download: cfg.UpdateDownloadURL}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			if self, err = filepath.EvalSymlinks(self); err != nil {
				return err
			}
			switch {
			case request != "":
				v, err := update.ApplyRequest(ctx, client, request, app.Version, self)
				if err != nil {
					return err
				}
				if v == "" {
					fmt.Println("no update was requested")
					return nil
				}
				fmt.Printf("installed %s (was %s)\n", v, app.Version)
				return restartUnit(ctx, restart)
			case install != "":
				v := install
				if v == "latest" {
					r, err := client.Latest(ctx)
					if err != nil {
						return err
					}
					v = r.Version
				}
				if update.Valid(app.Version) && update.Compare(v, app.Version) == 0 {
					fmt.Printf("%s is already installed\n", v)
					return nil
				}
				if err := client.Install(ctx, v, self); err != nil {
					return err
				}
				fmt.Printf("installed %s at %s (was %s)\n", v, self, app.Version)
				return restartUnit(ctx, restart)
			}
			r, err := client.Latest(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("installed: %s\nlatest:    %s (%s)\n", app.Version, r.Version, r.URL)
			if update.Valid(app.Version) && update.Compare(r.Version, app.Version) > 0 {
				fmt.Println("A new release is available: llmflow update --install latest")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&install, "install", "", `release to install ("latest" or a version such as v1.2.0)`)
	cmd.Flags().StringVar(&request, "request", "", "install the version written in this file by the web app")
	cmd.Flags().StringVar(&restart, "restart", "", "systemd unit to restart after installing (e.g. llmflow.service)")
	return cmd
}

func restartUnit(ctx context.Context, unit string) error {
	if unit == "" {
		fmt.Println("restart llmflow to run the new version")
		return nil
	}
	out, err := exec.CommandContext(ctx, "systemctl", "restart", unit).CombinedOutput()
	if err != nil {
		return errors.New("restart " + unit + ": " + string(out))
	}
	return nil
}
