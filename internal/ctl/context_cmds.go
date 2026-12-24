package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/update"
)

// useCmd switches the current context.
func useCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "use NAME",
		Short: "Switch the current context: the server the next commands act on",
		Long: `Makes NAME the current context: every command that talks to a server acts on
it from now on, until another "capi use". To act on another context for one
command only, add --context NAME to it. "capi status" lists the contexts.`,
		Example: `  capi use prod
  capi use local   # this machine's own server`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := args[0]
			f, _, err := readCtlFile()
			if err != nil {
				return err
			}
			c, ok := f.find(name)
			server := c.Server
			if !ok {
				if name != LocalContext {
					return fmt.Errorf("no context named %q (%s)", name, knownNames(f))
				}
				ls, denied, found := localSettings()
				if !found {
					if denied != "" {
						return fmt.Errorf(`context "local": this server's %s is readable only by its user: run sudo capi ...`, denied)
					}
					return errors.New(`context "local": no capivaraflow server on this machine (its data_dir/ctl.yaml was not found)`)
				}
				server = ls.Server
			}
			f.Current = name
			if _, err := writeCtlFile(f); err != nil {
				return err
			}
			fmt.Printf("Switched to %s (%s).\n", name, server)
			return nil
		},
	}
}

// contextStatus is one line of capi status.
type contextStatus struct {
	Name      string `json:"name"`
	Current   bool   `json:"current"`
	Local     bool   `json:"local,omitempty"`
	Server    string `json:"server"`
	Workspace string `json:"workspace,omitempty"`
	Account   string `json:"account,omitempty"`
	Admin     bool   `json:"admin,omitempty"`
	Reachable bool   `json:"reachable"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
	// Latest is set when the server reports a newer release (only
	// administrators are told).
	Latest          string `json:"latest,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
}

// probe asks a context's server who the login is and which version it runs,
// and, for an administrator, whether a newer release exists.
func probe(ctx context.Context, e contextEntry) contextStatus {
	st := contextStatus{Name: e.Context, Current: e.Current, Local: e.Local, Server: e.Server, Workspace: e.Workspace}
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
	st.Reachable, st.Admin, st.Version = true, me.User.IsAdmin, c.LastVersion
	st.Account = me.User.Email
	if st.Account == "" {
		st.Account = me.User.Name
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

// statusCmd lists every context with its server's state.
func statusCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "List the contexts (servers you are logged in to), which one is current, and their versions",
		Long: `Lists every context: "*" marks the current one, then its name, address,
account, the version its server runs and "update available" when that server
reports a newer release (administrators only). A server that does not answer
shows "unreachable"; the command still lists the others. The last line is this
capi's own version, on this machine.`,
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
			return render(output, out, func(t *table) {
				if len(list) == 0 {
					t.row("No contexts yet: capi login URL")
				} else {
					t.head("", "NAME", "SERVER", "ACCOUNT", "VERSION", "UPDATE")
				}
				newest := ""
				for _, s := range list {
					mark := ""
					if s.Current {
						mark = "*"
					}
					account, version, upd := s.Account, s.Version, ""
					if account == "" {
						account = "-"
					}
					switch {
					case s.Error != "":
						version = s.Error
					case version == "":
						version = "unknown"
					}
					if s.UpdateAvailable {
						upd = s.Latest + " available"
					}
					if olderThan(newest, s.Version) || (newest == "" && update.Valid(s.Version)) {
						newest = s.Version
					}
					t.row(mark, s.Name, s.Server, account, version, upd)
				}
				t.flush()
				line := "capi " + Version + " (this machine)"
				if olderThan(Version, newest) {
					line += fmt.Sprintf(": older than the server's %s. Run: capi local update", newest)
				}
				fmt.Println()
				fmt.Println(line)
			})
		},
	}
	outputFlag(cmd, &output)
	return cmd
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
