package jobs

import (
	"llmflow/internal/domain"
	"llmflow/internal/events"
)

// UseEvents makes the runner record what runs do as events of their job.
func (r *Runner) UseEvents(rec *events.Recorder) { r.events = rec }

// noteFinished records how a run ended. Messages leave the run id out, so
// a job failing the same way again is one event with a growing count.
func (r *Runner) noteFinished(j domain.Job, run domain.JobRun, status, msg string, timedOut bool) {
	_, byHand := r.stopped.Load(run.ID)
	obj := events.ForJob(j)
	switch {
	case status == "success":
		r.events.Normal(obj, domain.ReasonSucceeded, "Run completed (%s)", run.Trigger)
	case timedOut:
		r.events.Warning(obj, domain.ReasonTimedOut, "Run %s", msg)
	case byHand:
		r.events.Warning(obj, domain.ReasonKilled, "Run stopped by hand")
	default:
		r.events.Warning(obj, domain.ReasonFailed, "Run failed: %s", msg)
	}
}
