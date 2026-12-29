package config

import (
	"bytes"
	"capivaraflow/internal/netguard"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

// Key describes one configuration key: the single source of the defaults,
// the generated example file (`capi local config example`) and validation.
type Key struct {
	Name    string   // dotted path, e.g. db.dsn
	Default any      // string, int, bool or []string
	Help    string   // one line, shown as a comment above the key
	Values  []string // allowed values, when the key is an enumeration
	Kind    string   // "duration", "port" or "netlist" (CIDR ranges, addresses, host names) for extra validation
	Secret  bool     // masked by `config show`, never written by `config init`
	NoZero  bool     // 0 and less give the default (Load); `config validate` says so
	Unset   bool     // left out, it follows the other settings: a written file has it as a comment while it holds the default
}

// Sections titles the top-level groups in the generated file, in order.
var sections = []struct{ prefix, title string }{
	{"", "Server"},
	{"tls", "HTTPS. With a certificate and key capivaraflow serves HTTPS itself; behind a reverse proxy leave them empty and set secure_cookies"},
	{"routes", "What comes in from outside: the access log, and the ports containers may publish"},
	{"acme", "Automatic HTTPS for domains: certificates from an ACME CA (Let's Encrypt by default) for the domains with tls auto, served on https_addr"},
	{"db", "Database"},
	{"log", "Logs"},
	{"containers", "Built-in container engine: unused images are removed when the disk holding data_dir/containers fills up; files uploaded into volumes"},
	{"exec", "Workflow executions"},
	{"llm", "AI models from the environment (providers can also be added in Settings, encrypted in the database)"},
	{"mcp", "MCP server for external AI agents (Claude Code, Codex, OpenCode...) at /mcp, authenticated with API keys (made by hand or by MCP sign-in)"},
	{"manifests", "A folder of YAML files (workflows, apps, tables and infrastructure resources) applied automatically when they change"},
	{"backup", "Backups of the whole server (database, users' tables, volumes, certificates, modules) on a schedule; restore with capi local restore"},
	{"legal", "Who runs this server, shown in its terms of use and privacy notice (the pages at /legal/terms and /legal/privacy)"},
	{"roles", "Roles of the server (the assistant's model loop, the workers' computing steps): each runs together with the server or apart, in a process the server starts and looks after"},
	{"outbound", "Outbound connections that workflows, containers, the assistant, providers and connections make (HTTP steps, feeds, models, mail, SSH, databases, Docker hosts). Loopback, link-local (cloud metadata) and multicast addresses are refused unless listed in allow, private ranges unless allow_private is on; see docs/security.md"},
	{"modules", "Official modules (steps for one tool each), downloaded when they are used; the list of them is signed, and nothing that is not in it is installed as official"},
	{"update", "New releases, looked up on GitHub twice a day; an administrator approves each update in Settings, or lets them install at a time of day (update.auto)"},
}

// Keys lists every configuration key with its default.
var Keys = []Key{
	{Name: "address", Default: "127.0.0.1", Help: "address to listen on (0.0.0.0 for every interface)"},
	{Name: "port", Default: "7731", Help: "port to listen on", Kind: "port"},
	{Name: "http_addr", Default: "", Help: "public HTTP listener for the domains, e.g. :80: ACME challenges, redirects to HTTPS and domains with tls off (empty: none; :80 when acme.enabled)"},
	{Name: "https_addr", Default: "", Help: "public HTTPS listener for the domains, e.g. :443 (empty: none; :443 when acme.enabled). Ports below 1024 need CAP_NET_BIND_SERVICE: sudo capi local install --public-ports"},
	{Name: "public_host", Default: "", Help: "capivaraflow's own domain on the public listeners (gets a certificate like the others); empty keeps capivaraflow's pages off them"},
	{Name: "data_dir", Default: "", Help: "database (SQLite), files, images and containers; empty: /opt/capivaraflow/data for root, ~/.capivaraflow/data for anyone else"},
	{Name: "master_key_file", Default: "", Help: "file holding the master key; the key itself never goes in this file (or set CAPIVARAFLOW_MASTER_KEY)"},
	{Name: "workers", Default: 8, NoZero: true, Help: "how many runs of workflows go on at the same time; the others wait their turn. A run that waits for a time, a call or an approval does not count"},
	{Name: "secure_cookies", Default: false, Unset: true, Help: "mark session cookies Secure (and send HSTS). Left out, capivaraflow does it by itself when it serves HTTPS and for requests to public_host; true does it for every address (behind an HTTPS proxy), false never (public_host served over plain HTTP)"},
	{Name: "auto_migrate", Default: true, Help: "apply database migrations on start"},
	{Name: "paused", Default: false, Help: "start nothing by itself: no schedules, no runs that waited their turn, no containers, no automatic backups or updates, no new certificates, and the name of Domain and HTTPS is not pointed here. To look at a copy of a server (a restored backup) that must not do its work a second time; what a person or a call starts still runs"},
	{Name: "docker_host", Default: "unix:///var/run/docker.sock", Help: "Docker daemon address, used when container_engine is docker (or auto without the built-in engine)"},
	{Name: "container_engine", Default: "auto", Help: "engine for capivaraflow's own containers; auto uses the built-in one when the kernel allows it", Values: []string{"auto", "builtin", "docker", "off"}},
	{Name: "allowed_env", Default: []string{}, Help: "host environment variables workflows may read as $env"},

	{Name: "roles.assistant", Default: "together", Values: []string{"together", "process"}, Help: "where the assistant's model loop runs: together (inside the server) or process (a process of its own that the server starts and restarts; a turn it cannot take runs in the server)"},
	{Name: "roles.worker", Default: "process", Values: []string{"together", "process"}, Help: "where the steps of workflows that only compute run (shaping data, JavaScript code, HTTP calls to outside addresses): together (inside the server) or process (a process of its own that the server starts and restarts, so a script that eats memory does not take the server down); every other step, and all of them when that process is away, runs in the server"},
	{Name: "roles.worker_memory_mb", Default: 1024, Help: "the most memory the process of roles.worker may take, in MB (0: no limit); past it that process ends and is started again, and the steps it was running fail. Linux only"},
	{Name: "ctl_file", Default: true, Help: "write data_dir/ctl.yaml, an administrator's API key that capi uses on this machine without signing in; false removes nothing, revoke the key in Settings"},
	{Name: "manifests.dir", Default: "", Help: "folder whose YAML files are applied when they change (empty: data_dir/manifests; off turns it off); files in a subfolder go to the workspace of that name"},
	{Name: "backup.schedule", Default: "0 3 * * *", Help: "when to make a backup (cron: minute hour day month weekday, server time); empty turns scheduled backups off. Only what a new server starts with: Settings > Server > Backups or capi admin backup settings change it afterwards"},
	{Name: "backup.keep", Default: 7, NoZero: true, Help: "backups kept; older ones are deleted after each new one (a new server's starting value, as backup.schedule)"},
	{Name: "backup.dir", Default: "", Help: "folder for backups (empty: data_dir/backups); another disk is safer"},
	{Name: "backup.volumes", Default: true, Help: "include the files of named volumes (what containers and jobs keep there)"},
	{Name: "backup.images", Default: true, Help: "include the images built on this server that a container or a job uses: no registry has them. Off makes smaller backups; after a restore on another server those images have to be built again"},

	{Name: "tls.cert_file", Default: "", Help: "PEM certificate (full chain)"},
	{Name: "tls.key_file", Default: "", Help: "PEM private key"},

	{Name: "routes.access_log_days", Default: 14, NoZero: true, Help: "days the access log (every request that came in through a domain or a published port) is kept"},
	{Name: "routes.own_port", Default: "auto", Values: []string{"auto", "always", "never"}, Help: "whether domains also answer on capivaraflow's own port (address:port, the management port). auto: only when no public listener (http_addr, https_addr) is set, so a server with public ports keeps its own port for the panel alone; the panel always answers there at the machine's own addresses, whatever the domains"},
	{Name: "routes.tcp_ports", Default: "30000-30999", Help: "server ports containers may publish (a range like 30000-30999; empty: none). A firewall may still need to let them in"},
	{Name: "routes.tcp_host", Default: "", Help: "address the published ports listen on (empty: every address; 127.0.0.1: this machine only)"},

	{Name: "acme.enabled", Default: false, Help: "request certificates automatically; turning it on accepts the CA's subscriber agreement"},
	{Name: "acme.email", Default: "", Help: "contact for the CA account (expiry and policy notices), optional"},
	{Name: "acme.directory", Default: "https://acme-v02.api.letsencrypt.org/directory", Help: "ACME directory; try https://acme-staging-v02.api.letsencrypt.org/directory first (untrusted certificates, high rate limits)"},

	{Name: "db.driver", Default: "sqlite", Help: "database engine", Values: []string{"sqlite", "postgres", "mysql"}},
	{Name: "db.dsn", Default: "", Help: "connection string; empty uses data_dir/capivaraflow.db. postgres://user:pass@host:5432/capivaraflow or user:pass@tcp(host:3306)/capivaraflow?parseTime=true", Secret: true},

	{Name: "log.format", Default: "text", Help: "log format", Values: []string{"text", "json"}},
	{Name: "log.level", Default: "info", Help: "lowest level logged", Values: []string{"debug", "info", "warn", "error"}},

	{Name: "containers.image_gc_high", Default: 85, Help: "disk use (percent) at which unused images are removed, least recently used first; 0 turns it off"},
	{Name: "containers.image_gc_low", Default: 80, Help: "disk use (percent) the removal brings it below"},
	{Name: "containers.image_gc_interval", Default: "5m", Help: "how often the disk is checked (it is also checked before each image download)", Kind: "duration"},

	{Name: "containers.default_memory_mb", Default: "auto", Kind: "memory", Help: "memory a container may use when it sets no limit of its own (memoryMb), so one that leaks cannot take the server down with it: auto (the machine's memory less a reserve for the server: 15%, at least 512 MB), off, or a number of megabytes. Built-in engine only"},
	{Name: "containers.volume_upload_max_mb", Default: 512, Help: "largest file one upload may write into a volume (API, capi volume cp, the Infrastructure page), in MB"},
	{Name: "containers.build_context_max_mb", Default: 1024, Help: "largest build context an image build may upload (capi infra image build), and the most its files may add up to once unpacked, in MB"},

	{Name: "exec.timeout", Default: "30m", NoZero: true, Help: "longest a workflow execution may run", Kind: "duration"},
	{Name: "exec.retention_days", Default: 30, NoZero: true, Help: "days execution history is kept"},
	{Name: "exec.drain_timeout", Default: "10m", Help: "when the server is asked to stop (a restart, an update): how long it waits for running executions and assistant answers to finish before cutting them; 0 stops at once", Kind: "duration"},

	{Name: "llm.default_model", Default: "", Help: "model the assistant uses when none is chosen, e.g. claude-sonnet-5-5"},
	{Name: "llm.anthropic_api_key", Default: "", Help: "or ANTHROPIC_API_KEY; prefer the environment file for keys", Secret: true},
	{Name: "llm.openai_api_key", Default: "", Help: "or OPENAI_API_KEY", Secret: true},
	{Name: "llm.openai_base_url", Default: "https://api.openai.com/v1", Help: "any OpenAI-compatible endpoint"},
	{Name: "llm.ollama_base_url", Default: "", Help: "e.g. http://localhost:11434 (loopback must then be in outbound.allow, e.g. [127.0.0.1/32])"},
	{Name: "llm.room_parallel", Default: 2, Help: "agent rooms: how many agents on hosted APIs (Anthropic, OpenAI, NVIDIA) answer at once in a round; agents on local servers and CLI tools always answer one at a time"},
	{Name: "llm.nvidia_api_key", Default: "", Help: "or NVIDIA_API_KEY (build.nvidia.com)", Secret: true},

	{Name: "mcp.enabled", Default: true, Help: "serve the MCP endpoint and MCP sign-in; each agent needs an API key with the mcp scope, made in Settings or by signing in through the browser"},
	{Name: "trusted_proxies", Default: []string{}, Help: "addresses or CIDR ranges of reverse proxies in front of capivaraflow whose X-Forwarded-For is believed; everyone else's is ignored. A proxy on this machine counts only when listed (127.0.0.1, ::1)"},
	{Name: "legal.operator", Default: "", Help: "the person or company that runs this server and answers for its users' data"},
	{Name: "legal.contact", Default: "", Help: "where users write about their data or the terms: an e-mail address or a page"},
	{Name: "mcp.allowed_origins", Default: []string{}, Help: "browser origins allowed to call /mcp (empty: none; agents send no Origin)"},

	{Name: "outbound.allow_private", Default: false, Help: "let outbound connections reach private ranges (10/8, 172.16/12, 192.168/16, fc00::/7, 100.64/10): servers on the LAN"},
	{Name: "outbound.allow", Default: []string{}, Help: "CIDR ranges, addresses or host names always allowed, even loopback, e.g. [127.0.0.1/32] for a model server on this machine or [192.168.1.20] for a LAN Jenkins", Kind: "netlist"},

	{Name: "modules.source", Default: "https://github.com/capikit/capivaraflow/releases/download/modules", Help: "where official modules are downloaded from: an https address, or the full path of a folder of this server with the same files (a server without internet). Empty: this server has no official modules"},
	{Name: "modules.public_key", Default: "", Help: "the minisign public key the list of modules must be signed with, for a source of your own. Empty: capivaraflow's, which comes in the binary"},

	{Name: "update.check", Default: true, Help: "look up new releases"},
	{Name: "update.repository", Default: "capikit/capivaraflow", Help: "GitHub repository releases come from"},
	{Name: "update.public_key", Default: "", Help: "the minisign public key releases must be signed with, when update.repository is not the official one (whose key comes in the binary). Empty: that repository's releases are not signed"},
	{Name: "update.request_file", Default: "", Help: "set by the installer: where the app asks the root updater for a version"},
	{Name: "update.api_url", Default: "https://api.github.com", Help: "a mirror or GitHub Enterprise serving the same paths can stand in"},
	{Name: "update.download_url", Default: "https://github.com", Help: "where release files are downloaded from"},
	{Name: "update.auto", Default: "notify", Help: "notify: say a new release exists and let an administrator install it; auto: install it on update.auto_schedule, or every day at update.auto_at (needs the server installed as a service). What is chosen in Settings > Server > Updates or through the API wins over this"},
	{Name: "update.auto_schedule", Default: "", Help: "when update.auto installs a new release: a cron line of 5 fields, server-local (for example \"0 4 * * 1-5\" is weekdays at 04:00). Empty: every day at update.auto_at"},
	{Name: "update.auto_at", Default: "04:00", Help: "time of day (HH:MM, server-local) when update.auto installs a new release, while update.auto_schedule is empty"},
}

// freeformKeys may hold anything (validated where they are used).
var freeformKeys = map[string]bool{"code_runtimes": true}

// KeyByName finds a key.
func KeyByName(name string) (Key, bool) {
	for _, k := range Keys {
		if k.Name == name {
			return k, true
		}
	}
	return Key{}, false
}

// EnvName is the environment variable of a key (db.dsn -> CAPIVARAFLOW_DB_DSN).
func EnvName(key string) string {
	return "CAPIVARAFLOW_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

func section(name string) string {
	if i := strings.IndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	return ""
}

func yamlScalar(v any) string {
	switch t := v.(type) {
	case []string:
		if len(t) == 0 {
			return "[]"
		}
		return "[" + strings.Join(quoteAll(t), ", ") + "]"
	case []any:
		s := make([]string, len(t))
		for i, x := range t {
			s[i] = fmt.Sprint(x)
		}
		return yamlScalar(s)
	case string:
		b, _ := yaml.Marshal(t)
		out := strings.TrimSpace(string(b))
		if t == "" {
			return `""`
		}
		// Quote values YAML would read as another type (port numbers, booleans).
		if _, err := strconv.ParseFloat(t, 64); err == nil {
			return strconv.Quote(t)
		}
		return out
	default:
		return fmt.Sprint(t)
	}
}

func quoteAll(s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = yamlScalar(x)
	}
	return out
}

// Template renders a commented configuration file. value gives each key's
// value (defaults for the example, effective values for `config init`);
// secret keys are always written empty.
func Template(value func(Key) any) []byte {
	var b bytes.Buffer
	b.WriteString(`# capivaraflow configuration (generated by "capi local config example").
#
# Every key can also be an environment variable: CAPIVARAFLOW_ + the key in upper
# case with "." as "_" (db.dsn -> CAPIVARAFLOW_DB_DSN). Precedence: flags >
# environment > this file > defaults. Check it with "capi local config validate"
# and see what is in effect with "capi local config show".
#
# Keep secrets (API keys, database passwords) out of this file: put them in the
# environment file (/opt/capivaraflow/capivaraflow.env when installed as a service).
# The master key is never read from here.
`)
	for _, s := range sections {
		b.WriteString("\n# " + s.title + "\n")
		indent := ""
		if s.prefix != "" {
			b.WriteString(s.prefix + ":\n")
			indent = "  "
		}
		for _, k := range Keys {
			if section(k.Name) != s.prefix {
				continue
			}
			name := strings.TrimPrefix(k.Name, s.prefix+".")
			if s.prefix == "" {
				name = k.Name
			}
			help := k.Help
			if len(k.Values) > 0 {
				help += ": " + strings.Join(k.Values, " | ")
			}
			v := value(k)
			if k.Secret {
				v = ""
			}
			comment := ""
			if k.Unset && v == k.Default {
				comment = "# "
			}
			fmt.Fprintf(&b, "%s# %s\n%s%s%s: %s\n", indent, help, indent, comment, name, yamlScalar(v))
		}
	}
	b.WriteString(`
# Extra languages for the Code step, each run in a container image:
# code_runtimes:
#   - id: ruby
#     label: Ruby
#     image: docker.io/library/ruby:3-alpine
#     file: main.rb
#     cmd: ["ruby", "{file}"]
`)
	return b.Bytes()
}

// Example is the configuration file with every default.
func Example() []byte { return Template(func(k Key) any { return k.Default }) }

// Effective returns the value of every key in v, with secrets masked.
func Effective(v *viper.Viper) map[string]any {
	out := map[string]any{}
	for _, k := range Keys {
		val := v.Get(k.Name)
		if k.Secret && fmt.Sprint(val) != "" {
			val = "********"
		}
		out[k.Name] = val
	}
	return out
}

// Nested turns dotted keys into nested maps, for YAML and JSON output.
func Nested(flat map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range flat {
		parts := strings.Split(k, ".")
		m := out
		for _, p := range parts[:len(parts)-1] {
			sub, ok := m[p].(map[string]any)
			if !ok {
				sub = map[string]any{}
				m[p] = sub
			}
			m = sub
		}
		m[parts[len(parts)-1]] = v
	}
	return out
}

// Problem is one finding of Validate.
type Problem struct {
	Line    int
	Key     string
	Message string
	Warning bool // unknown keys are warnings: the file still loads
}

func (p Problem) String() string {
	loc := p.Key
	if p.Line > 0 {
		loc = fmt.Sprintf("line %d: %s", p.Line, p.Key)
	}
	return loc + ": " + p.Message
}

// Validate checks a YAML configuration file: syntax, names written twice,
// unknown keys (with a suggestion), types and allowed values.
func Validate(data []byte) []Problem {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return []Problem{{Key: "file", Message: err.Error()}}
	}
	if len(root.Content) == 0 {
		return nil
	}
	probs := repeated(root.Content[0], "")
	if len(probs) == 0 {
		// Anything else the server could not read when it starts.
		var all any
		if err := root.Decode(&all); err != nil {
			return []Problem{{Key: "file", Message: err.Error()}}
		}
	}
	var walk func(n *yaml.Node, prefix string)
	walk = func(n *yaml.Node, prefix string) {
		if n.Kind != yaml.MappingNode {
			probs = append(probs, Problem{Line: n.Line, Key: strings.TrimSuffix(prefix, "."), Message: "expected a mapping of keys"})
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			kn, vn := n.Content[i], n.Content[i+1]
			name := prefix + kn.Value
			if freeformKeys[name] {
				continue
			}
			if isSection(name) {
				if vn.Kind == yaml.MappingNode || (vn.Kind == yaml.ScalarNode && vn.Tag == "!!null") {
					if vn.Kind == yaml.MappingNode {
						walk(vn, name+".")
					}
					continue
				}
			}
			k, ok := KeyByName(name)
			if !ok {
				msg := "unknown key"
				if s := suggest(name, func(k Key) string { return k.Name }); s != "" {
					msg += fmt.Sprintf("; did you mean %q?", s)
				}
				probs = append(probs, Problem{Line: kn.Line, Key: name, Message: msg, Warning: true})
				continue
			}
			if msg, warning := checkValue(k, vn); msg != "" {
				probs = append(probs, Problem{Line: vn.Line, Key: name, Message: msg, Warning: warning})
			}
		}
	}
	walk(root.Content[0], "")
	if host, cookies := value(root.Content[0], "public_host"), value(root.Content[0], "secure_cookies"); host != nil && host.Value != "" && cookies != nil && strings.EqualFold(cookies.Value, "false") {
		probs = append(probs, Problem{Line: cookies.Line, Key: "secure_cookies", Warning: true,
			Message: "false keeps the cookies of " + host.Value + " from being marked Secure: take this line out, unless that address is served over plain HTTP"})
	}
	sort.SliceStable(probs, func(i, j int) bool { return probs[i].Line < probs[j].Line })
	return probs
}

