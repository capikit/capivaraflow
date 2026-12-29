package resource

import (
	"reflect"
	"slices"
	"sort"
	"strings"
)

// Kind describes one kind of resource: its fields and what can be done to
// it. Every interface is built from this list.
type Kind struct {
	Name  string `json:"name"`  // container
	Title string `json:"title"` // Container
	Help  string `json:"help"`
	// Verbs are the common verbs the kind takes (list and show always).
	Create bool `json:"create"`
	Edit   bool `json:"edit"`
	Delete bool `json:"delete"`
	// ImageNames: the name is an image reference (nginx:1.27-alpine,
	// ghcr.io/me/app:2), not a plain name.
	ImageNames bool `json:"imageNames,omitempty"`
	// DomainNames: the name is a domain (example.com).
	DomainNames bool `json:"domainNames,omitempty"`
	// Declarable: a workflow step can declare it (infra.<kind>).
	Declarable bool `json:"declarable,omitempty"`
	// Fields are the spec's fields, in the order forms and files show them.
	Fields  []Field  `json:"fields"`
	Actions []Action `json:"actions,omitempty"`
	// spec is the Go type of the spec.
	spec reflect.Type
}

// Field is one field of a spec.
type Field struct {
	Name string `json:"name"`
	// Label is the field's name in forms (set from labels).
	Label string `json:"label,omitempty"`
	// Type: string, int, number, bool, strings (a list of text), map (text
	// to text), target (what a domain leads to: a name, or a map), or object
	// (anything else: a file says it best).
	Type string   `json:"type"`
	Help string   `json:"help"`
	Enum []string `json:"enum,omitempty"`
	// Required fields must be set when the resource is created.
	Required bool `json:"required,omitempty"`
	// WriteOnly fields are never shown back (a secret's data).
	WriteOnly bool `json:"writeOnly,omitempty"`
	// Whole fields are replaced by a change, never merged key by key (where
	// a domain leads).
	Whole bool `json:"whole,omitempty"`
	// Instead names the field this one takes the place of: they are never
	// both set, and writing one empties the other.
	Instead string `json:"instead,omitempty"`
	// Section groups a form's fields: general, run, storage, network,
	// health, limits, rollout or runs.
	Section string `json:"section,omitempty"`
	// Default is what a field left out stands for, when that is not
	// nothing: a switch that is on shows on.
	Default any `json:"default,omitempty"`
	// Flag names the field on the command line, when its own name is one
	// every command has (--context); see FlagName.
	Flag string `json:"flag,omitempty"`
	// Text says what a plain text given for an object stands for: a health
	// check is also just its path.
	Text string `json:"text,omitempty"`
	// Keys are what the text of the field is made of, when it is a file of
	// its own (a build's recipe).
	Keys []Field `json:"keys,omitempty"`
}

// sections places the fields of containers and jobs in a form;
// every other field is in general.
var sections = map[string]string{
	"command": "run", "env": "run", "files": "run", "entrypoint": "run", "user": "run", "workDir": "run",
	"readOnly": "storage", "tmpfs": "storage", "dns": "network", "hosts": "network", "helpers": "helpers",
	"volumes":  "storage",
	"diskMb":   "storage",
	"login":    "network",
	"network":  "network",
	"publish":  "network",
	"health":   "health",
	"memoryMb": "limits", "cpus": "limits", "stopSignal": "limits", "stopTimeoutSec": "limits",
	"logMaxSizeMb": "limits", "logMaxFiles": "limits",
	"strategy": "rollout", "progressDeadlineSec": "rollout", "autoRollback": "rollout", "sleepAfterMin": "limits",
	"timeoutSec": "runs", "retries": "runs", "concurrency": "runs", "historyLimit": "runs",
}

