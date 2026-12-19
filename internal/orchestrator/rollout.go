package orchestrator

// Rollout tracking and automatic rollback, after Kubernetes' Deployment
// controller: a revision's rollout progresses while new replicas become
// ready; it fails when none does for the progress deadline
// (progressDeadlineSeconds) or when its replicas keep crashing. Kubernetes
// only reports the failure; capivaraflow then also goes back to the newest
// revision that completed (unless autoRollback is off), which stops the
// rollout: the old replicas match the restored definition again and the
// failed new ones are retired as outdated.

import (
	"capivaraflow/internal/container"
	"context"
	"fmt"
	"time"

	"capivaraflow/internal/domain"
)

// CrashLoopRestarts is how many restarts of a revision's replicas during
// its rollout count as a crash loop that fails it.
var CrashLoopRestarts = 3

// RevisionStore is what rollout tracking needs from persistence; a store
// without it disables tracking and automatic rollback.
type RevisionStore interface {
	ServiceRevision(ctx context.Context, serviceID string, number int) (domain.ServiceRevision, error)
	ServiceRevisions(ctx context.Context, serviceID string) ([]domain.ServiceRevision, error)
	SetRevisionState(ctx context.Context, serviceID string, number int, state, reason string) error
}

// rollout is what the orchestrator knows of the current revision's rollout.
type rollout struct {
	revision     int
	state        string
	reason       string
	source       string
	restoredFrom int
	progressAt   time.Time // the last time a new replica became ready
	bestReady    int
	restarts0    int // the service's restart count when the rollout started
}

// checkRollout follows the current revision's rollout of st and fails it,
// rolling back when the policy says so. observed is false when the pass
// ended early, so st.replicas may predate the revision: only the deadline
// and the crash count are checked then.
func (o *Orchestrator) checkRollout(ctx context.Context, st *state, observed bool) {
	rs, ok := o.store.(RevisionStore)
	if !ok {
		return
	}
	o.mu.Lock()
	svc := st.svc
	if svc.Revision == 0 {
		o.mu.Unlock()
		return
	}
	ro := &st.rollout
	if ro.revision != svc.Revision {
		restarts := st.restarts
		// A revision still rolling out when a newer one came never
		// finishes: it says so instead of "progressing" forever.
		prev, prevState := ro.revision, ro.state
		o.mu.Unlock()
		if prev != 0 && prevState == domain.RolloutProgressing {
			if err := rs.SetRevisionState(ctx, svc.ID, prev, domain.RolloutReplaced, ""); err != nil {
				o.log.Warn("orchestrator: revision state", "service", svc.Name, "error", err)
			}
		}
		rev, err := rs.ServiceRevision(ctx, svc.ID, svc.Revision)
		o.mu.Lock()
		*ro = rollout{revision: svc.Revision, state: domain.RolloutProgressing, progressAt: time.Now(), restarts0: restarts}
		if err == nil {
			ro.source, ro.restoredFrom, ro.reason = rev.Source, rev.RestoredFrom, rev.Reason
			if rev.State != "" {
				ro.state = rev.State
			}
		}
	}
	desired := svc.Replicas
	if svc.Stopped {
		desired = 0
	}
	ready, outdated, paused := 0, 0, 0
	for _, r := range st.replicas {
		switch {
		case !r.Current:
			outdated++
		case r.Ready:
			ready++
		}
		if r.Current && r.State == container.StatePaused {
			paused++
		}
	}
	crashes := st.restarts - ro.restarts0
	lastError := st.lastError
	var save, failed bool
	switch {
	case desired == 0:
		ro.progressAt = time.Now() // nothing to roll out; the deadline waits
	case ro.state == domain.RolloutComplete:
	case observed && ready >= desired && outdated == 0:
		ro.state, save = domain.RolloutComplete, true
	case ro.state == domain.RolloutFailed:
		// Failed already: stays so until its replicas are ready.
	case paused > 0:
		// Someone paused it: the deadline waits until it is resumed, so
		// a pause does not fail the rollout or roll it back.
		ro.progressAt = time.Now()
	case observed && ready > ro.bestReady:
		ro.bestReady, ro.progressAt = ready, time.Now()
	case crashes >= CrashLoopRestarts:
		ro.state, failed = domain.RolloutFailed, true
		ro.reason = fmt.Sprintf("revision %d: its replicas kept crashing (%d restarts)", ro.revision, crashes)
	case time.Since(ro.progressAt) > svc.Deadline():
		ro.state, failed = domain.RolloutFailed, true
		ro.reason = fmt.Sprintf("revision %d: no replica became ready within %s", ro.revision, svc.Deadline())
	}
	if failed && lastError != "" {
		ro.reason += " (" + lastError + ")"
	}
	number, state, reason := ro.revision, ro.state, ro.reason
	o.mu.Unlock()
	if save {
		if err := rs.SetRevisionState(ctx, svc.ID, number, state, ""); err != nil {
			o.log.Warn("orchestrator: revision state", "service", svc.Name, "error", err)
		}
	}
	if !failed {
		return
	}
	_ = rs.SetRevisionState(ctx, svc.ID, number, state, reason)
	o.audit(svc, "infra.service.rollout.failed", svc.Name, map[string]any{"revision": number, "reason": reason})
	if !svc.RollsBack() {
		return
	}
	to, ok := lastComplete(ctx, rs, svc.ID, number)
	if !ok {
		o.log.Warn("orchestrator: rollout failed and no earlier revision completed", "service", svc.Name, "revision", number)
		return
	}
	next := svc.FromRevision(to.Spec)
	actx := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionAutoRollback, Actor: domain.ActorSystem,
		RestoredFrom: to.Number, Reason: reason})
	saved, _, err := o.Apply(actx, next)
	if err != nil {
		o.log.Warn("orchestrator: automatic rollback", "service", svc.Name, "error", err)
		return
	}
	o.audit(svc, "infra.service.rollout.rolled-back", svc.Name, map[string]any{"from": number, "to": to.Number,
		"revision": saved.Revision, "reason": reason})
}

// lastComplete is the newest revision before number whose rollout completed.
func lastComplete(ctx context.Context, rs RevisionStore, serviceID string, number int) (domain.ServiceRevision, bool) {
	list, err := rs.ServiceRevisions(ctx, serviceID)
	if err != nil {
		return domain.ServiceRevision{}, false
	}
	for _, r := range list { // newest first
		if r.Number < number && r.State == domain.RolloutComplete {
			return r, true
		}
	}
	return domain.ServiceRevision{}, false
}

// rolloutStatus reports the current revision's rollout; the caller holds o.mu.
func rolloutStatus(st *state, svc domain.Service) *domain.RolloutStatus {
	ro := st.rollout
	if svc.Revision == 0 {
		return nil
	}
	if ro.revision != svc.Revision { // saved, not yet seen by a pass
		return &domain.RolloutStatus{Revision: svc.Revision, State: domain.RolloutProgressing}
	}
	out := &domain.RolloutStatus{Revision: ro.revision, State: ro.state, Reason: ro.reason}
	if ro.source == domain.RevisionAutoRollback && ro.state != domain.RolloutFailed {
		out.State, out.RestoredFrom = domain.RolloutRolledBack, ro.restoredFrom
	}
	return out
}
