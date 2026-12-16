package ctl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// updateStatus is what GET /update answers.
type updateStatus struct {
	Current  string `json:"current"`
	Disabled bool   `json:"disabled"`
	Latest   *struct {
		Version string `json:"version"`
		URL     string `json:"url"`
	} `json:"latest"`
	Available bool   `json:"available"`
	CanApply  bool   `json:"canApply"`
	Error     string `json:"error"`
	Pending   string `json:"pending"`
	Last      *struct {
		Version    string    `json:"version"`
		OK         bool      `json:"ok"`
		Error      string    `json:"error"`
		RolledBack bool      `json:"rolledBack"`
		At         time.Time `json:"at"`
	} `json:"last"`
}

// serverUpdateCmd checks and installs releases on the server signed in to
// (capi server update does it for the binary on this machine).
func serverUpdateCmd() *cobra.Command {
	var install bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Check the server's version, or update the server to the latest release",
		Long: `Shows the release the server runs and the latest one. With --install the
server makes a backup, installs the latest release (checked by its SHA-256)
and restarts; the command waits until the new version answers, and says so
when the server put the previous one back.

This is about the server signed in to. "capi server update" updates the capi binary
on this machine. It needs an instance administrator's API key that is not
read-only, and a server installed as a service.`,
		Example: `  capi admin update
  capi admin update --install`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			var st updateStatus
			if err := c.Do(ctx, "GET", "/update?refresh=1", nil, &st); err != nil {
				return err
			}
			if st.Disabled {
				return errors.New("update checks are turned off on this server")
			}
			latest := "unknown"
			if st.Latest != nil {
				latest = st.Latest.Version
			}
			fmt.Printf("server:    %s\ninstalled: %s\nlatest:    %s\n", c.Server, st.Current, latest)
			if st.Error != "" {
				fmt.Println("the server could not look for releases:", st.Error)
			}
			if !st.Available || st.Latest == nil {
				if st.Error == "" {
					fmt.Println("The server is up to date.")
				}
				return nil
			}
			if !install {
				fmt.Println("A new release is available: capi admin update --install")
				return nil
			}
			if !st.CanApply {
				return errors.New("this server cannot update itself (it is not installed as a service); update it on the machine with: sudo capi server update --install latest")
			}
			want := st.Latest.Version
			fmt.Printf("Backing up and asking for %s...\n", want)
			var asked struct {
				Backup string `json:"backup"`
			}
			if err := c.Do(ctx, "POST", "/update", map[string]string{"version": want}, &asked); err != nil {
				return err
			}
			if asked.Backup != "" {
				fmt.Println("backup:", asked.Backup)
			}
			fmt.Printf("Installing and restarting; waiting for %s to answer...\n", want)
			return c.waitUpdated(ctx, want, time.Now(), timeout)
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "update the server to the latest release")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Minute, "how long to wait for the new version")
	return cmd
}

// waitUpdated asks the server until it runs want, or says the update
// failed. The server is away for a moment while it restarts.
func (c *Client) waitUpdated(ctx context.Context, want string, since time.Time, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		var st updateStatus
		rctx, done := context.WithTimeout(ctx, 10*time.Second)
		err := c.Do(rctx, "GET", "/update", nil, &st)
		done()
		if err == nil {
			if st.Current == want {
				fmt.Printf("The server runs %s.\n", want)
				return nil
			}
			if l := st.Last; l != nil && l.Version == want && !l.OK && l.At.After(since.Add(-time.Minute)) {
				msg := "the update failed: " + l.Error
				if l.RolledBack {
					msg += " (the previous version is running again)"
				}
				return errors.New(msg)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s did not answer in %s; see Settings > Updates in the panel, or the capivaraflow-update service on the server", want, timeout)
		case <-time.After(2 * time.Second):
		}
	}
}
