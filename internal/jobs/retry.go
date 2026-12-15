package jobs

import (
	"context"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// attempts runs a chain to its final outcome: a failed attempt (non-zero
// exit, time limit, start error) is tried again after a back-off that
// doubles each time (domain.JobBackoff), until one succeeds, the job's
// retries are used up, or the run is stopped. Each attempt is its own run,
// linked to the first; the last one is returned.
func (r *Runner) attempts(j domain.Job, ch *chain, run domain.JobRun, env map[string]string) domain.JobRun {
	defer r.endChain(j, ch)
	obj := events.ForJob(j)
	first := run.ID
	for {
		out := r.execute(j, ch, run, env)
		if out.Status == "success" || ch.stopped() != "" {
			return out
		}
		if out.Attempt >= out.Attempts {
			if out.Attempts > 1 {
				r.events.Warning(obj, domain.ReasonFailed, "Run failed after %d attempts; no retries left", out.Attempts)
			}
			return out
		}
		wait := r.backoff(out.Attempt)
		at := time.Now().UTC().Add(wait)
		out.RetryAt = &at
		out = r.save(j, out)
		r.events.Normal(obj, domain.ReasonBackoffRetry, "Attempt %d/%d failed; trying again in %s", out.Attempt, out.Attempts, wait)
		select {
		case <-r.after(wait):
		case <-ch.cancel:
			return r.giveUp(j, out, "stopped before the next attempt")
		}
		cur, err := r.store.Job(context.Background(), j.WorkspaceID, j.ID)
		if err != nil { // removed meanwhile
			return r.giveUp(j, out, "the job was removed")
		}
		j = cur // the next attempt runs the job's current definition
		next, err := r.store.SaveJobRun(context.Background(), domain.JobRun{JobID: j.ID, WorkspaceID: j.WorkspaceID,
			Trigger: out.Trigger, Status: "running", Attempt: out.Attempt + 1, Attempts: out.Attempts, RetryOf: first})
		if err != nil {
			r.log.Warn("jobs: record a retry", "job", j.Name, "error", err)
			return r.giveUp(j, out, "could not record the next attempt")
		}
		r.mu.Lock()
		ch.runs = append(ch.runs, next.ID)
		r.byRun[next.ID] = ch
		r.mu.Unlock()
		run = next
	}
}

// giveUp records that a failed attempt waiting for a retry is not tried
// again after all.
func (r *Runner) giveUp(j domain.Job, run domain.JobRun, why string) domain.JobRun {
	run.RetryAt = nil
	run.Error += "; not tried again: " + why
	return r.save(j, run)
}

func (r *Runner) save(j domain.Job, run domain.JobRun) domain.JobRun {
	saved, err := r.store.SaveJobRun(context.Background(), run)
	if err != nil {
		r.log.Warn("jobs: save run", "job", j.Name, "error", err)
		return run
	}
	return saved
}

// endChain forgets a finished chain. A scheduled run queued behind it
// starts before the chain is forgotten, so a schedule tick in between sees
// the job busy and does not start a second one.
func (r *Runner) endChain(j domain.Job, ch *chain) {
	r.mu.Lock()
	queued := r.queued[j.ID] && len(r.chains[j.ID]) == 1
	if queued {
		delete(r.queued, j.ID)
	}
	r.mu.Unlock()
	if queued {
		r.startQueued(j)
	}
	r.mu.Lock()
	delete(r.chains[j.ID], ch)
	if len(r.chains[j.ID]) == 0 {
		delete(r.chains, j.ID)
	}
	for _, id := range ch.runs {
		delete(r.byRun, id)
	}
	r.mu.Unlock()
	close(ch.done)
}
