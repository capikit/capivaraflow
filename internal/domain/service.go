package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Service is a long-running workload llmflow keeps in its desired state, a
// simplified Kubernetes Deployment plus Service: N replicas of an image,
// restarted when they fail, replaced one by one when the spec changes, and
// reachable on stable ports that llmflow balances across the replicas.
type Service struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspaceId"`
	ProjectID   string            `json:"projectId"`
	WorkflowID  string            `json:"workflowId,omitempty"` // the workflow that last applied it
	Name        string            `json:"name"`
	Image       string            `json:"image"`
	Command     []string          `json:"command,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Ports       []ServicePort     `json:"ports,omitempty"`
	Volumes     []ServiceVolume   `json:"volumes,omitempty"`
	// Network: "private" is the workspace's network (internet, other
	// applications and jobs by name); "isolated" none; "host" the server's.
	Network  string  `json:"network"`
	Replicas int     `json:"replicas"`
	MemoryMB int64   `json:"memoryMb,omitempty"`
	CPUs     float64 `json:"cpus,omitempty"`
	Restart  string  `json:"restart"` // always | on-failure | never
	Stopped  bool    `json:"stopped"`
	// Health says how to tell that a replica works; nil checks that its first
	// port accepts connections (or only that it keeps running, without ports).
	Health *ServiceHealth `json:"health,omitempty"`
	// RestartedAt forces a rolling restart when changed.
	RestartedAt *time.Time `json:"restartedAt,omitempty"`
	CreatedBy   string     `json:"createdBy,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	// SecretEnv are variables whose values come from connections, read
	// when a replica starts; Files are written into each replica (see
	// config.go). Neither ever holds a secret value.
	SecretEnv map[string]SecretRef `json:"secretEnv,omitempty"`
	Files     []ConfigFile         `json:"files,omitempty"`
}

// ServicePort publishes a container port on a stable server port.
type ServicePort struct {
	Port   int  `json:"port"`   // on the server
	Target int  `json:"target"` // in the containers
	Public bool `json:"public"` // listen on all interfaces, not only 127.0.0.1
}

// ServiceHealth is a readiness check: an HTTP GET to Path (any 2xx or 3xx
// answer passes) or, without a path, a TCP connection, on a container port.
type ServiceHealth struct {
	Path string `json:"path,omitempty"`
	Port int    `json:"port,omitempty"` // container port; default the first port's target
}

// ServiceVolume keeps data across replicas and updates.
type ServiceVolume struct {
	Source   string `json:"source"` // volume name or absolute server path
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// ServiceStatus is the observed state.
type ServiceStatus struct {
	Desired   int               `json:"desired"`
	Ready     int               `json:"ready"`
	Updating  bool              `json:"updating"`
	Restarts  int               `json:"restarts"`
	LastError string            `json:"lastError,omitempty"`
	Replicas  []ServiceReplica  `json:"replicas"`
	Endpoints []ServiceEndpoint `json:"endpoints"`
}

// ServiceReplica is one container of a service.
type ServiceReplica struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	State     string     `json:"state"`
	Current   bool       `json:"current"` // runs the latest spec
	Ready     bool       `json:"ready"`   // running for a while and passing its health check
	ExitCode  int        `json:"exitCode"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
}

// ServiceEndpoint is where a service port listens.
type ServiceEndpoint struct {
	Address string `json:"address"`
	Target  int    `json:"target"`
	Error   string `json:"error,omitempty"`
}

var serviceNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Normalize fills defaults and validates.
func (s *Service) Normalize() error {
	s.Name = strings.ToLower(strings.TrimSpace(s.Name))
	if !serviceNameRe.MatchString(s.Name) {
		return Invalid("name", "use lowercase letters, digits and dashes (like web or api-v2)")
	}
	if s.Image = strings.TrimSpace(s.Image); s.Image == "" {
		return Invalid("image", "set the image, e.g. nginx:1.27-alpine")
	}
	if s.Network == "" {
		s.Network = "private"
	}
	if s.Network != "private" && s.Network != "isolated" && s.Network != "host" {
		return Invalid("network", "use private, isolated or host")
	}
	if s.Restart == "" {
		s.Restart = "always"
	}
	if s.Restart != "always" && s.Restart != "on-failure" && s.Restart != "never" {
		return Invalid("restart", "use always, on-failure or never")
	}
	if s.Replicas < 0 || s.Replicas > 50 {
		return Invalid("replicas", "between 0 and 50")
	}
	if s.Network == "host" && s.Replicas > 1 && len(s.Ports) > 0 {
		return Invalid("replicas", "with the server network every replica would listen on the same port; use the private network to run several")
	}
	seen := map[int]bool{}
	for _, p := range s.Ports {
		if p.Port < 1 || p.Port > 65535 || p.Target < 1 || p.Target > 65535 {
			return Invalid("ports", "ports go from 1 to 65535")
		}
		if seen[p.Port] {
			return Invalid("ports", fmt.Sprintf("port %d is listed twice", p.Port))
		}
		if s.Network == "host" && p.Port == p.Target {
			return Invalid("ports", fmt.Sprintf("with the server network the container already listens on %d; publish a different server port or use the private network", p.Port))
		}
		seen[p.Port] = true
	}
	if h := s.Health; h != nil {
		if h.Path != "" && !strings.HasPrefix(h.Path, "/") {
			return Invalid("health", "the health check path starts with /, like /health")
		}
		if h.Port == 0 && len(s.Ports) > 0 {
			h.Port = s.Ports[0].Target
		}
		if h.Port < 0 || h.Port > 65535 || (h.Port == 0 && h.Path != "") {
			return Invalid("health", "say which container port the health check uses")
		}
	}
	for _, v := range s.Volumes {
		if v.Source == "" || !strings.HasPrefix(v.Target, "/") {
			return Invalid("volumes", "each volume needs a source and an absolute path in the container")
		}
	}
	if err := normalizeConfig(s.Env, s.SecretEnv, s.Files); err != nil {
		return err
	}
	return nil
}

// SpecHash identifies what the containers run; a change means a rolling update.
func (s Service) SpecHash() string {
	b, _ := json.Marshal(struct {
		Image       string
		Command     []string
		Env         map[string]string
		Targets     []int
		Volumes     []ServiceVolume
		Network     string
		MemoryMB    int64
		CPUs        float64
		RestartedAt *time.Time
		// NetGen 2: private became the workspace's network (internet,
		// names), so containers made before move to it.
		NetGen int
	}{s.Image, s.Command, s.Env, targets(s.Ports), s.Volumes, s.Network, s.MemoryMB, s.CPUs, s.RestartedAt, 2})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func targets(ps []ServicePort) []int {
	out := make([]int, len(ps))
	for i, p := range ps {
		out[i] = p.Target
	}
	return out
}

// SameDesired reports whether applying b over a changes nothing.
func (s Service) SameDesired(b Service) bool {
	ja, _ := json.Marshal(desiredView(s))
	jb, _ := json.Marshal(desiredView(b))
	return string(ja) == string(jb) && configKey(s.SecretEnv, s.Files) == configKey(b.SecretEnv, b.Files)
}

func desiredView(s Service) any {
	return struct {
		Hash     string
		Ports    []ServicePort
		Replicas int
		Restart  string
		Stopped  bool
		Health   *ServiceHealth
	}{s.SpecHash(), s.Ports, s.Replicas, s.Restart, s.Stopped, s.Health}
}