// labels name fields and arguments in forms.
var labels = map[string]string{
	"template": "Template", "with": "Uses", "diskMb": "Disk (MB)", "login": "How to open it",
	"image": "Image", "registry": "Registry login", "command": "Command", "env": "Environment variables",
	"files": "Files", "publish": "Published port", "volumes": "Volumes", "network": "Network", "memoryMb": "Memory (MB)", "cpus": "CPUs",
	"stopSignal": "Stop signal", "stopTimeoutSec": "Time to stop (s)", "logMaxSizeMb": "Log size (MB)",
	"logMaxFiles": "Log files kept", "ports": "Ports", "health": "Health checks", "restart": "Restart",
	"stopped": "Stopped", "copies": "Copies", "entrypoint": "Entrypoint", "user": "User", "workDir": "Working folder",
	"readOnly": "Read-only files", "tmpfs": "Folders in memory", "dns": "Name servers", "hosts": "More hosts", "helpers": "Helpers", "strategy": "Update strategy",
	"progressDeadlineSec": "Update deadline (s)", "sleepAfterMin": "Sleep when idle (min)", "autoRollback": "Go back when an update fails",
	"selector": "Comes with", "match": "Reaches labels", "host": "Domain", "path": "Path", "since": "Since", "status": "Answer", "limit": "How many", "workflow": "Workflow", "signal": "Signal", "to": "Goes to", "redirect": "Redirect to", "stripPath": "Remove the path", "protocol": "Protocol", "listenPort": "Server port",
	"tls": "HTTPS", "schedule": "Schedule", "paused": "Paused", "timeoutSec": "Time limit (s)",
	"retries": "Retries", "concurrency": "When a run is still going", "historyLimit": "Runs kept",
	"sizeMb": "Size limit (MB)", "data": "Keys and values", "generate": "Generated keys", "dockerfile": "Dockerfile", "recipe": "Recipe",
	"context": "Build folder", "args": "Build arguments",
	// arguments of actions
	"all": "All", "as": "New name", "body": "Body", "content": "Content", "encoding": "Encoding", "follow": "Follow",
	"method": "Method", "noCache": "Without cache", "copy": "Copy", "port": "Port", "recursive": "With what is inside",
	"revision": "Version", "run": "Run", "tail": "Last lines",
}

func labelled(fs []Field) []Field {
	out := make([]Field, len(fs))
	for i, f := range fs {
		if f.Label == "" {
			f.Label = labels[f.Name]
		}
		out[i] = f
	}
	return out
}

// declarable are the kinds a workflow step can declare (see infra's
// managed.go): they all take attach and detach.
var declarable = []string{"container", "service", "domain", "job", "volume", "secret", "config", "network"}

// ownerActions hand a resource to a workflow and take it back.
var ownerActions = []Action{
	{Name: "attach", Mode: ModeCall, Write: true, Help: "hand it to a workflow: the workflow's draft gets a step that declares it, and from then on it changes only through that workflow",
		Args: []Field{{Name: "workflow", Type: "string", Required: true, Help: "the workflow's name or id"}}},
	{Name: "detach", Mode: ModeCall, Write: true, Help: "take it back from its workflow: it keeps running, changed by hand from now on, and its step leaves the workflow's draft"},
}

func init() {
	for _, k := range kinds {
		if slices.Contains(declarable, k.Name) {
			k.Declarable = true
			k.Actions = append(k.Actions, ownerActions...)
		}
		for i := range k.Actions {
			k.Actions[i].Args = labelled(k.Actions[i].Args)
		}
		fields := make([]Field, len(k.Fields))
		for i, f := range labelled(k.Fields) {
			f.Section = "general"
			// Only kinds that run containers have more than one section.
			if s, ok := sections[f.Name]; ok && (k.Name == "container" || k.Name == "job") {
				f.Section = s
			}
			fields[i] = f
		}
		k.Fields = fields
	}
}

// Action is something done to a resource that is not a change of its
// fields.
type Action struct {
	Name string `json:"name"`
	Help string `json:"help"`
	// Mode says how it is reached: call (POST, an answer in JSON), stream
	// (GET, lines as they come), tunnel (a connection to a port) or
	// terminal (an interactive shell).
	Mode string  `json:"mode"`
	Args []Field `json:"args,omitempty"`
	// Write actions change something and need edit rights.
	Write bool `json:"write,omitempty"`
	// Scope is ScopeKind for an action on the kind as a whole (no name).
	Scope string `json:"scope,omitempty"`
}

// Loses reports whether what the action takes away cannot be put back: files
// of a volume, images. A person allows it first, whoever does it for them.
func (a Action) Loses() bool { return a.Write && (a.Name == "remove" || a.Name == "prune") }

// ScopeKind marks an action done to a kind, not to one resource.
const ScopeKind = "kind"

