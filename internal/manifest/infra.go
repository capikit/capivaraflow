package manifest

import (
	"bytes"
	"fmt"
	"strings"

	"capivaraflow/internal/build"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// Infrastructure files: an application, a route, a job or an image. Like
// the other files, the first key names the kind and the resource; project:
// (by name) is where it belongs:
//
//	application: web
//	project: Web shop
//	image: nginx:1.27-alpine
//	replicas: 2
//	ports: [{ target: 80 }]
//
//	route: shop
//	host: shop.example.com
//	to: { application: web, port: 80 }
//
//	job: render-video
//	image: ghcr.io/me/render:1
//	schedule: "0 * * * *"

// Application is an application file.
type Application struct {
	Application string              `yaml:"application"`
	Project     string              `yaml:"project,omitempty"`
	Image       string              `yaml:"image"`
	Registry    string              `yaml:"registry,omitempty"`
	Command     []string            `yaml:"command,omitempty"`
	Replicas    *int                `yaml:"replicas,omitempty"`
	Ports       []Port              `yaml:"ports,omitempty"`
	Health      *Health             `yaml:"health,omitempty"`
	Env         map[string]EnvValue `yaml:"env,omitempty"`
	Volumes     []Volume            `yaml:"volumes,omitempty"`
	Network     string              `yaml:"network,omitempty"`
	Restart     string              `yaml:"restart,omitempty"`
	MemoryMB    int64               `yaml:"memory_mb,omitempty"`
	CPUs        float64             `yaml:"cpus,omitempty"`
	Stopped     bool                `yaml:"stopped,omitempty"`
	Files       []File              `yaml:"files,omitempty"`
	Lifecycle   `yaml:",inline"`
	// ProgressDeadline: a rolling update fails when no new copy becomes
	// ready for this long (default 600); AutoRollback false keeps a failed
	// update instead of going back to the last revision that worked.
	ProgressDeadline int   `yaml:"progress_deadline_seconds,omitempty"`
	AutoRollback     *bool `yaml:"auto_rollback,omitempty"`
}

// Port is a container port, published on the server when Port is set.
type Port struct {
	Target int  `yaml:"target"`
	Port   int  `yaml:"port,omitempty"`
	Public bool `yaml:"public,omitempty"`
}

// Health is an application's checks. Path and port alone are the short
// form of an HTTP (with a path) or TCP readiness check.
type Health struct {
	Path string `yaml:"path,omitempty"`
	Port int    `yaml:"port,omitempty"`
	// One check written straight under health (type, command, timings) is
	// the readiness check, a short form of readiness: {...}.
	Type             string   `yaml:"type,omitempty"`
	Command          []string `yaml:"command,omitempty"`
	InitialDelay     int      `yaml:"initial_delay_seconds,omitempty"`
	Period           int      `yaml:"period_seconds,omitempty"`
	Timeout          int      `yaml:"timeout_seconds,omitempty"`
	FailureThreshold int      `yaml:"failure_threshold,omitempty"`

	Startup   *ProbeFile `yaml:"startup,omitempty"`
	Readiness *ProbeFile `yaml:"readiness,omitempty"`
	Liveness  *ProbeFile `yaml:"liveness,omitempty"`
}

// ProbeFile is one check: type http (path, port), tcp (port) or exec
// (command), and its timings.
type ProbeFile struct {
	Type             string   `yaml:"type,omitempty"`
	Path             string   `yaml:"path,omitempty"`
	Port             int      `yaml:"port,omitempty"`
	Command          []string `yaml:"command,omitempty"`
	InitialDelay     int      `yaml:"initial_delay_seconds,omitempty"`
	Period           int      `yaml:"period_seconds,omitempty"`
	Timeout          int      `yaml:"timeout_seconds,omitempty"`
	FailureThreshold int      `yaml:"failure_threshold,omitempty"`
}

// Lifecycle is how an application's or job's containers stop and how much
// output they keep.
type Lifecycle struct {
	StopSignal   string `yaml:"stop_signal,omitempty"`
	StopTimeout  int    `yaml:"stop_timeout_seconds,omitempty"`
	LogMaxSizeMB int64  `yaml:"log_max_size_mb,omitempty"`
	LogMaxFiles  int    `yaml:"log_max_files,omitempty"`
}

func (l Lifecycle) in() domain.Lifecycle {
	return domain.Lifecycle{StopSignal: l.StopSignal, StopTimeoutSec: l.StopTimeout, LogMaxSizeMB: l.LogMaxSizeMB, LogMaxFiles: l.LogMaxFiles}
}

func lifecycleOut(l domain.Lifecycle) Lifecycle {
	return Lifecycle{StopSignal: l.StopSignal, StopTimeout: l.StopTimeoutSec, LogMaxSizeMB: l.LogMaxSizeMB, LogMaxFiles: l.LogMaxFiles}
}

// probeIn reads a check; an http or tcp check without a port uses first.
func probeIn(p *ProbeFile, first int) *domain.Probe {
	if p == nil {
		return nil
	}
	out := &domain.Probe{Type: p.Type, Path: p.Path, Port: p.Port, Command: p.Command, InitialDelaySec: p.InitialDelay,
		PeriodSec: p.Period, TimeoutSec: p.Timeout, FailureThreshold: p.FailureThreshold}
	if out.Port == 0 && out.Type != "exec" && len(out.Command) == 0 {
		out.Port = first
	}
	return out
}

func probeOut(p *domain.Probe) *ProbeFile {
	if p == nil {
		return nil
	}
	return &ProbeFile{Type: p.Type, Path: p.Path, Port: p.Port, Command: p.Command, InitialDelay: p.InitialDelaySec,
		Period: p.PeriodSec, Timeout: p.TimeoutSec, FailureThreshold: p.FailureThreshold}
}

// Volume mounts a named volume or a server path.
type Volume struct {
	Source   string `yaml:"source"`
	Target   string `yaml:"target"`
	ReadOnly bool   `yaml:"read_only,omitempty"`
}

// RouteFile is a route file.
type RouteFile struct {
	Route     string      `yaml:"route"`
	Project   string      `yaml:"project,omitempty"`
	Host      string      `yaml:"host,omitempty"`
	Path      string      `yaml:"path,omitempty"`
	To        RouteTarget `yaml:"to"`
	StripPath bool        `yaml:"strip_path,omitempty"`
	// TLS is auto (the default with a host), manual or off.
	TLS string `yaml:"tls,omitempty"`
}

// RouteTarget is where a route sends requests: an application and one of
// its container ports, or an app.
type RouteTarget struct {
	Application string `yaml:"application,omitempty"`
	Port        int    `yaml:"port,omitempty"`
	App         string `yaml:"app,omitempty"`
	Panel       bool   `yaml:"panel,omitempty"`
}

// JobFile is a job file.
type JobFile struct {
	Job      string              `yaml:"job"`
	Project  string              `yaml:"project,omitempty"`
	Image    string              `yaml:"image"`
	Registry string              `yaml:"registry,omitempty"`
	Command  []string            `yaml:"command,omitempty"`
	Env      map[string]EnvValue `yaml:"env,omitempty"`
	Volumes  []Volume            `yaml:"volumes,omitempty"`
	Network  string              `yaml:"network,omitempty"`
	MemoryMB int64               `yaml:"memory_mb,omitempty"`
	CPUs     float64             `yaml:"cpus,omitempty"`
	Schedule string              `yaml:"schedule,omitempty"`
	Paused   bool                `yaml:"paused,omitempty"`
	Timeout  int                 `yaml:"timeout_seconds,omitempty"`
	// Retries, concurrency and history_limit: what happens when a run
	// fails or overlaps, and how many runs are kept.
	Retries      int    `yaml:"retries,omitempty"`
	Concurrency  string `yaml:"concurrency,omitempty"`
	HistoryLimit int    `yaml:"history_limit,omitempty"`
	Files        []File `yaml:"files,omitempty"`
	Lifecycle    `yaml:",inline"`
}

func decodeStrict(data []byte, what string, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s file: %w", what, err)
	}
	return nil
}