// value is what a name of the first level is set to, nil when it is not there.
func value(n *yaml.Node, name string) *yaml.Node {
	for i := 0; n.Kind == yaml.MappingNode && i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1]
		}
	}
	return nil
}

// repeated finds the names written more than once in the same place: the
// server does not start with such a file, as either value could be meant.
func repeated(n *yaml.Node, prefix string) []Problem {
	var probs []Problem
	if n.Kind != yaml.MappingNode {
		for _, c := range n.Content {
			probs = append(probs, repeated(c, prefix)...)
		}
		return probs
	}
	first := map[string]int{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		name := prefix + k.Value
		if line, twice := first[k.Value]; twice {
			probs = append(probs, Problem{Line: k.Line, Key: name, Message: fmt.Sprintf("already on line %d: keep one of them", line)})
		} else {
			first[k.Value] = k.Line
		}
		probs = append(probs, repeated(n.Content[i+1], name+".")...)
	}
	return probs
}

func isSection(name string) bool {
	for _, s := range sections {
		if s.prefix != "" && s.prefix == name {
			return true
		}
	}
	return false
}

// checkValue says what is wrong with the value of a key, "" when nothing is;
// with warning, the server starts all the same.
func checkValue(k Key, n *yaml.Node) (msg string, warning bool) {
	if msg := wrongValue(k, n); msg != "" {
		return msg, false
	}
	if k.NoZero && zero(n.Value) {
		return fmt.Sprintf("%s means the default, %v", n.Value, k.Default), true
	}
	return "", false
}

