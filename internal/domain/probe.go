package domain

import (
	"fmt"
	"strings"

	"capivaraflow/internal/container/signals"
)

// Probe is one health check of an application's replicas, the way a
// Kubernetes probe is: an HTTP GET (any 2xx or 3xx answer passes), a TCP
// connection, or a command run inside the container (exit code 0 passes),
// tried every PeriodSec after InitialDelaySec, and acted on after
// FailureThreshold failures in a row. Zero timings mean the defaults.
type Probe struct {
	Type    string   `json:"type,omitempty"` // http | tcp | exec; inferred from the other fields when empty
	Path    string   `json:"path,omitempty"` // http
	Port    int      `json:"port,omitempty"` // http and tcp: a container port; default the first port's target
	Command []string `json:"command,omitempty"`
	// InitialDelaySec waits this long after the replica starts before the
	// first check.
	InitialDelaySec int `json:"initialDelaySec,omitempty"`
	PeriodSec       int `json:"periodSec,omitempty"`  // default DefaultProbePeriod
	TimeoutSec      int `json:"timeoutSec,omitempty"` // default DefaultProbeTimeout
	// FailureThreshold is how many failures in a row count: the replica
	// stops taking traffic (readiness) or is restarted (startup, liveness).
	FailureThreshold int `json:"failureThreshold,omitempty"` // default DefaultProbeFailures
}

// Probe defaults. The period matches the orchestrator's own pace; the
// timeout is the one capivaraflow always used for its readiness check.
const (
	DefaultProbePeriod   = 5
	DefaultProbeTimeout  = 3
	DefaultProbeFailures = 3
)

// Period, Timeout and Failures resolve the defaults.
func (p Probe) Period() int   { return positiveOr(p.PeriodSec, DefaultProbePeriod) }
func (p Probe) Timeout() int  { return positiveOr(p.TimeoutSec, DefaultProbeTimeout) }
func (p Probe) Failures() int { return positiveOr(p.FailureThreshold, DefaultProbeFailures) }

// Timed reports whether any timing differs from the defaults.
func (p Probe) Timed() bool {
	return p.InitialDelaySec != 0 || p.PeriodSec != 0 || p.TimeoutSec != 0 || p.FailureThreshold != 0
}

func positiveOr(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}

// normalize infers the type, fills the port and validates; which names the
// check in errors ("readiness").
func (p *Probe) normalize(which string, firstPort int) error {
	field := "health." + which
	if p.Type == "" {
		switch {
		case len(p.Command) > 0:
			p.Type = "exec"
		case p.Path != "":
			p.Type = "http"
		default:
			p.Type = "tcp"
		}
	}
	switch p.Type {
	case "http", "tcp":
		if p.Type == "http" && !strings.HasPrefix(p.Path, "/") {
			return Invalid(field, "the "+which+" check path starts with /, like /health")
		}
		if p.Type == "tcp" {
			p.Path = ""
		}
		if p.Port == 0 {
			p.Port = firstPort
		}
		if p.Port < 1 || p.Port > 65535 {
			return Invalid(field, "say which container port the "+which+" check uses")
		}
		p.Command = nil
	case "exec":
		if len(p.Command) == 0 || strings.TrimSpace(p.Command[0]) == "" {
			return Invalid(field, "give the command the "+which+" check runs in the container")
		}
		p.Path, p.Port = "", 0
	default:
		return Invalid(field, "the "+which+" check type is http, tcp or exec")
	}
	for _, v := range []struct {
		name     string
		val, max int
	}{{"initialDelaySec", p.InitialDelaySec, 3600}, {"periodSec", p.PeriodSec, 3600}, {"timeoutSec", p.TimeoutSec, 3600}, {"failureThreshold", p.FailureThreshold, 1000}} {
		if v.val < 0 || v.val > v.max {
			return Invalid(field, fmt.Sprintf("%s goes from 0 (the default) to %d", v.name, v.max))
		}
	}
	return nil
}

// normalize turns the old one-check form (path and port: a readiness
// check) into Readiness and checks every probe.
func (h *ServiceHealth) normalize(firstPort int) error {
	if (h.Path != "" || h.Port != 0) && h.Readiness == nil {
		h.Readiness = &Probe{Path: h.Path, Port: h.Port}
	}
	h.Path, h.Port = "", 0
	for _, p := range []struct {
		name  string
		probe *Probe
	}{{"startup", h.Startup}, {"readiness", h.Readiness}, {"liveness", h.Liveness}} {
		if p.probe != nil {
			if err := p.probe.normalize(p.name, firstPort); err != nil {
				return err
			}
		}
	}
	return nil
}

// Probes returns the checks the orchestrator runs on each replica. Without
// a readiness check, a replica is ready when its first port accepts
// connections (or, without ports, once it keeps running).
func (s Service) Probes() (startup, readiness, liveness *Probe) {
	if h := s.Health; h != nil {
		startup, readiness, liveness = h.Startup, h.Readiness, h.Liveness
	}
	if readiness == nil && len(s.Ports) > 0 {
		readiness = &Probe{Type: "tcp", Port: s.Ports[0].Target}
	}
	return
}

// Lifecycle says how an application's or job's containers stop and how
// much output they keep. Empty values use the engine's defaults (the
// image's STOPSIGNAL or SIGTERM, 10 seconds, 10 MB × 3 log files).
type Lifecycle struct {
	// StopSignal is sent first to stop a container ("SIGQUIT", "quit", "3").
	StopSignal string `json:"stopSignal,omitempty"`
	// StopTimeoutSec is the grace period before a container still running
	// after its stop signal is killed (Kubernetes' terminationGracePeriodSeconds).
	StopTimeoutSec int `json:"stopTimeoutSec,omitempty"`
	// LogMaxSizeMB rotates a container's log at this size; LogMaxFiles
	// files are kept.
	LogMaxSizeMB int64 `json:"logMaxSizeMb,omitempty"`
	LogMaxFiles  int   `json:"logMaxFiles,omitempty"`
}

func (l *Lifecycle) normalize() error {
	if l.StopSignal = strings.TrimSpace(l.StopSignal); l.StopSignal != "" {
		name, err := signals.Normalize(l.StopSignal)
		if err != nil {
			return Invalid("stopSignal", "use a signal name or number, like SIGTERM, quit or 3")
		}
		l.StopSignal = name
	}
	if l.StopTimeoutSec < 0 || l.StopTimeoutSec > 3600 {
		return Invalid("stopTimeoutSec", "between 0 (the default, 10 seconds) and 3600 seconds")
	}
	if l.LogMaxSizeMB < 0 || l.LogMaxSizeMB > 1024 {
		return Invalid("logMaxSizeMb", "between 0 (the default, 10 MB) and 1024 MB")
	}
	if l.LogMaxFiles < 0 || l.LogMaxFiles > 20 {
		return Invalid("logMaxFiles", "between 0 (the default, 3) and 20 files")
	}
	return nil
}