func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func volumesIn(vs []Volume) []domain.ServiceVolume {
	var out []domain.ServiceVolume
	for _, v := range vs {
		out = append(out, domain.ServiceVolume{Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
	}
	return out
}

func volumesOut(vs []domain.ServiceVolume) []Volume {
	var out []Volume
	for _, v := range vs {
		out = append(out, Volume{Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
	}
	return out
}

// ParseApplication reads an application file. Ports without a server port
// are reachable only through routes; http and tcp checks default to the
// first port, and without a readiness check, so does a TCP readiness check
// (which also keeps an unpublished first port in the stored application).
func ParseApplication(data []byte) (domain.Service, error) {
	var f Application
	if err := decodeStrict(data, "application", &f); err != nil {
		return domain.Service{}, err
	}
	s := domain.Service{Name: f.Application, Image: f.Image, Registry: f.Registry, Command: f.Command, Replicas: 1, Volumes: volumesIn(f.Volumes),
		Network: f.Network, Restart: f.Restart, MemoryMB: f.MemoryMB, CPUs: f.CPUs, Stopped: f.Stopped, Lifecycle: f.Lifecycle.in(),
		RolloutPolicy: domain.RolloutPolicy{ProgressDeadlineSec: f.ProgressDeadline, AutoRollback: f.AutoRollback}}
	s.Env, s.SecretEnv = envIn(f.Env)
	s.Files = filesIn(f.Files)
	if f.Replicas != nil {
		s.Replicas = *f.Replicas
	}
	for _, p := range f.Ports {
		if p.Port > 0 {
			s.Ports = append(s.Ports, domain.ServicePort{Port: p.Port, Target: p.Target, Public: p.Public})
		}
	}
	first := 0
	if len(f.Ports) > 0 {
		first = f.Ports[0].Target
	}
	if h := f.Health; h != nil {
		if h.Readiness == nil && (h.Type != "" || len(h.Command) > 0) {
			h = &Health{Startup: h.Startup, Liveness: h.Liveness, Readiness: &ProbeFile{Type: h.Type, Path: h.Path, Port: h.Port,
				Command: h.Command, InitialDelay: h.InitialDelay, Period: h.Period, Timeout: h.Timeout, FailureThreshold: h.FailureThreshold}}
		}
		s.Health = &domain.ServiceHealth{Path: h.Path, Port: h.Port, Startup: probeIn(h.Startup, first),
			Readiness: probeIn(h.Readiness, first), Liveness: probeIn(h.Liveness, first)}
		if s.Health.Path != "" && s.Health.Port == 0 {
			s.Health.Port = first
		}
	}
	if h := s.Health; first > 0 && (h == nil || (h.Readiness == nil && h.Path == "" && h.Port == 0)) {
		if h == nil {
			s.Health = &domain.ServiceHealth{}
		}
		s.Health.Readiness = &domain.Probe{Type: "tcp", Port: first}
	}
	if err := s.Normalize(); err != nil {
		return domain.Service{}, err
	}
	return s, nil
}

// ExportApplication writes an application as a file.
func ExportApplication(s domain.Service) ([]byte, error) {
	r := s.Replicas
	f := Application{Application: s.Name, Image: s.Image, Registry: s.Registry, Command: s.Command, Replicas: &r, Env: envOut(s.Env, s.SecretEnv), Volumes: volumesOut(s.Volumes),
		Network: s.Network, Restart: s.Restart, MemoryMB: s.MemoryMB, CPUs: s.CPUs, Stopped: s.Stopped, Lifecycle: lifecycleOut(s.Lifecycle),
		ProgressDeadline: s.ProgressDeadlineSec, AutoRollback: s.AutoRollback}
	f.Files = filesOut(s.Files)
	seen := map[int]bool{}
	for _, p := range s.Ports {
		f.Ports = append(f.Ports, Port{Target: p.Target, Port: p.Port, Public: p.Public})
		seen[p.Target] = true
	}
	if h := s.Health; h != nil {
		// Ports only the checks name are reachable through routes only.
		for _, p := range []*domain.Probe{h.Readiness, h.Startup, h.Liveness} {
			if p != nil && p.Port > 0 && !seen[p.Port] {
				f.Ports = append(f.Ports, Port{Target: p.Port})
				seen[p.Port] = true
			}
		}
		out := Health{Startup: probeOut(h.Startup), Liveness: probeOut(h.Liveness)}
		if r := h.Readiness; r != nil {
			switch {
			case r.Type == "tcp" && !r.Timed() && r.Port == f.Ports[0].Target: // the default
			case r.Type == "http" && !r.Timed(): // the short form
				out.Path, out.Port = r.Path, r.Port
			default:
				out.Readiness = probeOut(r)
			}
		}
		if out.Path != "" || out.Port != 0 || out.Startup != nil || out.Readiness != nil || out.Liveness != nil {
			f.Health = &out
		}
	}
	return encode(f)
}

// ParseRoute reads a route file.
func ParseRoute(data []byte) (domain.Route, error) {
	var f RouteFile
	if err := decodeStrict(data, "route", &f); err != nil {
		return domain.Route{}, err
	}
	r := domain.Route{Name: f.Route, Host: f.Host, Path: f.Path, Service: f.To.Application, Port: f.To.Port, App: f.To.App, Panel: f.To.Panel, StripPath: f.StripPath, TLS: f.TLS}
	if err := r.Normalize(); err != nil {
		return domain.Route{}, err
	}
	return r, nil
}

// ExportRoute writes a route as a file.
func ExportRoute(r domain.Route) ([]byte, error) {
	tls := r.TLSMode()
	if tls == domain.TLSAuto {
		tls = "" // the default is left out
	}
	return encode(RouteFile{Route: r.Name, Host: r.Host, Path: r.Path, StripPath: r.StripPath, TLS: tls,
		To: RouteTarget{Application: r.Service, Port: r.Port, App: r.App, Panel: r.Panel}})
}

// ParseJob reads a job file.
func ParseJob(data []byte) (domain.Job, error) {
	var f JobFile
	if err := decodeStrict(data, "job", &f); err != nil {
		return domain.Job{}, err
	}
	j := domain.Job{Name: f.Job, Image: f.Image, Registry: f.Registry, Command: f.Command, Volumes: volumesIn(f.Volumes), Network: f.Network,
		MemoryMB: f.MemoryMB, CPUs: f.CPUs, Schedule: f.Schedule, Paused: f.Paused, TimeoutSec: f.Timeout, Lifecycle: f.Lifecycle.in(),
		Retries: f.Retries, Concurrency: f.Concurrency, HistoryLimit: f.HistoryLimit}
	j.Env, j.SecretEnv = envIn(f.Env)
	j.Files = filesIn(f.Files)
	if err := j.Normalize(); err != nil {
		return domain.Job{}, err
	}
	return j, nil
}

// ExportJob writes a job as a file.
func ExportJob(j domain.Job) ([]byte, error) {
	f := JobFile{Job: j.Name, Image: j.Image, Registry: j.Registry, Command: j.Command, Env: envOut(j.Env, j.SecretEnv), Volumes: volumesOut(j.Volumes), Network: j.Network,
		MemoryMB: j.MemoryMB, CPUs: j.CPUs, Schedule: j.Schedule, Paused: j.Paused, Timeout: j.TimeoutSec, Lifecycle: lifecycleOut(j.Lifecycle),
		Retries: j.Retries, Concurrency: j.Concurrency, HistoryLimit: j.HistoryLimit}
	if f.Concurrency == domain.ConcurrencySkip { // defaults are left out
		f.Concurrency = ""
	}
	if f.HistoryLimit == domain.DefaultJobHistory {
		f.HistoryLimit = 0
	}
	f.Files = filesOut(j.Files)
	return encode(f)
}

// ImageFile is an image capivaraflow builds.
type ImageFile struct {
	Image      string            `yaml:"image"`
	Project    string            `yaml:"project,omitempty"`
	Recipe     *build.Recipe     `yaml:"recipe,omitempty"`
	Dockerfile string            `yaml:"dockerfile,omitempty"`
	Context    *ContextFile      `yaml:"context,omitempty"`
	Args       map[string]string `yaml:"args,omitempty"`
}

// ContextFile is the folder of a volume COPY reads from.
type ContextFile struct {
	Volume     string `yaml:"volume"`
	Path       string `yaml:"path,omitempty"`
	Dockerfile string `yaml:"dockerfile,omitempty"`
}

// ParseImage reads an image file and checks its recipe or Dockerfile.
func ParseImage(data []byte) (domain.ImageBuild, error) {
	var f ImageFile
	if err := decodeStrict(data, "image", &f); err != nil {
		return domain.ImageBuild{}, err
	}
	b := domain.ImageBuild{Name: f.Image, Dockerfile: f.Dockerfile, Args: f.Args}
	if f.Recipe != nil {
		if _, err := f.Recipe.Plan(); err != nil {
			return b, err
		}
		raw, err := yaml.Marshal(f.Recipe)
		if err != nil {
			return b, err
		}
		b.Recipe = string(raw)
	}
	if f.Dockerfile != "" {
		if _, err := build.ParseDockerfile([]byte(f.Dockerfile)); err != nil {
			return b, fmt.Errorf("dockerfile: %w", err)
		}
	}
	if f.Context != nil {
		b.Context = &domain.BuildContext{Volume: f.Context.Volume, Path: f.Context.Path, Dockerfile: f.Context.Dockerfile}
	}
	if err := b.Normalize(); err != nil {
		return b, err
	}
	return b, nil
}

// ExportImage writes an image definition as a file.
func ExportImage(b domain.ImageBuild) ([]byte, error) {
	f := ImageFile{Image: b.Name, Dockerfile: b.Dockerfile, Args: b.Args}
	if b.Recipe != "" {
		_, r, err := build.ParseRecipe([]byte(b.Recipe))
		if err != nil {
			return nil, err
		}
		f.Recipe = &r
	}
	if b.Context != nil {
		f.Context = &ContextFile{Volume: b.Context.Volume, Path: b.Context.Path, Dockerfile: b.Context.Dockerfile}
	}
	return encode(f)
}

// InfraReference explains the infrastructure files.
const InfraReference = `INFRASTRUCTURE FILES

Applications, routes and jobs can be kept as YAML files and applied with
"capi apply -f FILE" (also the MCP apply tool). Applying the same file
again changes nothing; a changed file updates the resource in place. The first
key names the kind and the resource (lowercase letters, digits and dashes).

Every file can say which project the resource belongs to:

  project: Web shop               # optional, by name; export writes it back

Without project: an existing resource stays where it is and a new one is in no
project. Names are unique in the workspace whatever the project, so a move
changes nothing that reaches a resource by its name (networks, routes, volume
mounts, steps).

APPLICATION: a service capivaraflow keeps running (restarts, rolling updates)

  application: web                # name
  image: nginx:1.27-alpine        # required
  registry: ghcr-deploy           # optional; see PRIVATE IMAGES (usually not needed)
  command: [nginx, -g, "daemon off;"]   # optional, replaces the image's command
  replicas: 2                     # copies running at once (default 1)
  ports:
    - target: 80                  # port the app listens on in its containers
      port: 8080                  # optional: also publish it on the server
      public: false               # true: on all interfaces, not only 127.0.0.1
  health: { path: /health }       # optional: ready when GET path answers 2xx/3xx;
                                  # without it, ready when the first port accepts
                                  # connections: right for a database or anything
                                  # that does not speak HTTP (leave health out).
                                  # One other check can go straight under health:
                                  # health: { type: exec, command: [pg_isready] }
  env: { MODE: production }
  volumes:
    - { source: web-data, target: /data }   # a name is a volume of the workspace; /a/path is a
                                            # server folder (system workspace only)
  network: private                # private: internet, and the workspace's applications
                                  # and jobs by name (http://web:80); isolated: no
                                  # network; host: the server's own network
                                  # (system workspace only)
  restart: always                 # always | on-failure | never
  memory_mb: 256                  # per copy, optional
  cpus: 0.5                       # per copy, optional
  stopped: false
  files: [...]                    # optional; see CONFIGURATION AND SECRETS
  stop_signal: SIGTERM            # optional: sent first to stop a copy (default: the
                                  # image's STOPSIGNAL, else SIGTERM)
  stop_timeout_seconds: 30        # optional: then killed after this (default 10)
  log_max_size_mb: 10             # optional: each copy's log rotates at this size
  log_max_files: 3                # optional: rotated files kept
  progress_deadline_seconds: 600  # optional: an update fails when no new copy gets
                                  # ready for this long (default 600), or when its
                                  # copies keep crashing
  auto_rollback: true             # default: a failed update goes back to the last
                                  # revision that worked; false keeps it (failed)

  Every change to what the copies run is a numbered revision (the last 10 are
  kept): "capi infra apps history web", "capi infra apps rollback web".

  Health checks, in full (each optional; like Kubernetes probes):

  health:
    startup:                      # until it passes once, the others wait; after
                                  # failure_threshold failures the copy is restarted
      type: exec                  # http (path, port) | tcp (port) | exec (command)
      command: [cat, /tmp/started]   # runs in the container; exit code 0 passes
      period_seconds: 2
      failure_threshold: 30       # here: up to a minute to start
    readiness:                    # copies that fail it get no traffic
      type: http
      path: /ready                # any 2xx or 3xx answer passes
      port: 80                    # a container port; default the first one
    liveness:                     # a copy that fails it is restarted
      type: tcp
      port: 80
      initial_delay_seconds: 10   # wait after the copy starts (default 0)
      period_seconds: 10          # how often (default 5)
      timeout_seconds: 3          # per check (default 3)
      failure_threshold: 3        # failures in a row before acting (default 3)

  "health: { path: /health, port: 80 }" is the short form of an http readiness
  check. Restarts caused by checks count toward the restart backoff and show
  in the application's status.

ROUTE: gives an application or an app an address

  route: shop
  host: shop.example.com          # required: a domain pointed at this server
  path: /                         # optional prefix on that domain: /blog also takes /blog/post
  to: { application: web, port: 80 }   # or: to: { app: landing }  (an app's short name); the system workspace also has to: { panel: true }
  strip_path: false               # true: /shop/cart reaches the app as /cart
  tls: auto                       # with a host: auto (default) | manual | off

  Point the domain's DNS to this server. tls applies to the public listeners
  (http_addr, https_addr): auto gets a certificate from the ACME CA when
  acme.enabled is set (capivaraflow's own certificate is used instead when it
  covers the domain), manual always uses capivaraflow's certificate (tls.cert_file),
  off serves plain HTTP without a redirect. HTTP requests to auto and manual
  routes are redirected to HTTPS. Every route needs a host: a domain of your
  own, or a name under the server's (shop.<name>) when the server has one
  from Settings > Domain and HTTPS, which shares its certificate.

JOB: a container that runs until it finishes

  job: render-video
  image: ghcr.io/me/render:1
  registry: ghcr-deploy           # optional; see PRIVATE IMAGES
  command: [python, render.py]
  env: { QUALITY: high }
  volumes: [{ source: videos, target: /work }]
  network: private                # default; it reaches the internet and the applications
  schedule: "0 * * * *"           # optional cron: here every hour
  paused: false                   # true keeps the schedule from starting runs
  timeout_seconds: 3600           # stopped after this (default one hour)
  retries: 3                      # a failed run is tried again up to 3 times (default 0)
  concurrency: skip               # a scheduled run while one runs: skip (default),
                                  # queue (starts after it; at most one waits) or
                                  # replace (stops it, then starts)
  history_limit: 50               # runs kept (default 50, at most 1000)
  memory_mb: 1024
  cpus: 2
  files: [...]                    # optional; see CONFIGURATION AND SECRETS
  stop_signal: SIGINT             # optional, like applications: how a run is
  stop_timeout_seconds: 60        # stopped (time limit or Stop) and its grace period
  log_max_size_mb: 10             # optional: log rotation of each run
  log_max_files: 3

  A workflow runs a job with the "Run job" step (job.run): {"job": "render-video",
  "env": {"VIDEO_ID": "{{ $json.id }}"}}; by default it waits and passes on
  {status, exitCode, output}. Jobs and applications share files through volumes.

  Retries: a run that fails (non-zero exit, time limit, start error) is tried
  again after 10s, 20s, 40s… (doubling, at most 5 minutes). A run stopped by
  hand is not. Each attempt is its own run, "attempt 2/4", linked to the first;
  the Run job step waits for the last one. concurrency applies to scheduled
  runs only: runs started by hand or by a workflow always start, beside any
  run in progress.

CONFIGURATION AND SECRETS (applications and jobs)

  An env value can come from a field of a connection (Settings > Connections),
  and files can be written into every container before it starts:

  env:
    MODE: production
    DB_PASSWORD: { secret: main-db, key: password }   # connection name, field
  files:
    - path: /etc/app/config.yaml  # text kept in the definition
      content: |
        level: info
      mode: "0644"                # optional, octal (default 0644)
    - path: db-password           # a bare name goes to /run/secrets/db-password
      secret: main-db
      key: password               # mode defaults to 0400

  Values are read from the vault when a container starts: the definition, the
  export and the audit log only hold connection and field names. Editing a
  referenced connection, or the env and files, replaces the application's
  copies one by one. Only workspace owners and admins (who manage
  connections) can add a reference; a connection in use cannot be deleted or
  renamed. Files hold at most 1 MB of text together; use a volume for more.
  The assistant may propose a reference: that change is always shown to a
  person, and only an owner or admin can approve it.

  A database for a workflow: one connection serves both sides. Create the
  connection (postgres or mysql) with the application's name as host and the
  container's port (5432, 3306), give its password to the container as above
  (POSTGRES_PASSWORD: { secret: NAME, key: password }), and use the same
  connection in the SQL steps: they reach the application by its name, so no
  port needs publishing on the server.

PRIVATE IMAGES (applications, jobs and image builds)

  Add a "Container registry" connection (server, username, password or token)
  to the workspace: images from that registry are then pulled with its login,
  with nothing to write in the file. docker.io, index.docker.io and an empty
  server all mean Docker Hub; a port is part of the host (localhost:5000).
  When two connections are for the same registry the first by name is used;
  pick one instead with:

  registry: ghcr-deploy           # optional: the connection to pull image with

  It must be a registry connection for the image's registry (a login is never
  sent to another one), and it cannot be deleted while in use. A pull the
  registry refuses says which host needs a connection.

IMAGE: an image capivaraflow builds, used by applications and jobs as local/NAME

  image: video-tools              # used as image: local/video-tools
  recipe:                         # what the image needs (or dockerfile: | ...)
    from: python:3.12-slim        # the image to start from
    packages: [ffmpeg]            # system packages (apt-get, apk or dnf)
    pip: [kokoro, soundfile]      # Python packages
    npm: ["@remotion/cli"]        # Node packages, installed globally
    env: { PYTHONUNBUFFERED: "1" }
    workdir: /app
    copy: [{ from: voice, to: /app }]   # from the build context
    files: { /app/settings.json: '{"voice": "pf_dora"}' }
    run: ["python3 -c 'import kokoro'"]  # shell commands, after the installs
    user: app                     # optional; installs run as root
    expose: [8080]
    cmd: [python3, server.py]
    stopSignal: SIGQUIT           # optional; what stops its containers (default SIGTERM)
  context: { volume: sources, path: video }  # optional: files COPY reads
  # or build from a Dockerfile kept with those files (a repository's own, put
  # there by the "Get the code" step), with no recipe: or dockerfile: above:
  # context: { volume: shop-src, path: src, dockerfile: Dockerfile }
  # Such an image is built by the "Build image" step or by hand, not on apply.
  args: { VERSION: "1.2" }        # Dockerfile ARG values

  Applying builds the image when its definition changed (unchanged steps come
  from the cache); the build runs in the background, see its status and log.
  Download what the image needs at build time: applications and jobs then
  start at once and need no network to install anything.
`

// FileProject is the project an app or infrastructure file names (project:, by
// name), or "" when it names none.
func FileProject(data []byte) string {
	var top struct {
		Project string `yaml:"project"`
	}
	if yaml.Unmarshal(data, &top) != nil {
		return ""
	}
	return strings.TrimSpace(top.Project)
}

// WithProject writes project: NAME into an exported infrastructure file,
// right under its first line (the kind and name); "" leaves it as it is.
func WithProject(data []byte, project string) []byte {
	if project == "" {
		return data
	}
	line, err := yaml.Marshal(map[string]string{"project": project})
	if err != nil {
		return data
	}
	first, rest, _ := bytes.Cut(data, []byte("\n"))
	out := append(append(append([]byte{}, first...), '\n'), line...)
	return append(out, rest...)
}

// NormalizeInfra parses an application, route or job file and writes it
// back the way Export does, so two files can be compared line by line. The
// project it names is kept.
func NormalizeInfra(data []byte) ([]byte, error) {
	out, err := normalizeInfra(data)
	if err != nil {
		return nil, err
	}
	return WithProject(out, FileProject(data)), nil
}

func normalizeInfra(data []byte) ([]byte, error) {
	kind, err := Kind(data)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "application":
		s, err := ParseApplication(data)
		if err != nil {
			return nil, err
		}
		return ExportApplication(s)
	case "route":
		r, err := ParseRoute(data)
		if err != nil {
			return nil, err
		}
		return ExportRoute(r)
	case "job":
		j, err := ParseJob(data)
		if err != nil {
			return nil, err
		}
		return ExportJob(j)
	case "image":
		b, err := ParseImage(data)
		if err != nil {
			return nil, err
		}
		return ExportImage(b)
	}
	return nil, fmt.Errorf("%s is not an infrastructure file", kind)
}
