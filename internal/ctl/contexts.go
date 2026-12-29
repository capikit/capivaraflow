package ctl

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"

	"capivaraflow/internal/update"
)

// Contexts: like kubectl manages clusters, capi keeps one saved login per
// server ("context") in ctl.yaml, and one of them is the current one. Every
// command that talks to a server uses the current context, or the one named
// with --context. On a server's own machine its data_dir/ctl.yaml appears as
// the context "local", without any login. A login is good for every workspace
// of its account: each context remembers the one in use, "capi use" switches
// it and --workspace names another for one command (ctl_workspaces.go).

// LocalContext is the name of this machine's own server.
const LocalContext = "local"

// VersionHeader is where a server says its version, on answers to requests
// that are signed in (never to anonymous ones).
const VersionHeader = "X-Capivaraflow-Version"

// Version is this capi's own version (set by the root command).
var Version = "dev"

// contextFlag and workspaceFlag are the global --context and --workspace flags.
var contextFlag, workspaceFlag string

// GlobalFlags adds the flags every command takes: --context and --workspace.
func GlobalFlags(root *cobra.Command) {
	fs := root.PersistentFlags()
	fs.StringVar(&contextFlag, "context", "", "the server (saved login) to use for this command, without switching (see capi status)")
	fs.StringVar(&workspaceFlag, "workspace", "", "the workspace (name or id) to use for this command, without switching (see capi status)")
	_ = root.RegisterFlagCompletionFunc("context", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return contextNames(), cobra.ShellCompDirectiveNoFileComp
	})
	_ = root.RegisterFlagCompletionFunc("workspace", func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return workspaceNames(cmd.Context()), cobra.ShellCompDirectiveNoFileComp
	})
}

// One command's state: whether it prints only data, whether it acts on the
// server as a whole (capi admin) and what it has already said on stderr.
var (
	quiet         bool
	wholeServer   bool
	announced     bool
	warnedVersion bool
	stderr        io.Writer = os.Stderr
)

// Begin is called before every command runs: with -o json or -o yaml,
// nothing but the data is printed (no target line, no version warning).
func Begin(cmd *cobra.Command) {
	announced, warnedVersion, quiet, wholeServer, connected = false, false, false, false, nil
	for p := cmd; p != nil; p = p.Parent() {
		wholeServer = wholeServer || p.Name() == "admin"
	}
	if f := cmd.Flags().Lookup("output"); f != nil {
		switch f.Value.String() {
		case "json", "yaml":
			quiet = true
		}
	}
}

// announce prints, once per command, where a change goes: the server and,
// for what is in a workspace, which one: "→ NAME (address), workspace NAME".
// Reading prints nothing.
func (c *Client) announce(method, path string) {
	if method == "GET" || method == "HEAD" || onlyAsks(path) {
		return
	}
	c.announceTarget(strings.HasPrefix(path, c.ws("")))
}

// onlyAsks reports whether a request only says what would change.
func onlyAsks(path string) bool {
	path, query, _ := strings.Cut(path, "?")
	q, _ := url.ParseQuery(query)
	return strings.HasSuffix(path, "/infra/diff") || q.Get("dryRun") == "1" || q.Get("dry_run") == "1"
}

func (c *Client) announceTarget(inWorkspace bool) {
	if quiet || announced || c.Context == "" {
		return
	}
	announced = true
	where := ""
	if inWorkspace && !wholeServer {
		if name := c.workspaceName(); name != "" {
			where = ", workspace " + name
		}
	}
	fmt.Fprintf(stderr, "→ %s (%s)%s\n", c.Context, c.Server, where)
}

// warnVersion says, once per command, that this capi is older than the
// server it talks to.
func warnVersion(server string) {
	if quiet || warnedVersion || server == "" || !olderThan(Version, server) {
		return
	}
	warnedVersion = true
	fmt.Fprintf(stderr, "Warning: your capi is %s and the server is %s. Run: capi local update\n", Version, server)
}

// olderThan reports whether release version a is older than b; builds that
// are not releases compare as neither.
func olderThan(a, b string) bool {
	return update.Valid(a) && update.Valid(b) && update.Compare(a, b) < 0
}

// --- ctl.yaml -------------------------------------------------------------------