// zero reports whether v is a number or a duration of 0 or less.
func zero(v string) bool {
	if n, err := strconv.Atoi(v); err == nil {
		return n <= 0
	}
	d, err := time.ParseDuration(v)
	return err == nil && d <= 0
}

func wrongValue(k Key, n *yaml.Node) string {
	if _, isList := k.Default.([]string); isList {
		if n.Kind == yaml.SequenceNode || (n.Kind == yaml.ScalarNode && n.Tag != "!!map") {
			if k.Kind == "netlist" {
				var items []string
				if n.Kind == yaml.SequenceNode {
					for _, c := range n.Content {
						items = append(items, c.Value)
					}
				} else {
					items = strings.Split(n.Value, ",")
				}
				if err := netguard.Validate(items); err != nil {
					return err.Error()
				}
			}
			return ""
		}
		return "expected a list"
	}
	if n.Kind != yaml.ScalarNode {
		return "expected a single value"
	}
	v := n.Value
	switch k.Default.(type) {
	case bool:
		if _, err := strconv.ParseBool(v); err != nil {
			return fmt.Sprintf("expected true or false, got %q", v)
		}
	case int:
		if _, err := strconv.Atoi(v); err != nil {
			return fmt.Sprintf("expected a whole number, got %q", v)
		}
	}
	switch k.Kind {
	case "duration":
		if _, err := time.ParseDuration(v); err != nil {
			return fmt.Sprintf("expected a duration such as 30m or 2h, got %q", v)
		}
	case "port":
		if p, err := strconv.Atoi(v); err != nil || p < 1 || p > 65535 {
			return fmt.Sprintf("expected a port between 1 and 65535, got %q", v)
		}
	case "memory":
		// The same reading the server does at start (container.DefaultMemory).
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "auto", "off", "none":
		default:
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err != nil || n < 0 {
				return fmt.Sprintf("expected auto, off or a number of megabytes, got %q", v)
			}
		}
	}
	if len(k.Values) > 0 {
		for _, a := range k.Values {
			if strings.EqualFold(a, v) {
				return ""
			}
		}
		return fmt.Sprintf("must be one of %s, got %q", strings.Join(k.Values, ", "), v)
	}
	return ""
}

// suggest finds the closest known key, for typos; written gives a key as it is
// written where name was found.
func suggest(name string, written func(Key) string) string {
	best, bestD := "", 4
	for _, k := range Keys {
		if d := distance(name, written(k)); d < bestD {
			best, bestD = k.Name, d
		}
	}
	return best
}

func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(b)]
}
