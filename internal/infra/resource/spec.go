package resource

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"capivaraflow/internal/domain"
)

// The specs of the kinds. The JSON names are the field names in YAML files,
// the REST API, MCP and the assistant; the CLI flags are the same names in
// dashes (memoryMb is --memory-mb).

// Container is what containers and jobs run.
type Container struct {
	Image string `json:"image"`
	// Registry names the registry connection to pull the image with;
	// empty uses the workspace's connection for the image's registry.
	Registry string   `json:"registry,omitempty"`
	Command  []string `json:"command,omitempty"`
	// Env: a value, or a key of a secret or config.
	Env   map[string]EnvVar `json:"env,omitempty"`
	Files []File            `json:"files,omitempty"`
	// Volumes: "data:/var/lib/data" or {volume, path, readOnly}; with no
	// name ("/var/lib/data", {path, sizeMb}) one of its own is made.
	Volumes []Mount `json:"volumes,omitempty"`
	// Network is a network of the workspace: default (the default), the
	// name of one made with kind: network, none (no network) or host (the
	// server's; only in the system workspace).
	Network  string  `json:"network,omitempty"`
	MemoryMB int64   `json:"memoryMb,omitempty"`
	CPUs     float64 `json:"cpus,omitempty"`
	// StopSignal is sent first to stop (SIGTERM by default); after
	// StopTimeoutSec the container is killed.
	StopSignal     string `json:"stopSignal,omitempty"`
	StopTimeoutSec int    `json:"stopTimeoutSec,omitempty"`
	LogMaxSizeMB   int64  `json:"logMaxSizeMb,omitempty"`
	LogMaxFiles    int    `json:"logMaxFiles,omitempty"`
	// How it runs: entrypoint, user, workDir, readOnly, tmpfs, dns, hosts.
	domain.Runtime
	// Helpers are more containers beside it.
	Helpers []Helper `json:"helpers,omitempty"`
}

// Helper is one more container beside the main one: the same network (localhost),
// the volumes it names. once: it runs to the end before the main
// container; otherwise beside it, and its end ends the copy.
type Helper struct {
	Name    string            `json:"name"`
	Image   string            `json:"image"`
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Volumes []Mount           `json:"volumes,omitempty"`
	Once    bool              `json:"once,omitempty"`
}

// ContainerSpec: a program kept running, in one or more copies, replaced a
// few at a time on every change.
type ContainerSpec struct {
	Container
	// Port is where the program listens: 8080, {port: 8080, name: http}, or
	// a list of them (the first is the main one). Others reach it at
	// NAME:PORT.
	Port   Ports   `json:"port,omitempty"`
	Health *Health `json:"health,omitempty"`
	// Copies: how many run at once (1).
	Copies  *int `json:"copies,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
	// Restart: always (default), on-failure or never.
	Restart string `json:"restart,omitempty"`
	// Strategy: rolling (default; new copies before old ones go) or
	// recreate (old ones go first, for a volume only one may use).
	Strategy string `json:"strategy,omitempty"`
	// ProgressDeadlineSec: an update fails when no new copy becomes ready
	// for this long; AutoRollback false keeps a failed update.
	ProgressDeadlineSec int   `json:"progressDeadlineSec,omitempty"`
	AutoRollback        *bool `json:"autoRollback,omitempty"`
	// SleepAfterMin: no copies after this many minutes without a
	// connection; the next one wakes it.
	SleepAfterMin int `json:"sleepAfterMin,omitempty"`
}

// Ports are the ports a container listens on: written alone when there is
// one, as a list when there are more.
type Ports []Port

// MarshalJSON writes one port alone.
func (p Ports) MarshalJSON() ([]byte, error) {
	if len(p) == 1 {
		return json.Marshal(p[0])
	}
	return json.Marshal([]Port(p))
}

// UnmarshalJSON reads one port or a list.
func (p *Ports) UnmarshalJSON(b []byte) error {
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, (*[]Port)(p))
	}
	var one Port
	if err := json.Unmarshal(b, &one); err != nil {
		return err
	}
	*p = Ports{one}
	return nil
}

// ServiceSpec: a stable name for the copies of a container.
type ServiceSpec struct {
	// Selector: the container it comes with ("container/api"), for the
	// service every container with ports has.
	Selector string `json:"selector,omitempty"`
	// Match: for a service of one's own, the labels of the containers it
	// reaches (app: web reaches every one labelled app=web).
	Match map[string]string `json:"match,omitempty"`
	Ports []Port            `json:"ports,omitempty"`
}

// RouteSpec: an address outside reaches a service or app through.
type RouteSpec struct {
	// Host: domain or subdomain (shop.example.com, *.example.com,
	// api.localhost); empty answers on any host.
	Host string `json:"host,omitempty"`
	// Path is a prefix (/shop matches /shop/cart); default /.
	Path string      `json:"path,omitempty"`
	To   RouteTarget `json:"to"`
	// StripPath removes Path before the request goes on.
	StripPath bool `json:"stripPath,omitempty"`
	// TLS: auto (a certificate is fetched for the host), manual or off.
	TLS string `json:"tls,omitempty"`
	// Protocol: http (default) or tcp, which passes ListenPort, a port of
	// the server, to the service's port.
	Protocol   string `json:"protocol,omitempty"`
	ListenPort int    `json:"listenPort,omitempty"`
}

// DomainSpec: a domain has no fields; its name is the domain.
type DomainSpec struct{}

// SplitTarget is one service of a route that splits its traffic: it gets
// weight parts of the requests (90 and 10 send nine in ten to the first).
type SplitTarget struct {
	Service string `json:"service"`
	Port    int    `json:"port,omitempty"`
	Weight  int    `json:"weight"`
}

// RouteTarget is a service and port, services sharing the traffic, an app,
// or capivaraflow's panel.
type RouteTarget struct {
	Service string        `json:"service,omitempty"`
	Port    int           `json:"port,omitempty"`
	Split   []SplitTarget `json:"split,omitempty"`
	App     string        `json:"app,omitempty"`
	Panel   bool          `json:"panel,omitempty"`
}

// JobSpec: a container run to the end, by hand, on a schedule or from a
// workflow.
type JobSpec struct {
	Container
	// Schedule: a cron expression of 5 fields; empty runs only when asked.
	Schedule string `json:"schedule,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
	// TimeoutSec stops a run that takes longer (default 3600).
	TimeoutSec int `json:"timeoutSec,omitempty"`
	// Retries: how many more times a failed run is tried.
	Retries int `json:"retries,omitempty"`
	// Concurrency: what a scheduled run does while one is running: skip
	// (default), queue or replace.
	Concurrency  string `json:"concurrency,omitempty"`
	HistoryLimit int    `json:"historyLimit,omitempty"`
}