// savedContext is one server login in ctl.yaml.
type savedContext struct {
	Name      string `yaml:"name"`
	Server    string `yaml:"server"`
	Token     string `yaml:"token"`
	Workspace string `yaml:"workspace,omitempty"` // the id of the one in use
	// WorkspaceName is its name when it was chosen, for people to read.
	WorkspaceName string `yaml:"workspace_name,omitempty"`
	Insecure      bool   `yaml:"insecure,omitempty"`
}

func (c savedContext) settings(from string) Settings {
	return Settings{Server: c.Server, Token: c.Token, Workspace: c.Workspace, WorkspaceName: c.WorkspaceName, Insecure: c.Insecure, From: from, Context: c.Name}
}

// localChoice is the workspace in use on this machine's own server, whose
// login is not kept here.
type localChoice struct {
	Workspace     string `yaml:"workspace"`
	WorkspaceName string `yaml:"workspace_name,omitempty"`
}

// ctlFile is ~/.config/capivaraflow/ctl.yaml. Before contexts it held one
// server at the top level (server, token, workspace, insecure): that form is
// read as one context and written in the new form at the next change.
type ctlFile struct {
	Current  string         `yaml:"current,omitempty"`
	Local    *localChoice   `yaml:"local,omitempty"`
	Contexts []savedContext `yaml:"contexts"`

	Server    string `yaml:"server,omitempty"`
	Token     string `yaml:"token,omitempty"`
	Workspace string `yaml:"workspace,omitempty"`
	Insecure  bool   `yaml:"insecure,omitempty"`
}

func (f *ctlFile) find(name string) (savedContext, bool) {
	for _, c := range f.Contexts {
		if c.Name == name {
			return c, true
		}
	}
	return savedContext{}, false
}

// of finds the login saved for a server, the current one first.
func (f *ctlFile) of(server string) (savedContext, bool) {
	if c, ok := f.find(f.Current); ok && sameServer(c.Server, server) {
		return c, true
	}
	for _, c := range f.Contexts {
		if sameServer(c.Server, server) {
			return c, true
		}
	}
	return savedContext{}, false
}

func sameServer(a, b string) bool { return strings.TrimRight(a, "/") == strings.TrimRight(b, "/") }

func (f *ctlFile) names() []string {
	var n []string
	for _, c := range f.Contexts {
		n = append(n, c.Name)
	}
	return n
}

// SettingsFile is where the contexts are kept (readable by their owner only).
func SettingsFile() (string, error) {
	if f := os.Getenv("CAPIVARAFLOW_CTL_CONFIG"); f != "" {
		return f, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "capivaraflow", "ctl.yaml"), nil
}

// readCtlFile reads the saved contexts; a missing file is empty. The older
// single-server form becomes one context named after its host.
func readCtlFile() (ctlFile, string, error) {
	var f ctlFile
	path, err := SettingsFile()
	if err != nil {
		return f, "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, path, nil
	}
	if err != nil {
		return f, path, err
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return f, path, fmt.Errorf("%s: %w", path, err)
	}
	if f.Server != "" || f.Token != "" {
		old := savedContext{Name: contextName(f.Server), Server: f.Server, Token: f.Token, Workspace: f.Workspace, Insecure: f.Insecure}
		if _, taken := f.find(old.Name); !taken {
			f.Contexts = append(f.Contexts, old)
		}
		if f.Current == "" {
			f.Current = old.Name
		}
		f.Server, f.Token, f.Workspace, f.Insecure = "", "", "", false
	}
	return f, path, nil
}

// writeCtlFile saves the contexts with owner-only permissions; with none
// left, the file goes away.
func writeCtlFile(f ctlFile) (string, error) {
	path, err := SettingsFile()
	if err != nil {
		return "", err
	}
	if len(f.Contexts) == 0 && f.Current == "" && f.Local == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}

// contextName is the default name of a context: the server's host[:port].
func contextName(server string) string {
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(server, "https://"), "http://"), "/")
}

// validName reports whether a context may be called name.
func validName(name string) error {
	switch {
	case name == "":
		return errors.New("a context needs a name")
	case name == LocalContext:
		return errors.New(`"local" is the name of this machine's own server; choose another name`)
	case strings.ContainsAny(name, " \t\n/\\"):
		return fmt.Errorf("%q: a context name has no spaces or slashes", name)
	}
	return nil
}

// --- this machine's server ----------------------------------------------------------

