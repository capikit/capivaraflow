package resource

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Intents are the layer above the kinds: what a person wants to run ("an
// API", "a database", "a site", "a scheduled task"), in a handful of plain
// settings. Each one becomes the resources that do it (a deployment and
// its route, a volume and a secret…), named after it and with the defaults
// one would otherwise have to know. Nothing is hidden: the resources show
// on the Infrastructure page as any other, managed by the workflow whose
// step declares the intent.

// IntentPrefix starts the type of the steps that declare an intent.
const IntentPrefix = "run."

// IntentParam is one plain setting of an intent.
type IntentParam struct {
	Name, Label, Help string
	// Type: string, int, options or keyvalue.
	Type     string
	Options  []string
	Default  any
	Required bool
	// Advanced settings stay under "Advanced" in the step's form.
	Advanced bool
}

// Intent is one thing a person asks to run.
type Intent struct {
	Name, Title, Help, Icon string
	Params                  []IntentParam
	// Main is the kind of the resource that stands for the intent (its
	// state is the step's state); it has the intent's name.
	Main string
	// Makes says in words which resources it becomes, for people and the assistant.
	Makes  string
	expand func(p intentValues) ([]Object, error)
}

// Intents lists them, in the order shown.
func Intents() []Intent { return intents }

// IntentOf returns the intent a step type declares.
func IntentOf(stepType string) (Intent, bool) {
	name, ok := strings.CutPrefix(stepType, IntentPrefix)
	if !ok {
		return Intent{}, false
	}
	for _, in := range intents {
		if in.Name == name {
			return in, true
		}
	}
	return Intent{}, false
}

// Expand turns an intent's settings into its resources. Missing settings
// take their defaults; the first object is the main one.
func (in Intent) Expand(params map[string]any) ([]Object, error) {
	p := intentValues{}
	for _, spec := range in.Params {
		v, given := params[spec.Name]
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			given = false
		}
		if !given || v == nil {
			if spec.Required {
				return nil, fmt.Errorf("%s is required", spec.Name)
			}
			v = spec.Default
		}
		if spec.Type == "options" && v != nil {
			ok := false
			for _, o := range spec.Options {
				ok = ok || o == fmt.Sprint(v)
			}
			if !ok {
				return nil, fmt.Errorf("%s is one of: %s", spec.Name, strings.Join(spec.Options, ", "))
			}
		}
		p[spec.Name] = v
	}
	if err := ValidName(p.str("name")); err != nil {
		return nil, err
	}
	return in.expand(p)
}

// intentValues reads an intent's settings whatever shape they arrived in
// (a form gives strings, YAML gives numbers).
type intentValues map[string]any

func (p intentValues) str(name string) string {
	if p[name] == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(p[name]))
}

func (p intentValues) num(name string) (int, error) {
	switch v := p[name].(type) {
	case nil:
		return 0, nil
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		if v != float64(int(v)) {
			return 0, fmt.Errorf("%s is a whole number", name)
		}
		return int(v), nil
	case string:
		n := 0
		if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err != nil {
			return 0, fmt.Errorf("%s is a whole number", name)
		}
		return n, nil
	}
	return 0, fmt.Errorf("%s is a whole number", name)
}

func (p intentValues) positive(name string) (int, error) {
	n, err := p.num(name)
	if err == nil && n <= 0 {
		err = fmt.Errorf("%s is greater than zero", name)
	}
	return n, err
}

// env reads variables written as a list of {name, value} (a form) or as a
// map (YAML); a value may be {secret, key} or {config, key}.
func (p intentValues) env(name string) (map[string]any, error) {
	out := map[string]any{}
	switch v := p[name].(type) {
	case nil:
	case map[string]any:
		for k, val := range v {
			out[k] = val
		}
	case []any:
		for _, row := range v {
			m, ok := row.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s is a list of name and value", name)
			}
			k := strings.TrimSpace(fmt.Sprint(m["name"]))
			if k == "" || m["name"] == nil {
				continue
			}
			out[k] = m["value"]
		}
	default:
		return nil, fmt.Errorf("%s is a list of name and value", name)
	}
	return out, nil
}

func obj(kind, name string, spec map[string]any) Object {
	return Object{Kind: kind, Name: name, Spec: spec}
}