// VolumeSpec: a folder that outlives the containers that use it.
type VolumeSpec struct {
	// SizeMB: the most it may hold (0: no limit).
	SizeMB int64 `json:"sizeMb,omitempty"`
}

// SecretSpec: values kept encrypted. Data is only written: a secret is
// shown with its keys, never its values.
type SecretSpec struct {
	Data map[string]string `json:"data,omitempty"`
	// Generate: keys given a random value while they have none.
	Generate []string `json:"generate,omitempty"`
}

// ConfigSpec: values and files that are not secret.
type ConfigSpec struct {
	Data map[string]string `json:"data,omitempty"`
}

// NetworkSpec: a private network of the workspace. Pods on it reach each
// other by name; containers on other networks do not see them.
type NetworkSpec struct{}

// AddressesSpec: a named list of addresses for firewalls. What is typed in
// (cidrs), what host names resolve to and what urls publish are one list;
// the last two are read again every refreshMin minutes.
type AddressesSpec struct {
	CIDRs      []string `json:"cidrs,omitempty"`
	Hostnames  []string `json:"hostnames,omitempty"`
	URLs       []string `json:"urls,omitempty"`
	RefreshMin int      `json:"refreshMin,omitempty"`
}

// FirewallSpec: who may reach the workspace's routes. Entries of through,
// allow and deny are an address, a range or the name of an addresses list.
type FirewallSpec struct {
	// Routes it covers; empty: every route of the workspace.
	Routes []string `json:"routes,omitempty"`
	// Through: the connection must come from these (a proxy in front).
	Through []string `json:"through,omitempty"`
	// Allow: visitors let in; empty: everyone not denied.
	Allow []string `json:"allow,omitempty"`
	// Deny: visitors refused, whatever allow says.
	Deny []string `json:"deny,omitempty"`
	// Mode: enforce (default) or observe (refuse nothing, record what
	// would be refused).
	Mode string `json:"mode,omitempty"`
}

// ImageSpec: an image kept on the server, named by its reference
// (nginx:1.27-alpine, ghcr.io/me/app:2). Creating one pulls it.
type ImageSpec struct {
	// Registry: the registry connection to pull with.
	Registry string `json:"registry,omitempty"`
}

// BuildSpec: a recipe that makes an image, local/NAME:latest.
type BuildSpec struct {
	// One of: Dockerfile, Recipe (capivaraflow's YAML recipe), or a
	// Dockerfile kept in the context's folder (context.dockerfile).
	Dockerfile string `json:"dockerfile,omitempty"`
	Recipe     string `json:"recipe,omitempty"`
	// Context: the folder of a volume COPY reads from.
	Context *BuildContext `json:"context,omitempty"`
	// Args are build arguments.
	Args map[string]string `json:"args,omitempty"`
}