// serverFiles are where a capivaraflow server on this machine writes its
// ctl.yaml (ctl_file): with CAPIVARAFLOW_DATA_DIR, the default for a user
// (~/.capivaraflow/data), the ./data of older releases, and root's default. Like kubectl on a k3s node, capi offers it as the
// context "local". Tests replace it.
var serverFiles = func() []string {
	var out []string
	if d := os.Getenv("CAPIVARAFLOW_DATA_DIR"); d != "" {
		out = append(out, filepath.Join(d, "ctl.yaml"))
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		out = append(out, filepath.Join(h, ".capivaraflow", "data", "ctl.yaml"))
	}
	return append(out, filepath.Join("data", "ctl.yaml"), "/opt/capivaraflow/data/ctl.yaml")
}

// localSettings reads this machine's server's ctl.yaml. denied names a file
// that exists but only the server's user may read.
func localSettings() (s Settings, denied string, ok bool) {
	for _, f := range serverFiles() {
		data, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrPermission) && denied == "" {
			denied = f
		}
		if err != nil {
			continue
		}
		var srv Settings
		if yaml.Unmarshal(data, &srv) == nil && srv.Token != "" && srv.Server != "" {
			srv.From, srv.Context = f, LocalContext
			return srv, "", true
		}
	}
	return Settings{}, denied, false
}

// --- choosing the context -----------------------------------------------------------

// Load returns the settings of the context to use: the one named with
// --context, else the current one, else this machine's server ("local").
// CAPIVARAFLOW_SERVER, CAPIVARAFLOW_TOKEN and CAPIVARAFLOW_WORKSPACE override
// it (for CI and scripts; the server alone finds the login saved for it), and
// --workspace overrides them all. A workspace
// asked for by name is left in Settings.asked: only the server knows its id.
func Load() (Settings, error) {
	f, path, err := readCtlFile()
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	var denied string
	name := contextFlag
	if name == "" {
		name = f.Current
	}
	switch {
	case name != "":
		if c, ok := f.find(name); ok {
			s = c.settings(path)
			break
		}
		if name == LocalContext {
			ls, d, ok := localSettings()
			if !ok {
				if d != "" {
					return s, fmt.Errorf(`context "local": this server's %s is readable only by its user: run sudo capi ...`, d)
				}
				return s, errors.New(`context "local": no capivaraflow server on this machine (its data_dir/ctl.yaml was not found)`)
			}
			s = f.chosen(ls)
			break
		}
		if contextFlag != "" {
			return s, fmt.Errorf("no context named %q (%s); see capi status", name, knownNames())
		}
		return s, fmt.Errorf("the current context %q is not saved any more: choose one with capi use NAME (see capi status)", name)
	case os.Getenv("CAPIVARAFLOW_CTL_CONFIG") == "" && os.Getenv("CAPIVARAFLOW_TOKEN") == "":
		// No current context: this machine's server, when there is one.
		s, denied, _ = localSettings()
		s = f.chosen(s)
	}
	token := os.Getenv("CAPIVARAFLOW_TOKEN")
	if v := os.Getenv("CAPIVARAFLOW_SERVER"); v != "" && !sameServer(v, s.Server) {
		// A login belongs to its server: another one gets the login saved for
		// it, or none.
		s = Settings{Server: v}
		if c, ok := f.of(v); ok && token == "" {
			s = c.settings(path)
		} else if token == "" {
			return s, fmt.Errorf("no login is saved for %s: run capi login %s, or set CAPIVARAFLOW_TOKEN too", v, v)
		}
	}
	if token != "" {
		s.Token = token
	}
	if asked := cmp.Or(workspaceFlag, os.Getenv("CAPIVARAFLOW_WORKSPACE")); asked != "" && asked != s.Workspace {
		s.Workspace, s.WorkspaceName, s.asked = "", "", asked
		if workspaceID.MatchString(asked) {
			s.Workspace, s.asked = asked, ""
		}
	}
	if s.Context == "" && s.Server != "" {
		s.Context = contextName(s.Server)
	}
	if s.Server == "" || s.Token == "" {
		switch {
		case denied != "":
			return s, fmt.Errorf("not logged in, and this server's %s is readable only by its user: run capi login URL, or sudo capi ...", denied)
		case len(f.Contexts) > 0:
			return s, fmt.Errorf("no current context: choose one with capi use NAME (%s)", knownNames())
		}
		return s, errors.New("not logged in: run capi login URL (it opens the browser), or set CAPIVARAFLOW_SERVER and CAPIVARAFLOW_TOKEN")
	}
	return s, nil
}

