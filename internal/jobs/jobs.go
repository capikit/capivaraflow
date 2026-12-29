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

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/imagepull"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/wallcron"
)

// LabelJob marks a job's containers.
const LabelJob = "io.capivaraflow.job"

// maxOutput is how much of a run's output is kept, from its end.
const maxOutput = 64 << 10

// maxLines is how many of a run's last lines are read.
const maxLines = 2000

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
	cron    *wallcron.Cron
	entries map[string]scheduled       // by job id
	running map[string]string          // run id → container id
	chains  map[string]map[*chain]bool // job id → runs in progress (with their retries)
	byRun   map[string]*chain          // run id of any attempt → its chain
	queued  map[string]bool            // job id → a scheduled run waits (concurrency queue)
	inUse   map[string]jobUse          // run id → its share of the workspace's quota

	// config reads the connections jobs take values from.
	config *runconfig.Resolver

	// events records what runs do (nil records nothing).
	events *events.Recorder

	// backoff and after time the waits between attempts; tests shorten them.
	backoff func(failed int) time.Duration
	after   func(time.Duration) <-chan time.Time
}

// UseConfig lets jobs take variables and files from connections.
func (r *Runner) UseConfig(c *runconfig.Resolver) { r.config = c }

type scheduled struct {
	expr  string
	entry cron.EntryID
}

// Why a chain was stopped.
const (
	stopByHand   = "hand"
	stopReplaced = "replaced"
)

// A chain is one run of a job with its attempts: it ends with the first
// success, the last failed attempt allowed, or a stop. Like the copies of a
// Kubernetes Job, every attempt is its own run, linked to the first.
type chain struct {
	jobID  string   // the job it runs; Stop refuses a run of another job
	runs   []string // ids of its attempts, the current one last (guarded by Runner.mu)
	cancel chan struct{}
	done   chan struct{}
	once   sync.Once
	reason string // set once, before cancel is closed
}

func newChain(jobID, first string) *chain {
	return &chain{jobID: jobID, runs: []string{first}, cancel: make(chan struct{}), done: make(chan struct{})}
}

// stop ends the chain: the current attempt is stopped and no other starts.
func (c *chain) stop(reason string) {
	c.once.Do(func() {
		c.reason = reason
		close(c.cancel)
	})
}

// stopped tells why the chain was stopped, or "" when it was not.
func (c *chain) stopped() string {
	select {
	case <-c.cancel:
		return c.reason
	default:
		return ""
	}
}

// New builds a runner; Start turns the schedules on.
func New(store Store, eng container.Engine, log *slog.Logger) *Runner {
	return &Runner{store: store, eng: eng, log: log, cron: wallcron.New(), entries: map[string]scheduled{},
		running: map[string]string{}, chains: map[string]map[*chain]bool{}, byRun: map[string]*chain{},
		queued: map[string]bool{}, backoff: domain.JobBackoff, after: time.After}
}