// web is the deployment and route of something that answers HTTP.
func web(p intentValues, defaultHealth string) ([]Object, error) {
	name := p.str("name")
	port, err := p.positive("port")
	if err != nil {
		return nil, err
	}
	copies, err := p.positive("copies")
	if err != nil {
		return nil, err
	}
	mem, err := p.positive("memoryMb")
	if err != nil {
		return nil, err
	}
	env, err := p.env("env")
	if err != nil {
		return nil, err
	}
	spec := map[string]any{"image": p.str("image"), "replicas": copies, "ports": []any{port}, "memoryMb": mem}
	if len(env) > 0 {
		spec["env"] = env
	}
	health := p.str("health")
	if health == "" {
		health = defaultHealth
	}
	if health != "" {
		if !strings.HasPrefix(health, "/") {
			return nil, fmt.Errorf("health is a path, like /health")
		}
		spec["health"] = map[string]any{"readiness": map[string]any{"path": health, "port": port}}
	}
	out := []Object{obj("deployment", name, spec)}
	if domain := p.str("domain"); domain != "" {
		out = append(out, obj("route", name, map[string]any{"host": domain, "to": map[string]any{"service": name, "port": port}}))
	}
	return out, nil
}

// postgresBefore18 reads the major version of an image tag (17, 16.4,
// 15-alpine); a tag that names none (latest, alpine) is a current one.
func postgresBefore18(tag string) bool {
	n := 0
	for n < len(tag) && tag[n] >= '0' && tag[n] <= '9' {
		n++
	}
	major, err := strconv.Atoi(tag[:n])
	return err == nil && major < 18
}

// databases says how each engine runs: its image, port, where it keeps
// its files and which variables carry the password and the database's name.
var databases = map[string]struct {
	image, version, dir, passwordEnv, nameEnv string
	port                                      int
}{
	"postgres": {"postgres", "17", "/var/lib/postgresql/data", "POSTGRES_PASSWORD", "POSTGRES_DB", 5432},
	"mysql":    {"mysql", "8", "/var/lib/mysql", "MYSQL_ROOT_PASSWORD", "MYSQL_DATABASE", 3306},
	"mariadb":  {"mariadb", "11", "/var/lib/mysql", "MARIADB_ROOT_PASSWORD", "MARIADB_DATABASE", 3306},
	"redis":    {"redis", "7", "/data", "", "", 6379},
}