// contextNames are the servers a command may name.
func contextNames() []string {
	f, _, err := readCtlFile()
	if err != nil {
		return nil
	}
	n := f.names()
	if _, _, ok := localSettings(); ok {
		if _, saved := f.find(LocalContext); !saved {
			n = append(n, LocalContext)
		}
	}
	return n
}

func knownNames() string {
	n := contextNames()
	if len(n) == 0 {
		return "none saved: capi login URL"
	}
	return "known: " + strings.Join(n, ", ")
}

// Save keeps s as the context named s.Context (by default the server's
// host[:port]) and makes it the current one.
func Save(s Settings) (string, error) {
	name := s.Context
	if name == "" {
		name = contextName(s.Server)
	}
	f, _, err := readCtlFile()
	if err != nil {
		return "", err
	}
	c := savedContext{Name: name, Server: s.Server, Token: s.Token, Workspace: s.Workspace, WorkspaceName: s.WorkspaceName, Insecure: s.Insecure}
	replaced := false
	for i := range f.Contexts {
		if f.Contexts[i].Name == name {
			f.Contexts[i], replaced = c, true
		}
	}
	if !replaced {
		f.Contexts = append(f.Contexts, c)
	}
	f.Current = name
	return writeCtlFile(f)
}

// contextFor is the name a new login to server gets: the one asked for, the
// name of a saved context of the same server, or its host[:port].
func contextFor(server, asked string) (string, error) {
	if asked != "" {
		return asked, validName(asked)
	}
	f, _, err := readCtlFile()
	if err != nil {
		return "", err
	}
	if c, ok := f.of(server); ok {
		return c.Name, nil
	}
	return contextName(server), nil
}

// contextEntry is a context as capi status lists it.
type contextEntry struct {
	Settings
	Current     bool
	Local       bool
	Environment bool // the environment names it, whatever is saved
}

// environmentDecides reports whether the environment says where commands act.
func environmentDecides() bool {
	return os.Getenv("CAPIVARAFLOW_SERVER") != "" || os.Getenv("CAPIVARAFLOW_TOKEN") != "" || os.Getenv("CAPIVARAFLOW_WORKSPACE") != ""
}

// listContexts returns the saved contexts, by name, this machine's server
// as "local" when it can be read, and the server that the environment
// names, which is the one in use.
func listContexts() ([]contextEntry, error) {
	f, path, err := readCtlFile()
	if err != nil {
		return nil, err
	}
	current := f.Current
	if contextFlag != "" {
		current = contextFlag
	}
	var out []contextEntry
	for _, c := range f.Contexts {
		out = append(out, contextEntry{Settings: c.settings(path), Current: c.Name == current})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Context < out[j].Context })
	if _, saved := f.find(LocalContext); !saved {
		if ls, _, ok := localSettings(); ok {
			cur := current == LocalContext || (current == "" && os.Getenv("CAPIVARAFLOW_CTL_CONFIG") == "")
			out = append(out, contextEntry{Settings: f.chosen(ls), Current: cur, Local: true})
		}
	}
	if environmentDecides() {
		if s, err := Load(); err == nil {
			out = withEnvironment(out, s)
		}
	}
	return out, nil
}

// withEnvironment marks s, where the environment sends the commands, as the
// one in use: a login of the list, or one of its own.
func withEnvironment(list []contextEntry, s Settings) []contextEntry {
	found := false
	for i, e := range list {
		list[i].Current = !found && e.Context == s.Context && e.Server == s.Server
		if list[i].Current {
			list[i].Settings, list[i].Environment, found = s, true, true
		}
	}
	if !found {
		list = append([]contextEntry{{Settings: s, Current: true, Environment: true}}, list...)
	}
	return list
}

// --- questions ---------------------------------------------------------------------

// terminal is where a question is asked: standard input when it is a
// terminal. Tests replace it.
var terminal = func() (io.Reader, bool) {
	return os.Stdin, term.IsTerminal(int(os.Stdin.Fd()))
}

// confirm asks a yes/no question on the terminal. Without a terminal it
// refuses, unless yes is set (--yes).
func confirm(yes bool, question string) error {
	if yes {
		return nil
	}
	in, ok := terminal()
	if !ok {
		return errors.New("there is no terminal to confirm on: add --yes to go ahead")
	}
	fmt.Fprintf(stderr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errors.New("cancelled: nothing was changed")
}
