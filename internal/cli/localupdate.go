package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/app"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/update"
)

// localUpdate is what capi local update needs from the machine; tests replace
// its parts.
type localUpdate struct {
	client     func() *update.Client
	executable func() (string, error)
	machine    func() update.Machine
	current    string
	// On a machine that runs a server, the server does it: a backup, the
	// restart and the way back.
	server     func(ctx context.Context, version string, yes, now bool, timeout time.Duration) error
	serverList func(ctx context.Context, output string, all bool) error
}

// localUpdateCmd is capi local update: it brings this machine to another
// release, its server when it runs one and else only its capi, which takes no
// server, only the releases on GitHub.
func (c *cli) localUpdateCmd() *cobra.Command {
	su := &localUpdate{
		client: func() *update.Client {
			cfg := c.config()
			return &update.Client{Repository: cfg.UpdateRepository, Key: cfg.UpdatePublicKey, API: cfg.UpdateAPIURL, Download: cfg.UpdateDownloadURL}
		},
		executable: func() (string, error) {
			self, err := os.Executable()
			if err != nil {
				return "", err
			}
			return filepath.EvalSymlinks(self)
		},
		machine:    update.ThisMachine,
		current:    app.Version,
		server:     ctl.UpdateThisServer,
		serverList: ctl.ListForThisServer,
	}
	return su.command()
}

func (su *localUpdate) command() *cobra.Command {
	var yes, now bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "update [VERSION]",
		Short: "Update THIS machine to the latest or a chosen release: its server when it runs one, else its capi",
		Long: `Updates THIS MACHINE, and never the server of a context: for that, use
"capi admin update".

On a computer that only has the capi command, it downloads the release from
GitHub, checks it and that it runs, and replaces this capi, keeping the old
one beside it as .previous. If the file is not writable by you (installed as
root), run it with sudo.

On a machine that runs a capivaraflow server, the server is updated: it asks
first (--yes skips the question), then the server makes a backup, installs the
release and restarts, and puts the previous version back if the new one does
not come up. Run it with sudo there. With the server down, use
"capi local recover".`,
		Example: `  capi local update
  capi local update v0.1.29
  capi local update list
  sudo capi local update --yes      # on a server, without the question`,
		Args:    cobra.MaximumNArgs(1),
		PreRunE: func(*cobra.Command, []string) error { return onlyHere() },
		RunE: func(cmd *cobra.Command, args []string) error {
			version := ""
			if len(args) == 1 {
				version = args[0]
			}
			if server, _ := su.machine().IsServer(); server {
				return su.server(cmd.Context(), version, yes, now, timeout)
			}
			return su.run(cmd.Context(), version)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "on a server: do not ask before updating")
	cmd.Flags().BoolVar(&now, "now", false, "on a server: restart at once, cutting the executions and assistant answers still running")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Minute, "on a server: how long to wait for the new version")
	var output string
	var all bool
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the releases this machine can be updated to (newer ones marked)",
		Args:    cobra.NoArgs,
		PreRunE: func(*cobra.Command, []string) error { return onlyHere() },
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if server, _ := su.machine().IsServer(); server {
				return su.serverList(ctx, output, all)
			}
			releases, err := su.client().Releases(ctx)
			if err != nil {
				return err
			}
			if output != "json" && output != "yaml" {
				fmt.Fprintf(os.Stderr, "Releases for this machine's capi, which is %s:\n", su.current)
			}
			return ctl.ListReleases(output, ctl.ReleaseRows(releases, su.current), all)
		},
	}
	list.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	list.Flags().BoolVar(&all, "all", false, "list every release, not only the newer ones, the installed one and the "+fmt.Sprint(ctl.OlderShown)+" before it")
	cmd.AddCommand(list)
	return cmd
}

func (su *localUpdate) run(ctx context.Context, version string) error {
	target, err := su.executable()
	if err != nil {
		return err
	}
	if err := writable(target); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	client := su.client()
	if version == "" {
		latest, err := client.Latest(ctx)
		if err != nil {
			return err
		}
		version = latest.Version
		if !update.Valid(su.current) {
			return fmt.Errorf("this capi is a development build (%s); name the release to install: capi local update %s", su.current, version)
		}
		if update.Compare(version, su.current) <= 0 {
			fmt.Printf("This machine's capi is %s; the latest release is %s. Nothing to do.\n", su.current, version)
			return nil
		}
	} else {
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		if !update.Valid(version) {
			return fmt.Errorf("%q is not a release version (see capi local update list)", version)
		}
		if update.Valid(su.current) && update.Compare(version, su.current) == 0 {
			fmt.Printf("This machine's capi is already %s.\n", version)
			return nil
		}
	}
	fmt.Printf("This machine's capi (%s): %s → %s\n", target, su.current, version)
	show := newUpdateProgress()
	client.Progress = show.on
	if err := client.Install(ctx, version, target); err != nil {
		show.fail()
		if errors.Is(err, fs.ErrPermission) {
			return notWritable(target)
		}
		return err
	}
	show.done()
	fmt.Printf("This machine's capi is now %s (the previous one is kept as %s.previous).\n", version, target)
	fmt.Println("A server you started from this file keeps the old version until you start it again.")
	return nil
}

// onlyHere refuses a --context: this command never leaves the machine.
func onlyHere() error {
	if name := ctl.ContextNamed(); name != "" && name != ctl.LocalContext {
		return fmt.Errorf("capi local update is for this machine; to update the server of a context: capi admin update --context %s", name)
	}
	return nil
}

// writable checks that the executable and its folder can be replaced by
// this user, before anything is downloaded. It never asks for more rights.
func writable(target string) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".capi-write-check-*")
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return notWritable(target)
		}
		return err
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

func notWritable(target string) error {
	return fmt.Errorf("cannot replace %s: its folder is not writable by you. Run: sudo capi local update, or reinstall with deploy/install.sh", target)
}
