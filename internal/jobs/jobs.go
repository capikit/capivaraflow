// Package jobs runs jobs: containers that work until they finish, started
// on demand, by a workflow, or on a cron schedule. Each run is recorded with
// its exit code and the end of its output; its container is removed after.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"llmflow/internal/container"
	"llmflow/internal/domain"
	"llmflow/internal/events"
	"llmflow/internal/runconfig"
)

// LabelJob marks a job's containers.
const LabelJob = "io.llmflow.job"

// keepRuns is how many runs of each job are remembered.
const keepRuns = 50

// maxOutput is how much of a run's output is kept, from its end.
const maxOutput = 64 << 10

// Store is what the runner needs from persistence.
type Store interface {
	Jobs(ctx context.Context, workspaceID string) ([]domain.Job, error)
	Job(ctx context.Context, workspaceID, idOrName string) (domain.Job, error)
	SaveJobRun(ctx context.Context, run domain.JobRun) (domain.JobRun, error)
	FailRunningJobRuns(ctx context.Context) error
	PruneJobRuns(ctx context.Context, jobID string, keep int) error
	Audit(ctx context.Context, ev domain.AuditEvent) error
}

// Runner starts job runs and keeps the schedules.
type Runner struct {
	store Store
	eng   container.Engine
	log   *slog.Logger

	mu      sync.Mutex
	cron    *cron.Cron
	entries map[string]scheduled // by job id
	running map[string]string    // run id → container id
	active  map[string]int       // job id → runs in progress

	// config reads the connections jobs take values from.
	config *runconfig.Resolver

	// events records what runs do (nil records nothing); stopped holds the
	// ids of runs stopped by hand.
	events  *events.Recorder
	stopped sync.Map
}

// UseConfig lets jobs take variables and files from connections.
func (r *Runner) UseConfig(c *runconfig.Resolver) { r.config = c }

type scheduled struct {
	expr  string
	entry cron.EntryID
}

// New builds a runner; Start turns the schedules on.
func New(store Store, eng container.Engine, log *slog.Logger) *Runner {
	return &Runner{store: store, eng: eng, log: log, cron: cron.New(), entries: map[string]scheduled{},
		running: map[string]string{}, active: map[string]int{}}
}

// Start marks runs interrupted by a restart as failed, loads the schedules
// and keeps them in sync until ctx ends.
func (r *Runner) Start(ctx context.Context) {
	if err := r.store.FailRunningJobRuns(ctx); err != nil {
		r.log.Warn("jobs: mark interrupted runs", "error", err)
	}
	r.cron.Start()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			r.Sync(ctx)
			select {
			case <-ctx.Done():
				r.cron.Stop()
				return
			case <-t.C:
			}
		}
	}()
}

// Sync registers, replaces or removes cron entries to match the stored jobs.
func (r *Runner) Sync(ctx context.Context) {
	list, err := r.store.Jobs(ctx, "")
	if err != nil {
		r.log.Warn("jobs: list", "error", err)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	want := map[string]domain.Job{}
	for _, j := range list {
		if j.Schedule != "" && !j.Paused {
			want[j.ID] = j
		}
	}
	for id, s := range r.entries {
		if j, ok := want[id]; !ok || j.Schedule != s.expr {
			r.cron.Remove(s.entry)
			delete(r.entries, id)
		}
	}
	for id, j := range want {
		if _, ok := r.entries[id]; ok {
			continue
		}
		ws, jobID := j.WorkspaceID, j.ID
		entry, err := r.cron.AddFunc(j.Schedule, func() { r.scheduledRun(ws, jobID) })
		if err != nil {
			r.log.Warn("jobs: schedule", "job", j.Name, "error", err)
			continue
		}
		r.entries[id] = scheduled{expr: j.Schedule, entry: entry}
	}
}

// scheduledRun starts a run unless one is already in progress.
func (r *Runner) scheduledRun(workspaceID, jobID string) {
	ctx := context.Background()
	j, err := r.store.Job(ctx, workspaceID, jobID)
	if err != nil || j.Paused || j.Schedule == "" {
		return
	}
	r.mu.Lock()
	busy := r.active[j.ID] > 0
	r.mu.Unlock()
	if busy {
		r.log.Info("jobs: skipped a scheduled run, the previous one still runs", "job", j.Name)
		return
	}
	if _, err := r.Launch(ctx, j, "schedule", nil); err != nil {
		r.log.Warn("jobs: scheduled run", "job", j.Name, "error", err)
	}
}

// Get finds a job by id or name.
func (r *Runner) Get(ctx context.Context, workspaceID, idOrName string) (domain.Job, error) {
	return r.store.Job(ctx, workspaceID, idOrName)
}

// Launch records a run and starts it in the background.
func (r *Runner) Launch(ctx context.Context, j domain.Job, trigger string, env map[string]string) (domain.JobRun, error) {
	run, _, err := r.begin(ctx, j, trigger, env)
	return run, err
}

// Run starts a run and waits for it to finish or for ctx to end (the run
// keeps going in the background then).
func (r *Runner) Run(ctx context.Context, j domain.Job, trigger string, env map[string]string) (domain.JobRun, error) {
	run, done, err := r.begin(ctx, j, trigger, env)
	if err != nil {
		return run, err
	}
	select {
	case out := <-done:
		return out, nil
	case <-ctx.Done():
		return run, ctx.Err()
	}
}

func (r *Runner) begin(ctx context.Context, j domain.Job, trigger string, env map[string]string) (domain.JobRun, <-chan domain.JobRun, error) {
	run, err := r.store.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: j.WorkspaceID, Trigger: trigger, Status: "running"})
	if err != nil {
		return run, nil, err
	}
	r.mu.Lock()
	r.active[j.ID]++
	r.mu.Unlock()
	done := make(chan domain.JobRun, 1)
	go func() { done <- r.execute(j, run, env) }()
	return run, done, nil
}

