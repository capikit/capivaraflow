package ctl

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"time"

	"github.com/spf13/cobra"
)

// backupInfo mirrors backup.Info.
type backupInfo struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Created  time.Time `json:"created"`
	Manifest *struct {
		Trigger    string   `json:"trigger"`
		Database   string   `json:"database"`
		Workspaces []string `json:"workspaces"`
		Volumes    []string `json:"volumes"`
	} `json:"manifest"`
}

func sizeText(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func backupsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "backups",
		Aliases: []string{"backup"},
		Short:   "Backups of the whole server (administrators)",
		Long: `Lists the server's backups: its database (SQLite), the workspaces' tables,
named volumes, certificates and installed modules, in one .tar.gz each. They
are made on the schedule in backup.schedule (03:00 every day by default) and
the newest backup.keep are kept.

Restoring needs the server stopped: download a backup, stop llmflow and run
llmflow backup restore FILE on the server (see llmflow backup restore --help).`,
		Example: `  llmflow ctl backups
  llmflow ctl backups create
  llmflow ctl backups download llmflow-20261214-030000.tar.gz`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var out struct {
				Backups  []backupInfo `json:"backups"`
				Dir      string       `json:"dir"`
				Schedule string       `json:"schedule"`
				Next     *time.Time   `json:"next"`
				Keep     int          `json:"keep"`
				Database string       `json:"database"`
			}
			if err := c.Do(cmd.Context(), "GET", "/backups", nil, &out); err != nil {
				return err
			}
			return render(output, out, func(t *table) {
				t.head("NAME", "SIZE", "MADE", "BY")
				for _, b := range out.Backups {
					by := ""
					if b.Manifest != nil {
						by = b.Manifest.Trigger
					}
					t.row(b.Name, sizeText(b.Size), b.Created.Local().Format("2006-01-02 15:04"), by)
				}
				t.flush()
				sched := "off"
				if out.Schedule != "" {
					sched = out.Schedule
					if out.Next != nil {
						sched += " (next " + out.Next.Local().Format("2006-01-02 15:04") + ")"
					}
				}
				fmt.Printf("\nKept in %s; schedule %s; the newest %d are kept.\n", out.Dir, sched, out.Keep)
				if out.Database == "external" {
					fmt.Println("The database is Postgres or MySQL: back it up with its own tools (pg_dump, mysqldump).")
				}
			})
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(backupCreateCmd(), backupDownloadCmd(), backupDeleteCmd())
	return cmd
}

func backupCreateCmd() *cobra.Command {
	var noWait bool
	cmd := &cobra.Command{
		Use:     "create",
		Short:   "Make a backup now (waits until it is done)",
		Example: `  llmflow ctl backups create`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", "/backups", nil, nil); err != nil {
				return err
			}
			if noWait {
				fmt.Println("Backup started.")
				return nil
			}
			fmt.Fprint(os.Stderr, "Making the backup")
			for {
				select {
				case <-cmd.Context().Done():
					return cmd.Context().Err()
				case <-time.After(2 * time.Second):
				}
				var st struct {
					Backups   []backupInfo `json:"backups"`
					Running   bool         `json:"running"`
					LastError string       `json:"lastError"`
				}
				if err := c.Do(cmd.Context(), "GET", "/backups", nil, &st); err != nil {
					return err
				}
				if st.Running {
					fmt.Fprint(os.Stderr, ".")
					continue
				}
				fmt.Fprintln(os.Stderr)
				if st.LastError != "" {
					return fmt.Errorf("the backup failed: %s", st.LastError)
				}
				if len(st.Backups) > 0 {
					fmt.Printf("Made %s (%s)\n", st.Backups[0].Name, sizeText(st.Backups[0].Size))
				}
				return nil
			}
		},
	}
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "start it and return")
	return cmd
}

func backupDownloadCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:     "download NAME",
		Short:   "Download a backup",
		Example: `  llmflow ctl backups download llmflow-20261214-030000.tar.gz -o ~/backups/`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			resp, err := c.Stream(cmd.Context(), "GET", "/backups/"+url.PathEscape(args[0]), nil, "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			dst := args[0]
			if out != "" {
				dst = out
				if st, err := os.Stat(out); err == nil && st.IsDir() {
					dst = out + string(os.PathSeparator) + args[0]
				}
			}
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return err
			}
			n, err := io.Copy(f, resp.Body)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Wrote %s (%s)\n", dst, sizeText(n))
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "", "file or folder to write (default: the backup's name here)")
	return cmd
}

func backupDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "delete NAME",
		Aliases: []string{"rm"},
		Short:   "Delete a backup",
		Example: `  llmflow ctl backups delete llmflow-20261214-030000.tar.gz`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", "/backups/"+url.PathEscape(args[0]), nil, nil); err != nil {
				return err
			}
			fmt.Println("Deleted", args[0])
			return nil
		},
	}
}