// BuildContext is a folder of a volume.
type BuildContext struct {
	Volume     string `json:"volume"`
	Path       string `json:"path,omitempty"`
	Dockerfile string `json:"dockerfile,omitempty"`
}

// EnvVar is a value or a key of a secret or config. In YAML: "info", or
// {secret: db, key: password}, or {config: web, key: mode}.
type EnvVar struct {
	Value  string `json:"value,omitempty"`
	Secret string `json:"secret,omitempty"`
	Config string `json:"config,omitempty"`
	Key    string `json:"key,omitempty"`
}

// MarshalJSON writes a plain value as a string.
func (e EnvVar) MarshalJSON() ([]byte, error) {
	if e.Secret == "" && e.Config == "" {
		return json.Marshal(e.Value)
	}
	type raw EnvVar
	return json.Marshal(raw(e))
}

// UnmarshalJSON reads a string, a number, a bool or a reference.
func (e *EnvVar) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		type raw EnvVar
		var r raw
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&r); err != nil {
			return fmt.Errorf("a variable is a value or {secret|config, key}: %w", err)
		}
		*e = EnvVar(r)
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch t := v.(type) {
	case string:
		e.Value = t
	case nil:
	case bool:
		e.Value = strconv.FormatBool(t)
	case float64:
		e.Value = strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Errorf("a variable is a value or {secret|config, key}")
	}
	return nil
}

// File is a file written into the container before it starts: Content, or
// a key of a secret or config.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Config  string `json:"config,omitempty"`
	Key     string `json:"key,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// Mount puts a volume (or, in the system workspace, a server folder) at a
// path.
type Mount struct {
	Volume   string `json:"volume,omitempty"`
	HostPath string `json:"hostPath,omitempty"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"readOnly,omitempty"`
	// SizeMB is the most a volume of its own may hold, when it is made.
	SizeMB int64 `json:"sizeMb,omitempty"`
}

// Own reports whether the mount names no volume: the container has one of
// its own there.
func (m Mount) Own() bool { return m.Volume == "" && m.HostPath == "" }

// MarshalJSON writes the short form, "volume:/path" (":ro" when read-only;
// a host folder starts with /).
func (m Mount) MarshalJSON() ([]byte, error) {
	src := m.Volume
	if m.HostPath != "" {
		src = m.HostPath
	}
	if m.Own() {
		type raw Mount
		return json.Marshal(raw(m))
	}
	s := src + ":" + m.Path
	if m.ReadOnly {
		s += ":ro"
	}
	return json.Marshal(s)
}

// UnmarshalJSON also reads "volume:/path" and "volume:/path:ro".
func (m *Mount) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		mm, err := ParseMount(s)
		if err != nil {
			return err
		}
		*m = mm
		return nil
	}
	type raw Mount
	var r raw
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return fmt.Errorf("a volume is \"name:/path\" or {volume, path, readOnly}: %w", err)
	}
	*m = Mount(r)
	return nil
}

// ParseMount reads "name:/path[:ro]" ("/server/folder:/path" for a server
// folder).
func ParseMount(s string) (Mount, error) {
	if s = strings.TrimSpace(s); strings.HasPrefix(s, "/") && !strings.Contains(s, ":") {
		return Mount{Path: s}, nil
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || parts[1] == "" {
		return Mount{}, domain.Invalid("volumes", fmt.Sprintf("%q: write name:/path, name:/path:ro, or only /path for a volume of its own", s))
	}
	m := Mount{Path: parts[1]}
	if strings.HasPrefix(parts[0], "/") {
		m.HostPath = parts[0]
	} else {
		m.Volume = parts[0]
	}
	if len(parts) == 3 {
		if parts[2] != "ro" && parts[2] != "rw" {
			return Mount{}, domain.Invalid("volumes", fmt.Sprintf("%q: the third part is ro or rw", s))
		}
		m.ReadOnly = parts[2] == "ro"
	}
	return m, nil
}

// String is the short form.
func (m Mount) String() string {
	src := m.Volume
	if m.HostPath != "" {
		src = m.HostPath
	}
	if m.Own() {
		return m.Path
	}
	s := src + ":" + m.Path
	if m.ReadOnly {
		s += ":ro"
	}
	return s
}

// Port is a container port, with an optional name.
type Port struct {
	Port int    `json:"port"`
	Name string `json:"name,omitempty"`
	// TargetPort is the containers' port a service's port leads to (default: the
	// same number). Only services of one's own have it.
	TargetPort int `json:"targetPort,omitempty"`
}

// MarshalJSON writes a port without a name as a number.
func (p Port) MarshalJSON() ([]byte, error) {
	if p.Name == "" && p.TargetPort == 0 {
		return json.Marshal(p.Port)
	}
	type raw Port
	return json.Marshal(raw(p))
}

// UnmarshalJSON reads 8080, "8080" or {port: 8080, name: http}.
func (p *Port) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		type raw Port
		var r raw
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&r); err != nil {
			return fmt.Errorf("a port is a number or {port, name, targetPort}: %w", err)
		}
		*p = Port(r)
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch t := v.(type) {
	case float64:
		if t != float64(int(t)) {
			return fmt.Errorf("port %v is not a whole number", t)
		}
		p.Port = int(t)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return fmt.Errorf("port %q is not a number", t)
		}
		p.Port = n
	default:
		return fmt.Errorf("a port is a number or {port, name}")
	}
	return nil
}

// Health holds the checks: startup gates the others until it passes once,
// readiness decides which copies take traffic, liveness restarts a copy that
// stopped working.
type Health struct {
	Startup   *Probe `json:"startup,omitempty"`
	Readiness *Probe `json:"readiness,omitempty"`
	Liveness  *Probe `json:"liveness,omitempty"`
}

// UnmarshalJSON also reads the short forms of a readiness check: "/health",
// or {path, port} with no name of a check.
func (h *Health) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var path string
		if err := json.Unmarshal(b, &path); err != nil {
			return err
		}
		if !strings.HasPrefix(path, "/") {
			return fmt.Errorf("health is a path to ask for, like /health, or {readiness, liveness, startup}")
		}
		*h = Health{Readiness: &Probe{Path: path}}
		return nil
	}
	type raw Health
	var r struct {
		raw
		Path string `json:"path"`
		Port int    `json:"port"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return fmt.Errorf("health is a path (/health) or {readiness, liveness, startup}: %w", err)
	}
	*h = Health(r.raw)
	if r.Path != "" || r.Port != 0 {
		if h.Readiness != nil {
			return fmt.Errorf("path and port are short for readiness: give one of them")
		}
		h.Readiness = &Probe{Path: r.Path, Port: r.Port}
	}
	return nil
}

