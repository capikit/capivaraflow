package ctl

import (
	"bufio"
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
	"github.com/spf13/pflag"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"

	"capivaraflow/internal/update"
)

// Contexts: like kubectl manages clusters, capi keeps one saved login per
// server ("context") in ctl.yaml, and one of them is the current one. Every
// command that talks to a server uses the current context, or the one named
// with --context. On a server's own machine its data_dir/ctl.yaml appears as
// the context "local", without any login.

// LocalContext is the name of this machine's own server.
const LocalContext = "local"

// VersionHeader is where a server says its version, on answers to requests
// that are signed in (never to anonymous ones).
const VersionHeader = "X-Capivaraflow-Version"

// Version is this capi's own version (set by the root command).
var Version = "dev"

// contextFlag is the global --context flag.
var contextFlag string

// GlobalFlags adds the flags every command takes: --context.
func GlobalFlags(fs *pflag.FlagSet) {
	fs.StringVar(&contextFlag, "context", "", "the context (saved server login) to use for this command, without switching (see capi status)")
}

// One command's state: whether it prints only data, and what it has already
// said on stderr.
var (
	quiet         bool
	announced     bool
	warnedVersion bool
	stderr        io.Writer = os.Stderr
)

// Begin is called before every command runs: with -o json or -o yaml,
// nothing but the data is printed (no target line, no version warning).
func Begin(cmd *cobra.Command) {
	announced, warnedVersion, quiet = false, false, false
	if f := cmd.Flags().Lookup("output"); f != nil {
		switch f.Value.String() {
		case "json", "yaml":
			quiet = true
		}
	}
}

// announce prints, once per command, which server a change goes to:
// "→ NAME (address)". Reading prints nothing.
func (c *Client) announce(method string) {
	if method == "GET" || method == "HEAD" {
		return
	}
	announceTarget(c.Context, c.Server)
}

func announceTarget(name, server string) {
	if quiet || announced || name == "" {
		return
	}
	announced = true
	fmt.Fprintf(stderr, "→ %s (%s)\n", name, server)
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
	Workspace string `yaml:"workspace,omitempty"`
	Insecure  bool   `yaml:"insecure,omitempty"`
}

func (c savedContext) settings(from string) Settings {
	return Settings{Server: c.Server, Token: c.Token, Workspace: c.Workspace, Insecure: c.Insecure, From: from, Context: c.Name}
}

// ctlFile is ~/.config/capivaraflow/ctl.yaml. Before contexts it held one
// server at the top level (server, token, workspace, insecure): that form is
// read as one context and written in the new form at the next change.
type ctlFile struct {
	Current  string         `yaml:"current,omitempty"`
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
	if len(f.Contexts) == 0 && f.Current == "" {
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
// it (for CI and scripts).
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
			s = ls
			break
		}
		if contextFlag != "" {
			return s, fmt.Errorf("no context named %q (%s); see capi status", name, knownNames(f))
		}
		return s, fmt.Errorf("the current context %q is not saved any more: choose one with capi use NAME (see capi status)", name)
	case os.Getenv("CAPIVARAFLOW_CTL_CONFIG") == "" && os.Getenv("CAPIVARAFLOW_TOKEN") == "":
		// No current context: this machine's server, when there is one.
		s, denied, _ = localSettings()
	}
	if v := os.Getenv("CAPIVARAFLOW_SERVER"); v != "" {
		if v != s.Server {
			s.Context = contextName(v)
		}
		s.Server = v
	}
	if v := os.Getenv("CAPIVARAFLOW_TOKEN"); v != "" {
		s.Token = v
	}
	if v := os.Getenv("CAPIVARAFLOW_WORKSPACE"); v != "" {
		s.Workspace = v
	}
	if s.Context == "" && s.Server != "" {
		s.Context = contextName(s.Server)
	}
	if s.Server == "" || s.Token == "" {
		switch {
		case denied != "":
			return s, fmt.Errorf("not logged in, and this server's %s is readable only by its user: run capi login URL, or sudo capi ...", denied)
		case len(f.Contexts) > 0:
			return s, fmt.Errorf("no current context: choose one with capi use NAME (%s)", knownNames(f))
		}
		return s, errors.New("not logged in: run capi login URL (it opens the browser), or set CAPIVARAFLOW_SERVER and CAPIVARAFLOW_TOKEN")
	}
	return s, nil
}

func knownNames(f ctlFile) string {
	n := f.names()
	if _, _, ok := localSettings(); ok {
		if _, saved := f.find(LocalContext); !saved {
			n = append(n, LocalContext)
		}
	}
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
	c := savedContext{Name: name, Server: s.Server, Token: s.Token, Workspace: s.Workspace, Insecure: s.Insecure}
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
	for _, c := range f.Contexts {
		if strings.TrimRight(c.Server, "/") == strings.TrimRight(server, "/") {
			return c.Name, nil
		}
	}
	return contextName(server), nil
}

// contextEntry is a context as capi status lists it.
type contextEntry struct {
	Settings
	Current bool
	Local   bool
}

// listContexts returns the saved contexts, by name, and this machine's
// server as "local" when it can be read.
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
			out = append(out, contextEntry{Settings: ls, Current: cur, Local: true})
		}
	}
	return out, nil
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
