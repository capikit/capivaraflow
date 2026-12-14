package manifest

import (
	"bytes"
	"fmt"
	"llmflow/internal/build"

	"go.yaml.in/yaml/v3"

	"llmflow/internal/domain"
)

// Infrastructure files: an application, a route or a job. Like the other
// files, the first key names the kind and the resource:
//
//	application: web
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
	Image       string              `yaml:"image"`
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
}

// Port is a container port, published on the server when Port is set.
type Port struct {
	Target int  `yaml:"target"`
	Port   int  `yaml:"port,omitempty"`
	Public bool `yaml:"public,omitempty"`
}

// Health is an application's readiness check.
type Health struct {
	Path string `yaml:"path,omitempty"`
	Port int    `yaml:"port,omitempty"`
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
}

// JobFile is a job file.
type JobFile struct {
	Job      string              `yaml:"job"`
	Image    string              `yaml:"image"`
	Command  []string            `yaml:"command,omitempty"`
	Env      map[string]EnvValue `yaml:"env,omitempty"`
	Volumes  []Volume            `yaml:"volumes,omitempty"`
	Network  string              `yaml:"network,omitempty"`
	MemoryMB int64               `yaml:"memory_mb,omitempty"`
	CPUs     float64             `yaml:"cpus,omitempty"`
	Schedule string              `yaml:"schedule,omitempty"`
	Paused   bool                `yaml:"paused,omitempty"`
	Timeout  int                 `yaml:"timeout_seconds,omitempty"`
	Files    []File              `yaml:"files,omitempty"`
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
// are reachable only through routes; the health check defaults to the first.
func ParseApplication(data []byte) (domain.Service, error) {
	var f Application
	if err := decodeStrict(data, "application", &f); err != nil {
		return domain.Service{}, err
	}
	s := domain.Service{Name: f.Application, Image: f.Image, Command: f.Command, Replicas: 1, Volumes: volumesIn(f.Volumes),
		Network: f.Network, Restart: f.Restart, MemoryMB: f.MemoryMB, CPUs: f.CPUs, Stopped: f.Stopped}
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
	switch {
	case f.Health != nil:
		s.Health = &domain.ServiceHealth{Path: f.Health.Path, Port: f.Health.Port}
		if s.Health.Port == 0 && len(f.Ports) > 0 {
			s.Health.Port = f.Ports[0].Target
		}
	case len(f.Ports) > 0:
		s.Health = &domain.ServiceHealth{Port: f.Ports[0].Target}
	}
	if err := s.Normalize(); err != nil {
		return domain.Service{}, err
	}
	return s, nil
}

// ExportApplication writes an application as a file.
func ExportApplication(s domain.Service) ([]byte, error) {
	r := s.Replicas
	f := Application{Application: s.Name, Image: s.Image, Command: s.Command, Replicas: &r, Env: envOut(s.Env, s.SecretEnv), Volumes: volumesOut(s.Volumes),
		Network: s.Network, Restart: s.Restart, MemoryMB: s.MemoryMB, CPUs: s.CPUs, Stopped: s.Stopped}
	f.Files = filesOut(s.Files)
	seen := map[int]bool{}
	for _, p := range s.Ports {
		f.Ports = append(f.Ports, Port{Target: p.Target, Port: p.Port, Public: p.Public})
		seen[p.Target] = true
	}
	if h := s.Health; h != nil {
		if h.Port > 0 && !seen[h.Port] {
			f.Ports = append(f.Ports, Port{Target: h.Port}) // reachable through routes only
		}
		if h.Path != "" {
			f.Health = &Health{Path: h.Path, Port: h.Port}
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
	r := domain.Route{Name: f.Route, Host: f.Host, Path: f.Path, Service: f.To.Application, Port: f.To.Port, App: f.To.App, StripPath: f.StripPath, TLS: f.TLS}
	if err := r.Normalize(); err != nil {
		return domain.Route{}, err
	}
	return r, nil
}

// ExportRoute writes a route as a file.
func ExportRoute(r domain.Route) ([]byte, error) {
	tls := r.TLSMode()
	if tls == domain.TLSAuto || r.Host == "" {
		tls = "" // the default is left out
	}
	return encode(RouteFile{Route: r.Name, Host: r.Host, Path: r.Path, StripPath: r.StripPath, TLS: tls,
		To: RouteTarget{Application: r.Service, Port: r.Port, App: r.App}})
}

// ParseJob reads a job file.
func ParseJob(data []byte) (domain.Job, error) {
	var f JobFile
	if err := decodeStrict(data, "job", &f); err != nil {
		return domain.Job{}, err
	}
	j := domain.Job{Name: f.Job, Image: f.Image, Command: f.Command, Volumes: volumesIn(f.Volumes), Network: f.Network,
		MemoryMB: f.MemoryMB, CPUs: f.CPUs, Schedule: f.Schedule, Paused: f.Paused, TimeoutSec: f.Timeout}
	j.Env, j.SecretEnv = envIn(f.Env)
	j.Files = filesIn(f.Files)
	if err := j.Normalize(); err != nil {
		return domain.Job{}, err
	}
	return j, nil
}

// ExportJob writes a job as a file.
func ExportJob(j domain.Job) ([]byte, error) {
	f := JobFile{Job: j.Name, Image: j.Image, Command: j.Command, Env: envOut(j.Env, j.SecretEnv), Volumes: volumesOut(j.Volumes), Network: j.Network,
		MemoryMB: j.MemoryMB, CPUs: j.CPUs, Schedule: j.Schedule, Paused: j.Paused, Timeout: j.TimeoutSec}
	f.Files = filesOut(j.Files)
	return encode(f)
}

// ImageFile is an image llmflow builds.
type ImageFile struct {
	Image      string            `yaml:"image"`
	Recipe     *build.Recipe     `yaml:"recipe,omitempty"`
	Dockerfile string            `yaml:"dockerfile,omitempty"`
	Context    *ContextFile      `yaml:"context,omitempty"`
	Args       map[string]string `yaml:"args,omitempty"`
}

// ContextFile is the folder of a volume COPY reads from.
type ContextFile struct {
	Volume string `yaml:"volume"`
	Path   string `yaml:"path,omitempty"`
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
		b.Context = &domain.BuildContext{Volume: f.Context.Volume, Path: f.Context.Path}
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
		f.Context = &ContextFile{Volume: b.Context.Volume, Path: b.Context.Path}
	}
	return encode(f)
}

// InfraReference explains the infrastructure files.
const InfraReference = `INFRASTRUCTURE FILES

Applications, routes and jobs can be kept as YAML files and applied with
"llmflow ctl apply -f FILE" (also the MCP apply tool). Applying the same file
again changes nothing; a changed file updates the resource in place. The first
key names the kind and the resource (lowercase letters, digits and dashes).

APPLICATION: a service llmflow keeps running (restarts, rolling updates)

  application: web                # name
  image: nginx:1.27-alpine        # required
  command: [nginx, -g, "daemon off;"]   # optional, replaces the image's command
  replicas: 2                     # copies running at once (default 1)
  ports:
    - target: 80                  # port the app listens on in its containers
      port: 8080                  # optional: also publish it on the server
      public: false               # true: on all interfaces, not only 127.0.0.1
  health: { path: /health }       # optional: ready when GET path answers 2xx/3xx;
                                  # without it, ready when the first port accepts
  env: { MODE: production }
  volumes:
    - { source: web-data, target: /data }   # a name is a volume; /a/path is a server folder
  network: private                # private: internet, and the workspace's applications
                                  # and jobs by name (http://web:80); isolated: no
                                  # network; host: the server's own network
  restart: always                 # always | on-failure | never
  memory_mb: 256                  # per copy, optional
  cpus: 0.5                       # per copy, optional
  stopped: false
  files: [...]                    # optional; see CONFIGURATION AND SECRETS

ROUTE: gives an application or an app an address

  route: shop
  host: shop.example.com          # optional; without it, path must not be / or
                                  # one of llmflow's own (/api, /apps, /login...)
  path: /                         # prefix: /shop also takes /shop/cart
  to: { application: web, port: 80 }   # or: to: { app: landing }  (an app slug)
  strip_path: false               # true: /shop/cart reaches the app as /cart
  tls: auto                       # with a host: auto (default) | manual | off

  Point the domain's DNS to this server. tls applies to the public listeners
  (http_addr, https_addr): auto gets a certificate from the ACME CA when
  acme.enabled is set (llmflow's own certificate is used instead when it
  covers the domain), manual always uses llmflow's certificate (tls.cert_file),
  off serves plain HTTP without a redirect. HTTP requests to auto and manual
  routes are redirected to HTTPS. A route without a host has no tls: it is
  served only beside llmflow (address and port, or public_host).

JOB: a container that runs until it finishes

  job: render-video
  image: ghcr.io/me/render:1
  command: [python, render.py]
  env: { QUALITY: high }
  volumes: [{ source: videos, target: /work }]
  network: private                # default; it reaches the internet and the applications
  schedule: "0 * * * *"           # optional cron: here every hour
  paused: false                   # true keeps the schedule from starting runs
  timeout_seconds: 3600           # stopped after this (default one hour)
  memory_mb: 1024
  cpus: 2
  files: [...]                    # optional; see CONFIGURATION AND SECRETS

  A workflow runs a job with the "Run job" step (job.run): {"job": "render-video",
  "env": {"VIDEO_ID": "{{ $json.id }}"}}; by default it waits and passes on
  {status, exitCode, output}. Jobs and applications share files through volumes.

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

IMAGE: an image llmflow builds, used by applications and jobs as local/NAME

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
  args: { VERSION: "1.2" }        # Dockerfile ARG values

  Applying builds the image when its definition changed (unchanged steps come
  from the cache); the build runs in the background, see its status and log.
  Download what the image needs at build time: applications and jobs then
  start at once and need no network to install anything.
`

// NormalizeInfra parses an application, route or job file and writes it
// back the way Export does, so two files can be compared line by line.
func NormalizeInfra(data []byte) ([]byte, error) {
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