// Stop ends a run in progress.
func (r *Runner) Stop(ctx context.Context, runID string) error {
	r.mu.Lock()
	id, ok := r.running[runID]
	r.mu.Unlock()
	if !ok {
		return domain.ErrNotFound
	}
	r.stopped.Store(runID, true)
	return r.eng.Stop(ctx, id, -1) // the job's grace period
}

// execute runs the container to completion and records the outcome.
func (r *Runner) execute(j domain.Job, run domain.JobRun, extra map[string]string) domain.JobRun {
	defer func() {
		r.mu.Lock()
		r.active[j.ID]--
		if r.active[j.ID] <= 0 {
			delete(r.active, j.ID)
		}
		delete(r.running, run.ID)
		r.mu.Unlock()
		r.stopped.Delete(run.ID)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(j.TimeoutSec)*time.Second)
	defer cancel()
	timedOut := false
	finish := func(status string, code int, msg, output string) domain.JobRun {
		r.noteFinished(j, run, status, msg, timedOut)
		t := time.Now().UTC()
		run.Status, run.ExitCode, run.Error, run.Output, run.FinishedAt = status, code, msg, tailString(output, maxOutput), &t
		saved, err := r.store.SaveJobRun(context.Background(), run)
		if err != nil {
			r.log.Warn("jobs: save run", "job", j.Name, "error", err)
			saved = run
		}
		_ = r.store.PruneJobRuns(context.Background(), j.ID, keepRuns)
		details := map[string]any{"trigger": run.Trigger, "exitCode": code}
		if names := j.Secrets(); len(names) > 0 {
			details["secrets"] = names // names only, never values
		}
		r.audit(j, "infra.job.run."+status, details)
		return saved
	}
	login, err := r.config.RegistryLogin(ctx, j.WorkspaceID, j.Image, j.Registry)
	if err != nil {
		return finish("error", -1, "registry login: "+err.Error(), "")
	}
	if err := r.events.EnsureImage(ctx, r.eng, events.ForJob(j), j.Image, login); err != nil {
		return finish("error", -1, err.Error(), "")
	}
	spec := r.spec(j, run, extra)
	if err := runconfig.Apply(ctx, r.config, j.WorkspaceID, runconfig.OfJob(j), &spec); err != nil {
		return finish("error", -1, "configuration: "+err.Error(), "")
	}
	info, err := r.eng.Run(ctx, spec)
	if err != nil {
		return finish("error", -1, "start: "+err.Error(), "")
	}
	r.mu.Lock()
	r.running[run.ID] = info.ID
	r.mu.Unlock()
	r.events.Normal(events.ForJob(j), domain.ReasonStarted, "Started a run (%s)", run.Trigger)
	defer r.eng.Remove(context.Background(), info.ID, true)
	code, werr := r.eng.Wait(ctx, info.ID)
	lines, _ := r.eng.Logs(context.Background(), info.ID, 2000)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		_ = r.eng.Stop(context.Background(), info.ID, -1)
		timedOut = true
		return finish("error", -1, fmt.Sprintf("stopped after the %s time limit", time.Duration(j.TimeoutSec)*time.Second), b.String())
	case werr != nil:
		return finish("error", -1, werr.Error(), b.String())
	case code != 0:
		return finish("error", code, fmt.Sprintf("exited with code %d", code), b.String())
	}
	return finish("success", 0, "", b.String())
}

func (r *Runner) spec(j domain.Job, run domain.JobRun, extra map[string]string) container.Spec {
	env := map[string]string{}
	for k, v := range j.Env {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	env["LLMFLOW_JOB"], env["LLMFLOW_JOB_RUN"] = j.Name, run.ID
	s := container.Spec{Name: j.Name + "-" + strconv.FormatInt(time.Now().UnixNano()%0xfffff, 16), Image: j.Image, Cmd: j.Command, Env: env,
		Hostname: j.Name, MemoryMB: j.MemoryMB, CPUs: j.CPUs, Network: container.NetworkFor(j.Network, j.WorkspaceID),
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: j.WorkspaceID,
			container.LabelRole: "job", LabelJob: j.ID},
		StopSignal: j.StopSignal, StopTimeout: j.StopTimeoutSec, LogMaxSizeMB: j.LogMaxSizeMB, LogMaxFiles: j.LogMaxFiles}
	for _, v := range j.Volumes {
		s.Mounts = append(s.Mounts, container.Mount{Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
	}
	return s
}

// Running reports how many runs of a job are in progress.
func (r *Runner) Running(jobID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active[jobID]
}

// Next reports when the schedule starts the job next, if it has one.
func (r *Runner) Next(jobID string) *time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.entries[jobID]
	if !ok {
		return nil
	}
	t := r.cron.Entry(s.entry).Next
	if t.IsZero() {
		return nil
	}
	return &t
}

func (r *Runner) audit(j domain.Job, action string, details map[string]any) {
	details["job"] = j.Name
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.store.Audit(ctx, domain.AuditEvent{WorkspaceID: j.WorkspaceID, ProjectID: j.ProjectID, Actor: domain.ActorSystem,
		Action: action, Target: j.Name, TargetName: j.Name, Details: details})
}

func tailString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
