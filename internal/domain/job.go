package domain

import (
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Job is a container that runs until it finishes: on demand, on a
// schedule, or from a workflow. A Kubernetes Job or CronJob, simplified.
// Volumes let several jobs (and services) share files.
type Job struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	// Registry: the registry connection to pull Image with, as for
	// applications; empty picks the one for the image's registry.
	Registry string            `json:"registry,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Volumes  []ServiceVolume   `json:"volumes,omitempty"`
	// Network: "private" is the workspace's network (internet, and the
	// workspace's applications by name); "isolated" has no network at all;
	// "host" shares the server's network.
	Network  string  `json:"network"`
	MemoryMB int64   `json:"memoryMb,omitempty"`
	CPUs     float64 `json:"cpus,omitempty"`
	// Schedule is a cron expression (5 fields); empty runs only on demand.
	Schedule string `json:"schedule,omitempty"`
	// Paused keeps the schedule from starting runs.
	Paused     bool      `json:"paused,omitempty"`
	TimeoutSec int       `json:"timeoutSec"`
	CreatedBy  string    `json:"createdBy,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	// SecretEnv and Files: configuration and secrets, as for applications.
	SecretEnv map[string]SecretRef `json:"secretEnv,omitempty"`
	Files     []ConfigFile         `json:"files,omitempty"`
	// Lifecycle: stop signal, grace period and log rotation of its runs.
	Lifecycle
}

// JobRun is one run of a job.
type JobRun struct {
	ID          string     `json:"id"`
	JobID       string     `json:"jobId"`
	WorkspaceID string     `json:"workspaceId"`
	Trigger     string     `json:"trigger"` // manual | schedule | workflow
	Status      string     `json:"status"`  // running | success | error
	ExitCode    int        `json:"exitCode"`
	Error       string     `json:"error,omitempty"`
	Output      string     `json:"output,omitempty"` // the end of its logs
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

// Normalize fills defaults and validates.
func (j *Job) Normalize() error {
	j.Name = strings.ToLower(strings.TrimSpace(j.Name))
	if !serviceNameRe.MatchString(j.Name) {
		return Invalid("name", "use lowercase letters, digits and dashes (like render-video)")
	}
	if j.Image = strings.TrimSpace(j.Image); j.Image == "" {
		return Invalid("image", "set the image, e.g. alpine:3.20")
	}
	j.Registry = strings.TrimSpace(j.Registry)
	if j.Network == "" {
		j.Network = "private"
	}
	if j.Network != "private" && j.Network != "isolated" && j.Network != "host" {
		return Invalid("network", "use private, isolated or host")
	}
	if j.TimeoutSec == 0 {
		j.TimeoutSec = 3600
	}
	if j.TimeoutSec < 1 || j.TimeoutSec > 7*24*3600 {
		return Invalid("timeoutSec", "between 1 second and 7 days")
	}
	if j.Schedule = strings.TrimSpace(j.Schedule); j.Schedule != "" {
		if _, err := cron.ParseStandard(j.Schedule); err != nil {
			return Invalid("schedule", "use a cron expression like 0 * * * * (every hour)")
		}
	}
	for _, v := range j.Volumes {
		if v.Source == "" || !strings.HasPrefix(v.Target, "/") {
			return Invalid("volumes", "each volume needs a source and an absolute path in the container")
		}
	}
	if err := normalizeConfig(j.Env, j.SecretEnv, j.Files); err != nil {
		return err
	}
	return j.Lifecycle.normalize()
}
