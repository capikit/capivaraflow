package jobs

import (
	"context"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// scheduledRun starts a scheduled run. While another run of the job is in
// progress (a run waiting to be tried again counts), the job's concurrency
// policy decides, like a Kubernetes CronJob's: skip this one (default),
// queue it to start when the job is free (at most one waits), or stop the
// runs in progress and start this one. Manual and workflow runs are not
// subject to it: they always start, beside any run in progress.
func (r *Runner) scheduledRun(workspaceID, jobID string) {
	ctx := context.Background()
	j, err := r.store.Job(ctx, workspaceID, jobID)
	if err != nil || j.Paused || j.Schedule == "" {
		return
	}
	obj := events.ForJob(j)
	r.mu.Lock()
	var current []*chain
	for ch := range r.chains[j.ID] {
		current = append(current, ch)
	}
	if len(current) > 0 && j.Concurrency == domain.ConcurrencyQueue {
		already := r.queued[j.ID]
		r.queued[j.ID] = true
		r.mu.Unlock()
		if already {
			r.events.Normal(obj, domain.ReasonSkipped, "Skipped a scheduled run: one already waits for the run in progress")
		} else {
			r.events.Normal(obj, domain.ReasonQueued, "Queued a scheduled run until the run in progress ends")
		}
		return
	}
	r.mu.Unlock()
	if len(current) > 0 {
		if j.Concurrency != domain.ConcurrencyReplace {
			r.events.Normal(obj, domain.ReasonSkipped, "Skipped a scheduled run: the previous one still runs")
			r.log.Info("jobs: skipped a scheduled run, the previous one still runs", "job", j.Name)
			return
		}
		r.replace(ctx, j, current)
	}
	if _, err := r.Launch(ctx, j, "schedule", nil); err != nil {
		r.log.Warn("jobs: scheduled run", "job", j.Name, "error", err)
	}
}

// replace stops the runs in progress, each with the job's grace period,
// and waits for them to end (bounded, so a stuck stop does not hold the
// schedule forever).
func (r *Runner) replace(ctx context.Context, j domain.Job, current []*chain) {
	r.events.Normal(events.ForJob(j), domain.ReasonReplaced, "Stopping the run in progress to start a scheduled one")
	for _, ch := range current {
		if err := r.stopChain(ctx, ch, stopReplaced); err != nil {
			r.log.Warn("jobs: stop a run to replace it", "job", j.Name, "error", err)
		}
	}
	grace := container.DefaultStopTimeout
	if j.StopTimeoutSec > 0 {
		grace = time.Duration(j.StopTimeoutSec) * time.Second
	}
	limit := time.NewTimer(grace + 30*time.Second)
	defer limit.Stop()
	for _, ch := range current {
		select {
		case <-ch.done:
		case <-limit.C:
			r.log.Warn("jobs: a replaced run did not end in time; starting the new one anyway", "job", j.Name)
			return
		}
	}
}

// startQueued starts the scheduled run that waited, with the job's
// current definition, unless the job was paused or removed meanwhile.
func (r *Runner) startQueued(j domain.Job) {
	ctx := context.Background()
	cur, err := r.store.Job(ctx, j.WorkspaceID, j.ID)
	if err != nil || cur.Paused || cur.Schedule == "" {
		return
	}
	if _, err := r.Launch(ctx, cur, "schedule", nil); err != nil {
		r.log.Warn("jobs: queued run", "job", cur.Name, "error", err)
	}
}
