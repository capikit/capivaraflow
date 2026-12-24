package domain

import (
	"fmt"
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
	// Network: as for a copy: default (the workspace's network), a
	// network's name, none, or host (system workspace only).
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
	// Runtime: entrypoint, user, folder, read-only files, tmpfs, DNS, hosts.
	Runtime
	// Helpers are more containers of each run (helpers.go).
	Helpers []Helper `json:"helpers,omitempty"`
	// Retries is how many more times a failed run (non-zero exit, time
	// limit, start error; not a stop by hand) is tried, with an
	// exponential back-off between attempts. 0 never retries.
	Retries int `json:"retries"`
	// Concurrency says what a scheduled run does while another run of the
	// job is in progress: skip it (default), queue it (at most one waits)
	// or replace the running one. Runs by hand or by a workflow always start.
	Concurrency string `json:"concurrency"`
	// HistoryLimit is how many runs are kept (default 50).
	HistoryLimit int `json:"historyLimit"`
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
	// Attempt is this run's try (1 is the first) out of Attempts (the
	// job's retries + 1 when it started); RetryOf is the first attempt's
	// id. RetryAt is set on a failed attempt that is tried again then.
	Attempt  int        `json:"attempt"`
	Attempts int        `json:"attempts"`
	RetryOf  string     `json:"retryOf,omitempty"`
	RetryAt  *time.Time `json:"retryAt,omitempty"`
}

// Concurrency policies of scheduled runs.
const (
	ConcurrencySkip    = "skip"
	ConcurrencyQueue   = "queue"
	ConcurrencyReplace = "replace"
)

// Limits of retries and kept runs.
const (
	MaxJobRetries     = 20
	DefaultJobHistory = 50
	MaxJobHistory     = 1000
	jobBackoffBase    = 10 * time.Second
	jobBackoffMax     = 5 * time.Minute
)

// JobBackoff is the wait after failed attempt n (1 is the first) before
// the next one: 10s, 20s, 40s… doubling up to 5 minutes, as the Kubernetes
// Job controller does.
func JobBackoff(n int) time.Duration {
	d := jobBackoffBase
	for i := 1; i < n && d < jobBackoffMax; i++ {
		d *= 2
	}
	return min(d, jobBackoffMax)
}

// MaxDuration bounds how long a run takes with all its attempts and the
// waits between them, for a caller that waits for the final outcome.
func (j Job) MaxDuration() time.Duration {
	d := time.Duration(j.Retries+1) * time.Duration(j.TimeoutSec) * time.Second
	for n := 1; n <= j.Retries; n++ {
		d += JobBackoff(n)
	}
	return d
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
	var err error
	if j.Network, err = NormalizeNetwork(j.Network); err != nil {
		return err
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
	if j.Retries < 0 || j.Retries > MaxJobRetries {
		return Invalid("retries", fmt.Sprintf("between 0 and %d", MaxJobRetries))
	}
	switch j.Concurrency = strings.ToLower(strings.TrimSpace(j.Concurrency)); j.Concurrency {
	case "":
		j.Concurrency = ConcurrencySkip
	case ConcurrencySkip, ConcurrencyQueue, ConcurrencyReplace:
	default:
		return Invalid("concurrency", "use skip, queue or replace")
	}
	if j.HistoryLimit == 0 {
		j.HistoryLimit = DefaultJobHistory
	}
	if j.HistoryLimit < 1 || j.HistoryLimit > MaxJobHistory {
		return Invalid("historyLimit", fmt.Sprintf("between 1 and %d runs", MaxJobHistory))
	}
	for _, v := range j.Volumes {
		if v.Source == "" || !strings.HasPrefix(v.Target, "/") {
			return Invalid("volumes", "each volume needs a source and an absolute path in the container")
		}
	}
	if err := hostAccess(j.WorkspaceID, j.Network, j.Volumes); err != nil {
		return err
	}
	if err := normalizeConfig(j.Env, j.SecretEnv, j.Files); err != nil {
		return err
	}
	if err := j.Runtime.normalize(); err != nil {
		return err
	}
	var herr error
	if j.Helpers, herr = normalizeHelpers(j.WorkspaceID, j.Network, j.Helpers); herr != nil {
		return herr
	}
	return j.Lifecycle.normalize()
}