// Start marks runs interrupted by a restart as failed, loads the schedules
// and keeps them in sync until ctx ends.
func (r *Runner) Start(ctx context.Context) {
	if err := r.store.FailRunningJobRuns(ctx); err != nil {
		r.log.Warn("jobs: mark interrupted runs", "error", err)
	}
	r.removeLeftovers(ctx)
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

// removeLeftovers stops and removes the containers of runs a restart cut:
// their runs are marked failed, so nothing waits for them any more, and
// left alone they would go on working beside the next run.
func (r *Runner) removeLeftovers(ctx context.Context) {
	if r.eng == nil {
		return
	}
	list, err := r.eng.List(ctx, map[string]string{container.LabelManaged: "true", container.LabelRole: "job"}, true)
	if err != nil {
		r.log.Warn("jobs: containers of interrupted runs", "error", err)
		return
	}
	mine := map[string]bool{}
	all, err := r.store.Jobs(ctx, "")
	if err != nil {
		r.log.Warn("jobs: list", "error", err)
		return
	}
	for _, j := range all {
		mine[j.ID] = true
	}
	for _, c := range list {
		// Another capivaraflow may use the same container engine.
		if !mine[c.Labels[LabelJob]] {
			continue
		}
		if err := r.eng.Remove(ctx, c.ID, true); err != nil {
			r.log.Warn("jobs: remove the container of an interrupted run", "container", c.Name, "error", err)
			continue
		}
		r.log.Info("jobs: removed the container of an interrupted run", "container", c.Name)
	}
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
		when, err := domain.ParseSchedule(j.Schedule)
		if err != nil {
			r.log.Warn("jobs: schedule", "job", j.Name, "error", err)
			continue
		}
		entry := r.cron.Schedule(when, cron.FuncJob(func() { r.scheduledRun(ws, jobID) }))
		r.entries[id] = scheduled{expr: j.Schedule, entry: entry}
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

// Run starts a run and waits for its final outcome, after any retries, or
// for ctx to end (the run keeps going in the background then).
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
	run, err := r.store.SaveJobRun(ctx, domain.JobRun{JobID: j.ID, WorkspaceID: j.WorkspaceID, Trigger: trigger, Status: "running",
		Attempt: 1, Attempts: j.Retries + 1})
	if err != nil {
		return run, nil, err
	}
	ch := newChain(j.ID, run.ID)
	r.mu.Lock()
	if r.chains[j.ID] == nil {
		r.chains[j.ID] = map[*chain]bool{}
	}
	r.chains[j.ID][ch] = true
	r.byRun[run.ID] = ch
	r.mu.Unlock()
	done := make(chan domain.JobRun, 1)
	go func() { done <- r.attempts(j, ch, run, env) }()
	return run, done, nil
}

// Stop ends a run in progress, with its job's grace period, or one waiting
// to be tried again: no other attempt starts after a stop. Any attempt's
// id stops the run it belongs to. The run must belong to jobID: a run of
// another job (perhaps of another workspace) is domain.ErrNotFound. An
// empty runID stops every run of the job in progress and the scheduled run
// queued behind them (none in progress: an invalid-input error).
func (r *Runner) Stop(ctx context.Context, jobID, runID string) error {
	if runID == "" {
		r.mu.Lock()
		var all []*chain
		for ch := range r.chains[jobID] {
			all = append(all, ch)
		}
		r.mu.Unlock()
		if len(all) == 0 {
			return domain.Invalid("run", "no run of this job is in progress")
		}
		// Stopping the job by hand also drops a scheduled run waiting
		// behind it: it would start the moment this one ends.
		r.mu.Lock()
		delete(r.queued, jobID)
		r.mu.Unlock()
		for _, ch := range all {
			if err := r.stopChain(ctx, ch, stopByHand); err != nil {
				return err
			}
		}
		return nil
	}
	r.mu.Lock()
	ch, ok := r.byRun[runID]
	r.mu.Unlock()
	if !ok || ch.jobID != jobID {
		return domain.ErrNotFound
	}
	return r.stopChain(ctx, ch, stopByHand)
}

// stopChain stops a chain's current attempt and keeps others from starting.
func (r *Runner) stopChain(ctx context.Context, ch *chain, reason string) error {
	ch.stop(reason)
	r.mu.Lock()
	id, running := r.running[ch.runs[len(ch.runs)-1]]
	r.mu.Unlock()
	if !running {
		return nil // waiting to be tried again, or not started yet: it ends by itself
	}
	return r.eng.Stop(ctx, id, -1) // the job's grace period
}

// execute runs one attempt's container to completion and records the
// outcome.
func (r *Runner) execute(j domain.Job, ch *chain, run domain.JobRun, extra map[string]string) domain.JobRun {
	defer func() {
		r.mu.Lock()
		delete(r.running, run.ID)
		r.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(j.TimeoutSec)*time.Second)
	defer cancel()
	timedOut := false
	finish := func(status string, code int, msg, output string) domain.JobRun {
		r.noteFinished(j, run, status, msg, timedOut, ch.stopped())
		t := time.Now().UTC()
		run.Status, run.ExitCode, run.Error, run.Output, run.FinishedAt = status, code, msg, tailString(output, maxOutput), &t
		saved, err := r.store.SaveJobRun(context.Background(), run)
		if err != nil {
			r.log.Warn("jobs: save run", "job", j.Name, "error", err)
			saved = run
		}
		_ = r.store.PruneJobRuns(context.Background(), j.ID, historyLimit(j))
		details := map[string]any{"trigger": run.Trigger, "exitCode": code}
		if run.Attempts > 1 {
			details["attempt"], details["attempts"] = run.Attempt, run.Attempts
		}
		if names := j.Secrets(); len(names) > 0 {
			details["secrets"] = names // names only, never values
		}
		r.audit(j, "infra.job.run."+status, details)
		return saved
	}
	release, err := r.admit(ctx, j, run.ID)
	if err != nil {
		return finish("error", -1, err.Error(), "")
	}
	defer release()
	login, err := r.config.RegistryLogin(ctx, j.WorkspaceID, j.Image, j.Registry)
	if err != nil {
		return finish("error", -1, "registry login: "+err.Error(), "")
	}
	if err := imagepull.Ensure(ctx, r.events, r.eng, events.ForJob(j), j.Image, login); err != nil {
		return finish("error", -1, err.Error(), "")
	}
	// Helpers' images are the workspace's to use, like the main one's.
	for _, h := range j.Helpers {
		hl, err := r.config.RegistryLogin(ctx, j.WorkspaceID, h.Image, "")
		if err == nil {
			err = imagepull.Ensure(ctx, r.events, r.eng, events.ForJob(j), h.Image, hl)
		}
		if err != nil {
			return finish("error", -1, "helper "+h.Name+": "+err.Error(), "")
		}
	}
	spec := r.spec(j, run, extra)
	if err := runconfig.Apply(ctx, r.config, j.WorkspaceID, runconfig.OfJob(j), &spec); err != nil {
		return finish("error", -1, "configuration: "+err.Error(), "")
	}
	if ch.stopped() != "" {
		return finish("error", -1, "stopped before it started", "")
	}
	info, err := r.eng.Run(ctx, spec)
	if err != nil {
		return finish("error", -1, "start: "+err.Error(), "")
	}
	r.mu.Lock()
	r.running[run.ID] = info.ID
	r.mu.Unlock()
	defer r.eng.Remove(context.Background(), info.ID, true)
	if ch.stopped() != "" { // stopped while the container started
		_ = r.eng.Stop(context.Background(), info.ID, -1)
	}
	if run.Attempt > 1 {
		r.events.Normal(events.ForJob(j), domain.ReasonStarted, "Started attempt %d/%d (%s)", run.Attempt, run.Attempts, run.Trigger)
	} else {
		r.events.Normal(events.ForJob(j), domain.ReasonStarted, "Started a run (%s)", run.Trigger)
	}
	code, werr := r.eng.Wait(ctx, info.ID)
	lines, _ := r.eng.Logs(context.Background(), info.ID, maxLines)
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
		why := fmt.Sprintf("exited with code %d", code)
		if vl, ok := r.eng.(container.VolumeLimiter); ok {
			if err := vl.VolumesFull(context.Background(), spec); err != nil {
				why = "stopped: " + err.Error()
			}
		}
		return finish("error", code, why, b.String())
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
	env["CAPIVARAFLOW_JOB"], env["CAPIVARAFLOW_JOB_RUN"] = j.Name, run.ID
	s := container.Spec{Name: j.Name + "-" + strconv.FormatInt(time.Now().UnixNano()%0xfffff, 16), Image: j.Image, Cmd: j.Command, Env: env,
		Hostname: j.Name, MemoryMB: j.MemoryMB, CPUs: j.CPUs, Network: container.NetworkFor(j.Network, j.WorkspaceID),
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: j.WorkspaceID,
			container.LabelRole: "job", LabelJob: j.ID},
		StopSignal: j.StopSignal, StopTimeout: j.StopTimeoutSec, LogMaxSizeMB: j.LogMaxSizeMB, LogMaxFiles: j.LogMaxFiles,
		Entrypoint: j.Entrypoint, User: j.User, WorkDir: j.WorkDir, ReadOnly: j.ReadOnly, DNS: j.DNS, Hosts: j.Hosts}
	for _, t := range j.Tmpfs {
		s.Tmpfs = append(s.Tmpfs, container.Tmpfs{Target: t.Target, SizeMB: t.SizeMB})
	}
	s.Helpers = container.HelpersOf(j.Helpers)
	for _, v := range j.Volumes {
		s.Mounts = append(s.Mounts, container.Mount{Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
	}
	return s
}

// Lines are the last lines of a run in progress, as its container has them:
// none before it starts, nor once it ended, when the run itself keeps them.
func (r *Runner) Lines(ctx context.Context, runID string) []container.LogLine {
	r.mu.Lock()
	id, ok := r.running[runID]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	lines, err := r.eng.Logs(ctx, id, maxLines)
	if err != nil {
		return nil // it ended meanwhile
	}
	return lines
}

// Running reports how many runs of a job are in progress, a run waiting to
// be tried again included.
func (r *Runner) Running(jobID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.chains[jobID])
}

func historyLimit(j domain.Job) int {
	if j.HistoryLimit > 0 {
		return j.HistoryLimit
	}
	return domain.DefaultJobHistory
}

// Next reports when the schedule starts the job next, if it has one.
func (r *Runner) Next(jobID string) *time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.entries[jobID]
	if !ok {
		return nil
	}
	t := r.cron.Next(s.entry)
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
