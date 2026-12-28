package cli

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/backup"
	"capivaraflow/internal/container"
)

// backupCmd restores a backup on this machine. Making, listing and
// downloading backups go through the running server (capi admin backup).
func (c *cli) backupCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Restore a backup of this server (make them with capi admin backup)",
	}
	var yes bool
	restore := &cobra.Command{
		Use:   "restore FILE",
		Short: "Put a backup back into data_dir (capivaraflow must be stopped)",
		Long: `Restores a backup made by capivaraflow (Settings > Server > Backups, or capi admin backup):
the database (SQLite), the workspaces' tables, the named volumes it holds,
certificates, installed modules and the images built on that server.

Stop capivaraflow first (sudo capi local stop). What the backup replaces is
moved to data_dir/before-restore-<time>, not deleted, so a restore can be undone
by moving it back. The whole file is checked first: a damaged backup changes
nothing. Files in volumes get back the owners they had inside the containers.
Volumes the backup does not hold stay as they are.

Containers go on running while capivaraflow is stopped. The ones that use a volume
of the backup are stopped by the restore, and start again with capivaraflow.

Connections and AI keys stay encrypted in the backup: start capivaraflow with the
same master key it had when the backup was made. With Postgres or MySQL the
database is not in the backup; restore it with that database's own tools.`,
		Example: `  sudo capi local stop
  sudo -u capivaraflow capi local restore /opt/capivaraflow/data/backups/capivaraflow-20261214-030000.tar.gz
  sudo capi local start`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := c.config()
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort(cfg.Address, cfg.Port), time.Second); err == nil {
				conn.Close()
				return fmt.Errorf("capivaraflow is running on %s:%s: stop it first (sudo capi local stop)", cfg.Address, cfg.Port)
			}
			if name := otherOwner(cfg.DataDir); name != "" {
				return fmt.Errorf("%s belongs to %s, and the server could not read what root restores: run it as that user (sudo -u %s capi local restore FILE)", cfg.DataDir, name, name)
			}
			man, err := backup.ReadManifest(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Backup made %s by capivaraflow %s (%s).\n", man.Created.Local().Format("2006-01-02 15:04"), man.Version, man.Trigger)
			fmt.Printf("It replaces, in %s:\n", cfg.DataDir)
			if man.Database == "included" {
				fmt.Println("  - the database")
			} else {
				fmt.Printf("  - not the database (%s: restore it with its own tools)\n", man.Driver)
			}
			fmt.Printf("  - the tables of %d workspace(s), certificates and installed modules\n", len(man.Workspaces))
			if len(man.Volumes) > 0 {
				fmt.Printf("  - volumes: %s (the containers that use them stop, and start again with capivaraflow)\n", strings.Join(man.Volumes, ", "))
			}
			if len(man.Images) > 0 {
				fmt.Printf("It brings the images built on that server: %s\n", strings.Join(man.Images, ", "))
			}
			if !yes {
				fmt.Print("What it replaces is moved aside, not deleted. Restore? Type yes: ")
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if strings.TrimSpace(strings.ToLower(line)) != "yes" {
					return fmt.Errorf("not restored")
				}
			}
			containers := filepath.Join(cfg.DataDir, "containers")
			var stopped []string
			tools := backup.Tools{Release: func(volumes []string) (err error) {
				stopped, err = container.StopUsing(containers, volumes)
				return err
			}}
			if r := container.NewVolumeRestorer(); r != nil {
				tools.Volumes = r
			}
			if len(man.Images) > 0 {
				if tools.Images, err = container.OpenImages(containers); err != nil {
					return fmt.Errorf("opening the images of this server: %w", err)
				}
			}
			_, aside, err := backup.Restore(args[0], cfg.DataDir, filepath.Join(containers, "volumes"), tools)
			if err != nil {
				if aside != "" {
					return fmt.Errorf("%w (what was there before is in %s)", err, aside)
				}
				return err
			}
			fmt.Printf("Restored. What was there before is in %s.\n", aside)
			if len(stopped) > 0 {
				fmt.Printf("Stopped meanwhile, and started again by capivaraflow: %s.\n", strings.Join(stopped, ", "))
			}
			fmt.Println("Start capivaraflow with the same master key as when the backup was made.")
			return nil
		},
	}
	restore.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(restore)
	return cmd
}