func databaseEngines() []string {
	out := make([]string, 0, len(databases))
	for k := range databases {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// DatabasePort is the port an engine listens on (0: unknown engine).
func DatabasePort(engine string) int { return databases[engine].port }

var intents = []Intent{
	{
		Name: "api", Title: "Run an API", Icon: "server", Main: "deployment",
		Help:  "A program that answers HTTP, kept running: copies of an image, restarted when they stop, updated one by one, with an address when a domain is given.",
		Makes: "a deployment NAME (with its service NAME) and, with a domain, a route NAME to it",
		Params: []IntentParam{
			{Name: "name", Label: "Name", Type: "string", Required: true, Help: "lower-case letters, digits and '-'; other steps and containers reach it at http://NAME:PORT"},
			{Name: "image", Label: "Image", Type: "string", Required: true, Help: "the image to run, e.g. ghcr.io/me/api:1.2 or one built here (local/api)"},
			{Name: "port", Label: "Port", Type: "int", Default: 8080, Help: "the port the program listens on"},
			{Name: "domain", Label: "Domain", Type: "string", Help: "address people reach it at (api.example.com); empty: only inside the workspace"},
			{Name: "copies", Advanced: true, Label: "Copies", Type: "int", Default: 1},
			{Name: "env", Label: "Variables", Type: "keyvalue", Help: "environment variables; a value from a secret is written in YAML as {secret: NAME, key: KEY}"},
			{Name: "health", Advanced: true, Label: "Health path", Type: "string", Help: "a path that answers 2xx when the program is ready (/health); empty: ready as soon as it starts"},
			{Name: "memoryMb", Advanced: true, Label: "Memory (MB)", Type: "int", Default: 256},
		},
		expand: func(p intentValues) ([]Object, error) { return web(p, "") },
	},
	{
		Name: "site", Title: "Run a site", Icon: "globe", Main: "deployment",
		Help:  "A site at a domain: an image that serves pages, kept running, with HTTPS at its address.",
		Makes: "a deployment NAME (with its service NAME) and a route NAME at the domain",
		Params: []IntentParam{
			{Name: "name", Label: "Name", Type: "string", Required: true, Help: "lower-case letters, digits and '-'"},
			{Name: "image", Label: "Image", Type: "string", Required: true, Help: "the image that serves the site, e.g. one built here from its files (local/site)"},
			{Name: "domain", Label: "Domain", Type: "string", Required: true, Help: "the site's address (www.example.com, or shop.localhost on your own machine)"},
			{Name: "port", Label: "Port", Type: "int", Default: 80, Help: "the port the image serves on"},
			{Name: "copies", Advanced: true, Label: "Copies", Type: "int", Default: 1},
			{Name: "env", Label: "Variables", Type: "keyvalue"},
			{Name: "health", Advanced: true, Label: "Health path", Type: "string", Default: "/", Help: "a path that answers 2xx when the site is ready"},
			{Name: "memoryMb", Advanced: true, Label: "Memory (MB)", Type: "int", Default: 128},
		},
		expand: func(p intentValues) ([]Object, error) { return web(p, "/") },
	},
	{
		Name: "database", Title: "Run a database", Icon: "database", Main: "deployment",
		Help:  "A database kept running, with its files in a volume and a password nobody has to choose: other containers of the workspace reach it by its name.",
		Makes: "a volume NAME-data, a secret NAME with a generated key password (not for redis), and a deployment NAME (one copy, with its service NAME)",
		Params: []IntentParam{
			{Name: "name", Label: "Name", Type: "string", Required: true, Help: "lower-case letters, digits and '-'; it is the host name other containers use, and the database's name"},
			{Name: "engine", Label: "Engine", Type: "options", Options: databaseEngines(), Default: "postgres"},
			{Name: "version", Advanced: true, Label: "Version", Type: "string", Help: "the image's tag; empty: a current one (stay on a version once there is data)"},
			{Name: "sizeMb", Advanced: true, Label: "Disk (MB)", Type: "int", Default: 2048, Help: "how much its volume may hold"},
			{Name: "memoryMb", Advanced: true, Label: "Memory (MB)", Type: "int", Default: 512},
		},
		expand: func(p intentValues) ([]Object, error) {
			name, engine := p.str("name"), p.str("engine")
			db := databases[engine]
			size, err := p.positive("sizeMb")
			if err != nil {
				return nil, err
			}
			mem, err := p.positive("memoryMb")
			if err != nil {
				return nil, err
			}
			version := p.str("version")
			if version == "" {
				version = db.version
			}
			if strings.ContainsAny(version, " /:@") {
				return nil, fmt.Errorf("version is an image tag, like %s", db.version)
			}
			dir := db.dir
			if engine == "postgres" && !postgresBefore18(version) {
				// From 18 on the image keeps its files under a folder per
				// major version and refuses a volume at the old place.
				dir = "/var/lib/postgresql"
			}
			spec := map[string]any{"image": db.image + ":" + version, "replicas": 1, "strategy": "recreate", "ports": []any{db.port},
				"volumes": []any{name + "-data:" + dir}, "memoryMb": mem}
			out := []Object{obj("deployment", name, spec), obj("volume", name+"-data", map[string]any{"sizeMb": size})}
			if db.passwordEnv != "" {
				spec["env"] = map[string]any{db.passwordEnv: map[string]any{"secret": name, "key": "password"}, db.nameEnv: strings.ReplaceAll(name, "-", "_")}
				out = append(out, obj("secret", name, map[string]any{"generate": []any{"password"}}))
			}
			return out, nil
		},
	},
	{
		Name: "task", Title: "Run a scheduled task", Icon: "calendar-clock", Main: "job",
		Help:  "A command in a container that runs to the end: on a schedule, or when asked (the Infrastructure action step, or by hand).",
		Makes: "a job NAME",
		Params: []IntentParam{
			{Name: "name", Label: "Name", Type: "string", Required: true, Help: "lower-case letters, digits and '-'"},
			{Name: "image", Label: "Image", Type: "string", Required: true, Help: "the image the command runs in, e.g. alpine:3"},
			{Name: "command", Label: "Command", Type: "string", Help: "a shell line (run with sh -c); empty: what the image runs by itself"},
			{Name: "schedule", Label: "Schedule", Type: "string", Help: "cron: minute hour day month weekday (0 3 * * * is every day at 3); empty: only when asked"},
			{Name: "env", Label: "Variables", Type: "keyvalue"},
			{Name: "timeoutMin", Advanced: true, Label: "Time limit (minutes)", Type: "int", Default: 30},
		},
		expand: func(p intentValues) ([]Object, error) {
			limit, err := p.positive("timeoutMin")
			if err != nil {
				return nil, err
			}
			env, err := p.env("env")
			if err != nil {
				return nil, err
			}
			spec := map[string]any{"image": p.str("image"), "timeoutSec": limit * 60}
			if cmd := p.str("command"); cmd != "" {
				spec["command"] = []any{"sh", "-c", cmd}
			}
			if s := p.str("schedule"); s != "" {
				spec["schedule"] = s
			}
			if len(env) > 0 {
				spec["env"] = env
			}
			return []Object{obj("job", p.str("name"), spec)}, nil
		},
	},
}