// Probe is one check: http (path, port), tcp (port) or exec (command).
type Probe struct {
	Type             string   `json:"type,omitempty"`
	Path             string   `json:"path,omitempty"`
	Port             int      `json:"port,omitempty"`
	Command          []string `json:"command,omitempty"`
	InitialDelaySec  int      `json:"initialDelaySec,omitempty"`
	PeriodSec        int      `json:"periodSec,omitempty"`
	TimeoutSec       int      `json:"timeoutSec,omitempty"`
	FailureThreshold int      `json:"failureThreshold,omitempty"`
}

// DecodeSpec reads an object's spec into the kind's type; an unknown field
// is an error that names it, so a typo never passes silently.
func DecodeSpec(o Object, into any) error {
	b, err := json.Marshal(o.Spec)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		msg := err.Error()
		if f, ok := strings.CutPrefix(msg, "json: unknown field "); ok {
			f = strings.Trim(f, `"`)
			k := KindOf(o.Kind)
			hint := ""
			if _, top := o.Spec[f]; top && k != nil {
				hint = "; " + k.Name + " takes " + strings.Join(k.FieldNames(), ", ")
			}
			return domain.Invalid(f, "unknown field"+hint)
		}
		var te *json.UnmarshalTypeError
		if asType(err, &te) {
			return domain.Invalid(te.Field, fmt.Sprintf("expected %s", typeWord(te.Type.Kind().String())))
		}
		return domain.Invalid(faultyField(o.Spec, into), msg)
	}
	return nil
}

// faultyField finds the field of spec whose value a spec type refuses (its
// own reader's error does not say), or "spec" when no single one does.
func faultyField(spec map[string]any, into any) string {
	keys := make([]string, 0, len(spec))
	for k := range spec {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	t := reflect.TypeOf(into).Elem()
	for _, k := range keys {
		b, err := json.Marshal(map[string]any{k: spec[k]})
		if err != nil {
			return k
		}
		if json.Unmarshal(b, reflect.New(t).Interface()) != nil {
			return k
		}
	}
	return "spec"
}

// EncodeSpec turns a kind's spec into the map an Object holds.
func EncodeSpec(spec any) map[string]any {
	b, _ := json.Marshal(spec)
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	_ = d.Decode(&m)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

func typeWord(k string) string {
	switch k {
	case "int", "int64", "int32":
		return "a whole number"
	case "float64":
		return "a number"
	case "bool":
		return "true or false"
	case "string":
		return "text"
	case "slice":
		return "a list"
	case "map", "struct":
		return "key: value pairs"
	}
	return k
}
