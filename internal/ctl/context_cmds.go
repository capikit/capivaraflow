package ctl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/update"
)

// contextStatus is one line of capi status.
type contextStatus struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Local   bool   `json:"local,omitempty"`
	// Environment: CAPIVARAFLOW_SERVER, _TOKEN or _WORKSPACE say to use it.
	Environment bool   `json:"environment,omitempty"`
	Server      string `json:"server"`
	// Workspace is the id of the one in use on this server; Workspaces are
	// all the login may use.
	Workspace  string            `json:"workspace,omitempty"`
	Workspaces []workspaceStatus `json:"workspaces,omitempty"`
	Account    string            `json:"account,omitempty"`
	Admin      bool              `json:"admin,omitempty"`
	Reachable  bool              `json:"reachable"`
	Version    string            `json:"version,omitempty"`
	Paused     bool              `json:"paused,omitempty"` // nothing starts by itself on it
	Error      string            `json:"error,omitempty"`
	// Latest is set when the server reports a newer release (only
	// administrators are told).
	Latest          string `json:"latest,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
}

// workspaceStatus is a workspace of a server in capi status.
type workspaceStatus struct {
	workspace
	Current bool `json:"current"` // the one in use on its server
}

// probe asks a context's server who the login is, which workspaces it may use
// and which version the server runs, and, for an administrator, whether a
// newer release exists.
func probe(ctx context.Context, e contextEntry) contextStatus {
	st := contextStatus{Name: e.Context, Current: e.Current, Local: e.Local, Environment: e.Environment, Server: e.Server, Workspace: e.Workspace}
	c, err := NewClient(e.Settings)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	c.Context = "" // reading only: no target line
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var me struct {
		User struct {
			Name    string `json:"name"`
			Email   string `json:"email"`
			IsAdmin bool   `json:"isAdmin"`
		} `json:"user"`
		Workspaces []workspace `json:"workspaces"`
		Paused     bool        `json:"paused"`
	}
	if err := c.Do(ctx, "GET", "/auth/me", nil, &me); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			st.Reachable = true
			if apiErr.Status == http.StatusUnauthorized {
				st.Error = "the key was refused: capi login again"
			} else {
				st.Error = apiErr.Error()
			}
		} else {
			st.Error = "unreachable"
		}
		return st
	}
	st.Reachable, st.Admin, st.Version, st.Paused = true, me.User.IsAdmin, c.LastVersion, me.Paused
	st.Account = me.User.Email
	if st.Account == "" {
		st.Account = me.User.Name
	}
	switch w, ok := pick(me.Workspaces, e.asked); {
	case ok:
		st.Workspace = w.ID // asked for by name
	case e.Workspace == "" && e.asked == "" && len(me.Workspaces) == 1:
		st.Workspace = me.Workspaces[0].ID // the only one there is
	}
	for _, w := range me.Workspaces {
		st.Workspaces = append(st.Workspaces, workspaceStatus{w, w.ID == st.Workspace})
	}
	if me.User.IsAdmin {
		var up updateStatus
		if c.Do(ctx, "GET", "/update", nil, &up) == nil {
			if st.Version == "" {
				st.Version = up.Current
			}
			if up.Available && up.Latest != nil {
				st.UpdateAvailable, st.Latest = true, up.Latest.Version
			}
		}
	}
	return st
}

// statusCmd lists every server and workspace, with the servers' state.
func statusCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Where you are: your servers and workspaces, * on the ones in use, and their versions",
		Long: `Lists the servers you are signed in to and the workspaces you have in them:
"*" marks where the next commands act. Each server shows its address, your
account, the version it runs and "available" when it reports a newer release
(administrators only); one that does not answer shows "unreachable" and the
others are still listed. The last line is this capi's own version, on this
machine.

Switch with "capi use WORKSPACE" or "capi use SERVER/WORKSPACE": one login
covers all your workspaces of a server.`,
		Example: `  capi status
  capi status -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := listContexts()
			if err != nil {
				return err
			}
			list := make([]contextStatus, len(entries))
			// The comparison is in the list: no warning line here.
			warnedVersion = true
			var wg sync.WaitGroup
			for i, e := range entries {
				wg.Add(1)
				go func() {
					defer wg.Done()
					list[i] = probe(cmd.Context(), e)
				}()
			}
			wg.Wait()
			out := struct {
				Contexts []contextStatus `json:"contexts"`
				CLI      struct {
					Version string `json:"version"`
				} `json:"cli"`
			}{Contexts: list}
			out.CLI.Version = Version
			return render(output, out, func(t *table) { printStatus(t, list) })
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

func printStatus(t *table, list []contextStatus) {
	star := func(on bool) string {
		if on {
			return "*"
		}
		return ""
	}
	if len(list) == 0 {
		t.row("Not signed in to any server yet: capi login URL")
	} else {
		t.head("", "SERVER", "ADDRESS", "ACCOUNT", "VERSION", "UPDATE")
	}
	newest, spaces := "", 0
	for _, s := range list {
		version, upd := cmp.Or(s.Error, s.Version, "unknown"), ""
		if s.Paused {
			version += " (paused)"
		}
		if s.UpdateAvailable {
			upd = s.Latest + " available"
		}
		if olderThan(newest, s.Version) || (newest == "" && update.Valid(s.Version)) {
			newest = s.Version
		}
		t.row(star(s.Current), s.Name, s.Server, cmp.Or(s.Account, "-"), version, upd)
		spaces += len(s.Workspaces)
	}
	t.flush()
	if spaces > 0 {
		fmt.Println()
		t.head("", "WORKSPACE", "SERVER", "ROLE")
		for _, s := range list {
			for _, w := range s.Workspaces {
				t.row(star(s.Current && w.Current), w.Name, s.Name, w.Role)
			}
		}
		t.flush()
	}
	switch {
	case slices.ContainsFunc(list, func(s contextStatus) bool { return s.Environment }):
		fmt.Println("\nThe environment of this terminal chooses (CAPIVARAFLOW_SERVER, CAPIVARAFLOW_TOKEN, CAPIVARAFLOW_WORKSPACE) and wins over capi use.")
		if spaces > 1 {
			fmt.Println("Another workspace: --workspace NAME for one command, or CAPIVARAFLOW_WORKSPACE=NAME")
		}
	case spaces > 1 || len(list) > 1:
		fmt.Println("\nSwitch, without a new login: capi use WORKSPACE, or capi use SERVER/WORKSPACE")
	}
	line := "capi " + Version + " (this machine)"
	if olderThan(Version, newest) {
		line += fmt.Sprintf(": older than the server's %s. Run: capi local update", newest)
	}
	fmt.Println()
	fmt.Println(line)
}

// ServerVersion asks the server of the context in use for its version,
// quickly: capi version prints it when there is a context.
func ServerVersion(ctx context.Context) (name, server, version string, err error) {
	s, err := Load()
	if err != nil {
		return "", "", "", err
	}
	c, err := NewClient(s)
	if err != nil {
		return "", "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	warnedVersion = true
	if err := c.Do(ctx, "GET", "/auth/me", nil, nil); err != nil {
		return s.Context, c.Server, "", err
	}
	return s.Context, c.Server, c.LastVersion, nil
}