// Action modes.
const (
	ModeCall     = "call"
	ModeStream   = "stream"
	ModeTunnel   = "tunnel"
	ModeTerminal = "terminal"
)

// FieldNames lists the kind's spec fields.
func (k Kind) FieldNames() []string {
	out := make([]string, len(k.Fields))
	for i, f := range k.Fields {
		out[i] = f.Name
	}
	return out
}

// Field finds a field by name.
func (k Kind) Field(name string) (Field, bool) {
	for _, f := range k.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Action finds an action by name.
func (k Kind) Action(name string) (Action, bool) {
	for _, a := range k.Actions {
		if a.Name == name {
			return a, true
		}
	}
	return Action{}, false
}

// NewSpec returns a pointer to an empty spec of the kind.
func (k Kind) NewSpec() any { return reflect.New(k.spec).Interface() }

// Common fields of a container.
var containerFields = []Field{
	{Name: "image", Type: "string", Help: "the image to run (nginx:1.27-alpine, or one built here)", Required: true},
	{Name: "registry", Type: "string", Help: "the registry connection to pull the image with (default: the workspace's for that registry)"},
	{Name: "command", Type: "strings", Help: "the command, replacing the image's"},
	{Name: "env", Type: "map", Help: "variables: NAME=value, or a key of a secret or config ({secret: db, key: password})"},
	{Name: "files", Type: "object", Help: "files written before it starts: {path, content} or {path, secret|config, key}"},
	{Name: "volumes", Type: "strings", Help: "folders kept when it is replaced: name:/path, name:/path:ro, or only /path (or {path, sizeMb}) for a volume of its own"},
	{Name: "network", Type: "string", Help: "the network: default, a network's name, or none"},
	{Name: "memoryMb", Type: "int", Help: "memory limit in MB"},
	{Name: "cpus", Type: "number", Help: "CPU limit (0.5 is half a core)"},
	{Name: "stopSignal", Type: "string", Help: "signal sent first to stop it (SIGTERM)"},
	{Name: "stopTimeoutSec", Type: "int", Help: "seconds it gets to stop before it is killed"},
	{Name: "logMaxSizeMb", Type: "int", Help: "rotate its log at this size"},
	{Name: "logMaxFiles", Type: "int", Help: "how many rotated logs to keep"},
	{Name: "entrypoint", Type: "strings", Help: "the program, replacing the image's; command then gives its arguments"},
	{Name: "user", Type: "string", Help: "the user it runs as (1000, 1000:1000 or a name of the image)"},
	{Name: "workDir", Type: "string", Help: "the folder it starts in (/app)"},
	{Name: "readOnly", Type: "bool", Help: "its own files cannot be written; volumes and tmpfs can"},
	{Name: "tmpfs", Type: "object", Help: "folders in memory, empty at every start: [{target: /tmp, sizeMb: 64}]"},
	{Name: "dns", Type: "strings", Help: "name servers to ask instead of the workspace's (1.1.1.1); names of other containers are then not answered"},
	{Name: "hosts", Type: "map", Help: "more names and their addresses: db.local=10.0.0.5"},
	{Name: "helpers", Type: "object", Help: "more containers beside it, reached on localhost: [{name, image, command, env, volumes, once}]; once: runs to the end before the main container (prepares data), otherwise beside it (its end ends the copy)"},
}

// jobFields are those of a container, but a job makes no volumes of its own.
var jobFields = instead(containerFields, Field{Name: "volumes", Type: "strings",
	Help: "volumes with the files a run needs or leaves, made before (capi volume create data): data:/path, or data:/path:ro to only read"})

// instead is a list of fields with one of them written differently.
func instead(list []Field, f Field) []Field {
	out := append([]Field{}, list...)
	for i := range out {
		if out[i].Name == f.Name {
			out[i] = f
		}
	}
	return out
}

func pick(list []Action, names ...string) []Action {
	var out []Action
	for _, n := range names {
		for _, a := range list {
			if a.Name == n {
				out = append(out, a)
			}
		}
	}
	return out
}

func with(base []Field, extra ...Field) []Field {
	out := append([]Field{}, base...)
	return append(out, extra...)
}

// accessArgs filter a route's access log.
var accessArgs = []Field{
	{Name: "since", Type: "string", Help: "how far back: 15m, 1h, 7d (default: all that is kept)"},
	{Name: "status", Type: "string", Help: "only these answers: a class (5xx, 4xx) or a code (404)"},
	{Name: "path", Type: "string", Help: "only paths that start with this"},
	{Name: "limit", Type: "int", Help: "how many requests (default 100, at most 1000)"},
}

var containerActions = []Action{
	{Name: "logs", Mode: ModeStream, Help: "show its output (follow to keep watching)", Args: []Field{
		{Name: "follow", Type: "bool", Help: "keep printing new lines"},
		{Name: "tail", Type: "int", Help: "how many of the last lines (default 200)"},
		{Name: "copy", Type: "string", Help: "only this copy"},
	}},
	{Name: "exec", Mode: ModeCall, Write: true, Help: "run a command in it and show the output", Args: []Field{
		{Name: "command", Type: "strings", Help: "the command", Required: true},
		{Name: "copy", Type: "string", Help: "in this copy (default: the first ready one)"},
	}},
	{Name: "shell", Mode: ModeTerminal, Write: true, Help: "open a terminal in it", Args: []Field{
		{Name: "copy", Type: "string", Help: "in this copy (default: the first ready one)"},
	}},
	{Name: "restart", Mode: ModeCall, Write: true, Help: "replace its copies with new ones"},
	{Name: "stop", Mode: ModeCall, Write: true, Help: "turn it off: it uses no memory or processor and nobody reaches it; its volumes stay, and start turns it on again"},
	{Name: "start", Mode: ModeCall, Write: true, Help: "turn it on again, as it was"},
	{Name: "pause", Mode: ModeCall, Write: true, Help: "freeze its copies: every process stops where it is until resume (checks wait meanwhile)", Args: []Field{
		{Name: "copy", Type: "string", Help: "only this copy"},
	}},
	{Name: "resume", Mode: ModeCall, Write: true, Help: "let paused copies go on from where they stopped", Args: []Field{
		{Name: "copy", Type: "string", Help: "only this copy"},
	}},
	{Name: "signal", Mode: ModeCall, Write: true, Help: "send a signal to its program (SIGHUP to reload, SIGUSR1…)", Args: []Field{
		{Name: "signal", Type: "string", Help: "the signal: SIGHUP, HUP or 1", Required: true},
		{Name: "copy", Type: "string", Help: "only this copy"},
	}},
	{Name: "port-forward", Mode: ModeTunnel, Write: true, Help: "reach one of its ports from this machine", Args: []Field{
		{Name: "port", Type: "int", Help: "the port (default: the first)"},
	}},
	{Name: "request", Mode: ModeCall, Write: true, Help: "send an HTTP request to it from inside and show the answer", Args: []Field{
		{Name: "path", Type: "string", Help: "the path (default /)"},
		{Name: "method", Type: "string", Help: "GET (default), POST..."},
		{Name: "body", Type: "string", Help: "the request body"},
		{Name: "port", Type: "int", Help: "the port (default: the first)"},
	}},
	{Name: "events", Mode: ModeCall, Help: "what happened to it lately"},
}

const whyHelp = "whether it works: the path a visitor takes (domain, HTTPS, firewall, copies), and where it breaks the cause and what solves it"

var kinds = []*Kind{
	{
		Name: "container", Title: "Container", Create: true, Edit: true, Delete: true,
		Help: "a program kept running, in one or more copies replaced a few at a time on every change; others reach it at NAME:PORT, and a domain leads people to it",
		Fields: append(with([]Field{
			{Name: "template", Type: "string", Help: "a ready structure that fills in what is left out: postgres, mariadb, wordpress… (capi container templates lists them); what it writes is then the container's own"},
			{Name: "with", Type: "map", Whole: true, Help: "what the template asks for: database=db, the container that is its database"},
		}, containerFields...),
			Field{Name: "diskMb", Type: "int", Help: "how much each volume of its own may hold, in MB (0: no limit)"},
			Field{Name: "login", Type: "object", Whole: true, Help: "how to open what it runs, so workflow steps and other containers use it by its name: {type: postgres, user, database, secret, key}; templates write it"},
			Field{Name: "port", Type: "strings", Help: "the port the program listens on (8080), or a list; others reach it at NAME:PORT"},
			Field{Name: "publish", Type: "strings", Help: "a port of the server that leads to it, for programs outside that are not a browser: 30432:5432 (server:container), or one number for both. A server opens ports 30000 to 30999 unless its settings say others; empty: none"},
			Field{Name: "health", Type: "object", Text: "path", Help: "how to tell that it works: a path (/health), or checks {readiness, liveness, startup}, each {path, port} or {command}"},
			Field{Name: "copies", Type: "int", Help: "how many run at once (1)"},
			Field{Name: "stopped", Type: "bool", Help: "keep it turned off: no memory or processor, its volumes stay"},
			Field{Name: "restart", Type: "string", Enum: []string{"always", "on-failure", "never"}, Help: "start it again when it ends: always (default), on-failure or never"},
			Field{Name: "strategy", Type: "string", Enum: []string{"rolling", "recreate"}, Help: "rolling (new copies first) or recreate (old ones go first)"},
			Field{Name: "progressDeadlineSec", Type: "int", Help: "an update fails when no new copy is ready for this long (600)"},
			Field{Name: "autoRollback", Type: "bool", Default: true, Help: "go back to the last version that worked when an update fails (true)"},
			Field{Name: "sleepAfterMin", Type: "int", Help: "minutes without a connection after which it sleeps (no copies) until the next one wakes it; 0: never. Counts what comes from outside, from steps and from forwarded ports, not containers talking to each other"},
		),
		Actions: append(append([]Action{}, containerActions...),
			Action{Name: "why", Mode: ModeCall, Help: whyHelp},
			Action{Name: "templates", Mode: ModeCall, Scope: ScopeKind, Help: "the ready structures a container can be made from"},
			Action{Name: "visits", Mode: ModeCall, Help: "who came in through its published ports, newest first", Args: accessArgs},
			Action{Name: "revisions", Mode: ModeCall, Help: "its versions"},
			Action{Name: "rollback", Mode: ModeCall, Write: true, Help: "go back to a version", Args: []Field{
				{Name: "revision", Type: "int", Help: "the version (default: the one before)"},
			}},
		),
		spec: reflect.TypeFor[ContainerSpec](),
	},
	{
		Name: "service", Title: "Service", Create: true, Edit: true, Delete: true,
		Help: "one name for several containers: it reaches every container with some labels; a container with a port has one of its own (http://api:8080 inside the workspace)",
		Fields: []Field{
			{Name: "match", Type: "map", Help: "the labels of the containers it reaches (app=web)"},
			{Name: "ports", Type: "strings", Help: "its ports: 80, or {port: 80, targetPort: 8080} to reach another port of the containers"},
			{Name: "selector", Type: "string", Help: "the container it comes with (container/api); only services that come with one"},
		},
		Actions: pick(containerActions, "port-forward", "request", "events"),
		spec:    reflect.TypeFor[ServiceSpec](),
	},
	{
		Name: "domain", Title: "Domain", Create: true, Edit: true, Delete: true, DomainNames: true,
		Help: "an address on the internet: where it leads and who may come in; the workspace that uses a domain owns every name under it",
		Fields: []Field{
			{Name: "to", Type: "target", Whole: true, Instead: "redirect", Help: "the container or app it leads to, by name (site), or one for each path ({/: site, /api: api}); empty: kept for later"},
			{Name: "redirect", Type: "string", Instead: "to", Help: "in place of that, the domain its visitors are sent to, with the path they asked for: example.com, for www.example.com. Browsers and search engines take it as permanent"},
			{Name: "allow", Type: "strings", Label: "Allowed visitors", Help: "visitors let in; addresses, ranges or names of addresses lists; empty: everyone not denied"},
			{Name: "deny", Type: "strings", Label: "Denied visitors", Help: "visitors refused, whatever is allowed; addresses, ranges or names of addresses lists"},
			{Name: "tls", Type: "string", Enum: []string{"auto", "manual", "off"}, Help: "HTTPS: auto (a certificate is fetched), manual or off"},
		},
		Actions: []Action{
			{Name: "check", Mode: ModeCall, Help: "send a request through it and show the answer", Args: []Field{
				{Name: "path", Type: "string", Help: "the path to try"},
			}},
			{Name: "why", Mode: ModeCall, Help: whyHelp},
			{Name: "events", Mode: ModeCall, Help: "what happened to it lately"},
			{Name: "logs", Mode: ModeCall, Help: "the requests that came in through it, newest first", Args: accessArgs},
			{Name: "usage", Mode: ModeCall, Scope: ScopeKind, Help: "requests, errors, bytes and time of each domain", Args: []Field{
				{Name: "since", Type: "string", Help: "how far back: 1h, 24h, 7d (default 24h)"},
			}},
		},
		spec: reflect.TypeFor[DomainSpec](),
	},
	{
		Name: "job", Title: "Job", Create: true, Edit: true, Delete: true,
		Help: "a container run to the end: when asked, on a schedule or from a workflow",
		Fields: with(jobFields,
			Field{Name: "schedule", Type: "string", Help: "cron schedule (0 3 * * *); empty: only when asked"},
			Field{Name: "paused", Type: "bool", Help: "keep the schedule from starting runs"},
			Field{Name: "timeoutSec", Type: "int", Help: "stop a run after this long (3600)"},
			Field{Name: "retries", Type: "int", Help: "how many more times a failed run is tried"},
			Field{Name: "concurrency", Type: "string", Enum: []string{"skip", "queue", "replace"}, Help: "a scheduled run while another runs: skip, queue or replace"},
			Field{Name: "historyLimit", Type: "int", Help: "how many runs to keep (50)"},
		),
		Actions: []Action{
			{Name: "run", Mode: ModeCall, Write: true, Help: "start a run now"},
			{Name: "runs", Mode: ModeCall, Help: "its runs"},
			{Name: "stop", Mode: ModeCall, Write: true, Help: "stop a run", Args: []Field{
				{Name: "run", Type: "string", Help: "the run (default: every running one)"},
			}},
			{Name: "logs", Mode: ModeStream, Help: "a run's output", Args: []Field{
				{Name: "run", Type: "string", Help: "the run (default: the last)"},
				{Name: "follow", Type: "bool", Help: "keep printing new lines"},
				{Name: "tail", Type: "int", Help: "how many of the last lines"},
			}},
			{Name: "events", Mode: ModeCall, Help: "what happened to it lately"},
		},
		spec: reflect.TypeFor[JobSpec](),
	},
	{
		Name: "volume", Title: "Volume", Create: true, Edit: true, Delete: true,
		Help: "a folder that outlives the containers that use it",
		Fields: []Field{
			{Name: "sizeMb", Type: "int", Help: "the most it may hold in MB (0: no limit); over it, what writes to the volume stops until it fits"},
		},
		Actions: []Action{
			{Name: "files", Mode: ModeCall, Help: "list a folder", Args: []Field{{Name: "path", Type: "string", Help: "the folder (default /)"}}},
			{Name: "read", Mode: ModeCall, Help: "show a file (up to 256 KiB; a file that is not text comes as base64)", Args: []Field{
				{Name: "path", Type: "string", Help: "the file", Required: true},
				{Name: "encoding", Type: "string", Help: "text or base64 (default: text when it is text)"},
			}},
			{Name: "write", Mode: ModeCall, Write: true, Help: "write a file", Args: []Field{
				{Name: "path", Type: "string", Help: "the file", Required: true},
				{Name: "content", Type: "string", Help: "what it holds", Required: true},
				{Name: "encoding", Type: "string", Help: "text (default) or base64, for a file that is not text"},
			}},
			{Name: "remove", Mode: ModeCall, Write: true, Help: "remove a file or folder", Args: []Field{
				{Name: "path", Type: "string", Help: "the file or folder", Required: true},
				{Name: "recursive", Type: "bool", Help: "a folder with what is in it"},
			}},
		},
		spec: reflect.TypeFor[VolumeSpec](),
	},
	{
		Name: "secret", Title: "Secret", Create: true, Edit: true, Delete: true,
		Help: "values kept encrypted (passwords, keys), given to containers as variables or files; shown by key, never by value",
		Fields: []Field{
			{Name: "data", Type: "map", Help: "KEY=value pairs", WriteOnly: true},
			{Name: "generate", Type: "strings", Help: "keys that get a random value (32 letters and digits) while they have none: a password nobody has to choose, see or write down"},
		},
		spec: reflect.TypeFor[SecretSpec](),
	},
	{
		Name: "config", Title: "Config", Create: true, Edit: true, Delete: true,
		Help: "values and files that are not secret, shared by containers as variables or files",
		Fields: []Field{
			{Name: "data", Type: "map", Help: "KEY=value pairs (a value can be a whole file)"},
		},
		spec: reflect.TypeFor[ConfigSpec](),
	},
	{
		Name: "network", Title: "Network", Create: true, Delete: true,
		Help:   "a private network: containers on it reach each other by name and the internet; default always exists",
		Fields: []Field{},
		spec:   reflect.TypeFor[NetworkSpec](),
	},
	{
		Name: "addresses", Title: "Addresses", Create: true, Edit: true, Delete: true,
		Help: "a named list of addresses for firewalls: typed in, resolved from host names or fetched from an address that publishes them, and kept current",
		Fields: []Field{
			{Name: "cidrs", Type: "strings", Label: "Addresses and ranges", Help: "addresses and ranges typed in (203.0.113.7, 10.0.0.0/8, 2001:db8::/32)"},
			{Name: "hostnames", Type: "strings", Label: "Host names", Help: "names whose addresses are in the list, looked up again now and then (an address that changes, kept at a dynamic DNS name)"},
			{Name: "urls", Type: "strings", Label: "Published lists", Help: "addresses that publish a list, one address or range per line (a provider's own list of its ranges)"},
			{Name: "refreshMin", Type: "int", Label: "Read again every (min)", Help: "how often host names and published lists are read again (60; 5 to 10080)"},
		},
		Actions: []Action{
			{Name: "refresh", Mode: ModeCall, Write: true, Help: "read its host names and published lists again now"},
		},
		spec: reflect.TypeFor[AddressesSpec](),
	},
	{
		Name: "firewall", Title: "Firewall", Create: true, Edit: true, Delete: true,
		Help: "who may come in from outside, for many domains and published ports at once: by the visitor's address and by where the connection comes from. It never covers capivaraflow's own pages or its management port",
		Fields: []Field{
			{Name: "domains", Type: "strings", Label: "Domains", Help: "the domains it covers (shop.example.com, or shop.example.com/admin for one path); with no domains and no containers it covers everything"},
			{Name: "containers", Type: "strings", Label: "Containers", Help: "the containers whose published ports it covers"},
			{Name: "through", Type: "strings", Label: "Must come through", Help: "the connection itself must come from these (a proxy in front of the server); addresses, ranges or names of addresses lists; empty: from anywhere"},
			{Name: "allow", Type: "strings", Label: "Allowed visitors", Help: "visitors let in; addresses, ranges or names of addresses lists; empty: everyone not denied"},
			{Name: "deny", Type: "strings", Label: "Denied visitors", Help: "visitors refused, whatever is allowed; addresses, ranges or names of addresses lists"},
			{Name: "mode", Type: "string", Label: "Mode", Enum: []string{"enforce", "observe"}, Help: "enforce (refuse) or observe (refuse nothing and record what would be refused, to try a rule first)"},
		},
		spec: reflect.TypeFor[FirewallSpec](),
	},
	{
		Name: "image", Title: "Image", Create: true, Delete: true, ImageNames: true,
		Help: "an image kept on the server; creating one pulls it (the name is what to pull: nginx:1.27-alpine)",
		Fields: []Field{
			{Name: "registry", Type: "string", Help: "the registry connection to pull with"},
		},
		Actions: []Action{
			{Name: "tag", Mode: ModeCall, Write: true, Help: "give it another name", Args: []Field{{Name: "as", Type: "string", Help: "the new name (myapp:stable)", Required: true}}},
			{Name: "prune", Mode: ModeCall, Write: true, Scope: ScopeKind, Help: "remove images nothing uses; without all, only when the disk is fuller than the server allows", Args: []Field{{Name: "all", Type: "bool", Help: "every image nothing uses, now, however empty the disk is"}}},
		},
		spec: reflect.TypeFor[ImageSpec](),
	},
	{
		Name: "build", Title: "Build", Create: true, Edit: true, Delete: true,
		Help: "a recipe (a Dockerfile or capivaraflow's YAML) that makes the image local/NAME:latest",
		Fields: []Field{
			{Name: "dockerfile", Type: "string", Help: "a Dockerfile"},
			{Name: "recipe", Type: "string", Help: "or capivaraflow's YAML recipe, which says what the image needs", Keys: recipeKeys},
			{Name: "context", Type: "object", Flag: "folder", Help: "the folder COPY reads: {volume, path}, and {dockerfile} to use one kept there"},
			{Name: "args", Type: "map", Help: "build arguments"},
		},
		Actions: []Action{
			{Name: "run", Mode: ModeCall, Write: true, Help: "build the image now", Args: []Field{{Name: "noCache", Type: "bool", Help: "build every step again"}}},
			{Name: "stop", Mode: ModeCall, Write: true, Help: "stop the build in progress"},
			{Name: "logs", Mode: ModeCall, Help: "the last build's output"},
		},
		spec: reflect.TypeFor[BuildSpec](),
	},
}

// recipeKeys are the keys of a recipe (internal/build reads it).
var recipeKeys = []Field{
	{Name: "from", Type: "string", Required: true, Help: "the image to start from: python:3.12-slim"},
	{Name: "packages", Type: "strings", Help: "system packages (ffmpeg, git), installed the way that image does it"},
	{Name: "pip", Type: "strings", Help: "Python packages: requests==2.32.3 (the image needs python3)"},
	{Name: "npm", Type: "strings", Help: "JavaScript packages, installed for the whole image (it needs npm)"},
	{Name: "env", Type: "map", Help: "variables the image sets"},
	{Name: "workdir", Type: "string", Help: "the folder everything after it runs in: /app"},
	{Name: "copy", Type: "object", Help: "files of the build's folder: [{from: src, to: /app, owner: app}]; owner may be left out"},
	{Name: "files", Type: "map", Help: "small files written here: the path, then what it holds"},
	{Name: "run", Type: "strings", Help: "shell commands, in order, after what is installed and copied"},
	{Name: "user", Type: "string", Help: "the user it runs as; the installs above run as root"},
	{Name: "expose", Type: "numbers", Help: "the ports the program listens on: [8080]"},
	{Name: "labels", Type: "map", Help: "labels of the image"},
	{Name: "entrypoint", Type: "strings", Help: "the program"},
	{Name: "cmd", Type: "strings", Help: "its arguments, or the program when there is no entrypoint: [python, app.py]"},
	{Name: "stopSignal", Type: "string", Help: "the signal that stops it (SIGTERM)"},
}

// everyday are the kinds most people need; the rest is for finer control.
var everyday = []string{"container", "domain", "job", "volume", "secret"}

// Everyday reports whether a kind is one of those most people need.
func Everyday(kind string) bool { return slices.Contains(everyday, kind) }

// Command is how the command line names a kind: "capi container", and "capi
// infra network" for one most people never need.
func Command(kind string) string {
	if Everyday(kind) {
		return "capi " + kind
	}
	return "capi infra " + kind
}

// Kinds lists every kind, in the order the interface shows them.
func Kinds() []Kind {
	out := make([]Kind, len(kinds))
	for i, k := range kinds {
		out[i] = *k
	}
	return out
}

// gone are kinds of before, and how what they did is written now.
var gone = map[string]string{
	"pod":        "a pod is a container now: write kind: container (one copy is the default)",
	"route":      "where an address leads is said by the domain now: write kind: domain, name: shop.example.com, to: site (a port of the server is the container's publish)",
	"deployment": "a deployment is a container now: write kind: container, and copies instead of replicas",
}

// Gone says how to write what a kind of before did ("" when the name never
// was one).
func Gone(name string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), "s")
	return gone[name]
}

// KindNames lists the kinds' names.
func KindNames() []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.Name
	}
	return out
}

// KindOf finds a kind by name (case and a plural "s" ignored); nil when
// there is none.
func KindOf(name string) *Kind {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, k := range kinds {
		if k.Name == name || k.Name+"s" == name {
			c := *k
			return &c
		}
	}
	return nil
}

// fieldOrder ranks a kind's fields for files.
func fieldOrder(kind string) map[string]int {
	out := map[string]int{}
	if k := KindOf(kind); k != nil {
		for i, f := range k.Fields {
			out[f.Name] = i
		}
	}
	return out
}

// jsonFields lists the JSON names of a struct's fields, embedded ones
// included, for the test that keeps Fields in step with the specs.
func jsonFields(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			out = append(out, jsonFields(f.Type)...)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
